package main

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"canvepp/native/internal/notegraph"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
)

type noteLibraryGraphState struct {
	key           noteLibraryResultKey
	sim           *notegraph.Simulation
	snapshot      notegraph.RelationGraph
	transform     notegraph.GraphTransform
	width, height float64
	freeView      bool
	indices       map[string]int
	colors        map[string]string
	labels        []string
	runs          []ui.TextRun
	textWidths    []float32
	plot          []noteLibraryGraphPlacement
	font          string
	edges         []noteLibraryGraphEdge
	hover         string
	neighbors     map[string]struct{}
	drag          *noteLibraryGraphDrag
}

type noteLibraryGraphDrag struct {
	origin, offset Point
	transform      notegraph.GraphTransform
	id             string
	clicks         int
	moved          bool
}

type noteLibraryGraphPlacement struct{ dot, label ui.Rect }

type noteLibraryGraphEdge struct {
	from, to int
	kind     int
}

const (
	graphWiki = iota
	graphTag
	graphDate
)

var noteGraphLegend = [...]string{"双链", "标签", "日期"}

func (a *desktop) noteLibraryGraphView(c *ui.Context) {
	l := &a.notesLibrary
	dates := l.datedNotes()
	if len(dates.notes) == 0 {
		a.noteLibraryViewEmpty(c, "board", "暂无便签可显示")
		return
	}
	g := &l.graph
	_, selectedInGraph := g.indices["note:"+l.selected]
	if g.sim == nil || l.resultKey != g.key || !selectedInGraph && l.rowIndex(l.selected) >= 0 {
		g.key = l.resultKey
		selected := l.selected
		if l.rowIndex(selected) < 0 {
			selected = l.entries[0].ID
		}
		g.colors = make(map[string]string, len(dates.notes))
		for _, n := range dates.notes {
			g.colors[n.ID] = n.Color
		}
		g.update(notegraph.BuildRelationGraph(dates.notes, dates.entries, selected, notegraph.DateKey(l.calendar.date)))
	}

	t := c.Theme()
	ui.Row(c).Height(32).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		for kind, label := range noteGraphLegend {
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Box(c).Size(14, 10).Draw(func(p *ui.Painter, r ui.Rect) {
					drawNoteGraphEdge(p, r.X, r.Y+5, r.X+r.W, r.Y+5, kind, noteGraphEdgeColors(t)[kind])
				})
				ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
			})
		}
		ui.Spacer(c)
		iconButton(c, "search", "定位关系图节点", nil).Menu(func(m *ui.Menu) {
			for _, node := range g.snapshot.Nodes {
				if m.Item(noteGraphNodeName(node)).Chosen() {
					g.center(node)
					a.openNoteGraphNode(node)
				}
			}
		})
		iconButton(c, "expand", "适应关系图", func() {
			g.freeView = false
			g.fit()
		})
	})
	reduced := c.Preferences().ReduceMotion
	box := ui.Box(c.Key("notes-graph")).Grow(1).MinHeight(0).FillWidth().Clip().Radius(5).
		Background(t.Surface).Label("便签关系图").Description("拖动平移，滚动缩放；使用定位菜单选择节点").
		HandleInput(func(ev ui.InputEvent) bool {
			return g.input(ev, a.openNoteGraphNode)
		})
	cursor := ui.CursorGrab
	if g.drag != nil && g.drag.moved {
		cursor = ui.CursorGrabbing
	} else if _, _, over := box.PointerPosition(); !over {
		g.setHover("")
	} else if g.hover != "" {
		cursor = ui.CursorPointer
	}
	box.Cursor(cursor).Draw(func(p *ui.Painter, r ui.Rect) {
		active := g.frame(p, r, t, l.selected, reduced)
		if active {
			p.AnimationFrame()
		}
	})
	if i, ok := g.indices[g.hover]; ok {
		fittingLabel(c, noteGraphNodeName(g.snapshot.Nodes[i]), 11, 400).TextColor(t.TextMuted).Height(18)
	} else {
		ui.Box(c).Height(18)
	}
}

func (a *desktop) openNoteGraphNode(node notegraph.RelationNode) {
	switch node.Type {
	case notegraph.RelationNote:
		a.selectLibraryNote(node.NoteID, false)
	case notegraph.RelationDate:
		date, err := notegraph.DateFromKey(node.DateKey, time.Local)
		if err == nil {
			a.leaveNotesLibrary(func() {
				if a.saveNoteLibraryMode(noteLibraryCalendar) {
					a.notesLibrary.calendar.goTo(date)
				}
			})
		}
	case notegraph.RelationTerm:
		kind := noteview.ReferenceWiki
		if node.RefKind == notegraph.RelationTag {
			kind = noteview.ReferenceTag
		}
		a.openNoteReference(noteview.ReferenceDestination(kind, node.Label), func(err error) { a.message(err.Error()) })
	}
}

func noteGraphNodeName(node notegraph.RelationNode) string {
	switch node.Type {
	case notegraph.RelationDate:
		return node.DateKey
	case notegraph.RelationTerm:
		if node.RefKind == notegraph.RelationWiki {
			return "[[" + node.Label + "]]"
		}
	}
	if node.Label == "" {
		return "未命名便签"
	}
	return node.Label
}

func (g *noteLibraryGraphState) update(graph notegraph.RelationGraph) {
	if g.sim == nil {
		g.sim = notegraph.NewSimulation(graph, 720, 480)
	} else {
		g.sim.Update(graph)
	}
	g.snapshot = g.sim.Graph()
	g.indices = make(map[string]int, len(g.snapshot.Nodes))
	g.labels = make([]string, len(g.snapshot.Nodes))
	g.runs = nil
	g.plot = g.plot[:0]
	for i, node := range g.snapshot.Nodes {
		g.indices[node.ID] = i
		title := strings.Join(strings.Fields(node.Label), " ")
		if title == "" {
			title = noteGraphNodeName(node)
		}
		if utf8.RuneCountInString(title) > 15 {
			title = string([]rune(title)[:14]) + "…"
		}
		g.labels[i] = title
	}
	g.edges = make([]noteLibraryGraphEdge, 0, len(g.snapshot.Edges))
	for _, edge := range g.snapshot.Edges {
		from, to := g.indices[edge.From], g.indices[edge.To]
		a, b := g.snapshot.Nodes[from], g.snapshot.Nodes[to]
		kind := graphWiki
		if a.Type == notegraph.RelationDate || b.Type == notegraph.RelationDate {
			kind = graphDate
		} else if a.RefKind == notegraph.RelationTag || b.RefKind == notegraph.RelationTag {
			kind = graphTag
		}
		g.edges = append(g.edges, noteLibraryGraphEdge{from, to, kind})
	}
	hover := g.hover
	if _, ok := g.indices[hover]; !ok {
		hover = ""
	}
	g.hover = ""
	g.setHover(hover)
}

func (g *noteLibraryGraphState) setHover(id string) {
	if id != g.hover {
		g.hover = id
		g.neighbors = nil
		if id != "" {
			g.neighbors = notegraph.BuildRelationGraphConnectedSet(g.snapshot, id)
		}
	}
}

func (g *noteLibraryGraphState) fit() {
	g.transform = notegraph.FitRelationGraphToCanvas(g.snapshot.Nodes, g.width, g.height, g.transform, true)
}

func (g *noteLibraryGraphState) center(node notegraph.RelationNode) {
	g.freeView = true
	g.transform.X = g.width/2 - node.X*g.transform.Scale
	g.transform.Y = g.height/2 - node.Y*g.transform.Scale
}

func (g *noteLibraryGraphState) zoom(point Point, factor float64) {
	if factor <= 0 || math.IsNaN(factor) {
		return
	}
	g.freeView = true
	tr := &g.transform
	scale := min(3.5, max(.20, tr.Scale*factor))
	ratio := scale / tr.Scale
	tr.X = point.X - (point.X-tr.X)*ratio
	tr.Y = point.Y - (point.Y-tr.Y)*ratio
	tr.Scale = scale
}

func (g *noteLibraryGraphState) input(ev ui.InputEvent, open func(notegraph.RelationNode)) bool {
	point := Point{float64(ev.X), float64(ev.Y)}
	if g.transform.Scale <= 0 {
		return false
	}
	switch ev.Kind {
	case ui.InputScroll:
		wheel := canvasWheelNotches(float64(ev.DY), ev.Precise)
		g.zoom(point, math.Pow(1.10, -max(-5, min(5, wheel))))
	case ui.InputZoom:
		g.zoom(point, float64(ev.Scale))
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		node := g.nodeAt(point)
		g.drag = &noteLibraryGraphDrag{origin: point, id: node.ID, clicks: ev.Clicks, transform: g.transform}
		g.drag.offset = Point{node.X - (point.X-g.transform.X)/g.transform.Scale, node.Y - (point.Y-g.transform.Y)/g.transform.Scale}
		g.setHover(node.ID)
	case ui.InputPointerMove:
		g.movePointer(point)
	case ui.InputPointerUp:
		if ev.Button != 0 || g.drag == nil {
			return false
		}
		g.movePointer(point)
		drag := g.drag
		g.drag = nil
		if index, ok := g.indices[drag.id]; ok && !drag.moved {
			node := g.snapshot.Nodes[index]
			if drag.clicks == 2 && g.sim.Unpin(node.ID) {
				g.snapshot = g.sim.Graph()
			} else if drag.clicks < 2 {
				open(node)
			}
		}
	default:
		return false
	}
	return true
}

func (g *noteLibraryGraphState) nodeAt(point Point) notegraph.RelationNode {
	for i, placed := range g.plot {
		label := placed.label
		if label.W > 0 && point.X >= float64(label.X) && point.X < float64(label.X+label.W) &&
			point.Y >= float64(label.Y) && point.Y < float64(label.Y+label.H) {
			return g.snapshot.Nodes[i]
		}
	}
	node, _ := notegraph.HitTestRelationGraphNode(g.snapshot.Nodes, g.transform, point.X, point.Y)
	return node
}

func (g *noteLibraryGraphState) movePointer(point Point) {
	d := g.drag
	if d == nil {
		node := g.nodeAt(point)
		g.setHover(node.ID)
		return
	}
	dx, dy := point.X-d.origin.X, point.Y-d.origin.Y
	if math.Hypot(dx, dy) < 4 && !d.moved {
		return
	}
	d.moved, g.freeView = true, true
	if d.id == "" {
		g.transform.X, g.transform.Y = d.transform.X+dx, d.transform.Y+dy
		return
	}
	t := g.transform
	if g.sim.Pin(d.id, (point.X-t.X)/t.Scale+d.offset.X, (point.Y-t.Y)/t.Scale+d.offset.Y) {
		g.snapshot = g.sim.Graph()
	}
}

func (g *noteLibraryGraphState) frame(p *ui.Painter, r ui.Rect, t *ui.Theme, selected string, reduced bool) bool {
	w, h := float64(r.W), float64(r.H)
	if w <= 0 || h <= 0 {
		return false
	}
	sizeChanged := w != g.width || h != g.height
	if sizeChanged && g.freeView {
		g.transform.X += (w - g.width) / 2
		g.transform.Y += (h - g.height) / 2
	}
	g.width, g.height = w, h
	active := false
	// Keep the world stable when the view or the right-hand editor resizes.
	steps := 2
	if reduced {
		steps = 0
	}
	for i := 0; i < steps && g.sim.Step(); i++ {
		active = true
	}
	if active {
		g.snapshot = g.sim.Graph()
	}
	if !g.freeView && g.drag == nil && (sizeChanged || active || g.transform.Scale == 0) {
		g.fit()
	}
	g.paint(p, r, t, selected)
	return active && !reduced
}

func noteGraphEdgeColors(t *ui.Theme) [3]ui.Color {
	if t.Dark {
		return [3]ui.Color{ui.Hex("#8db5ec"), ui.Hex("#b698cf"), t.TextMuted}
	}
	return [3]ui.Color{ui.Hex("#386bb1"), ui.Hex("#80549e"), t.TextMuted}
}

func drawNoteGraphEdge(p *ui.Painter, x, y, xx, yy float32, kind int, color ui.Color) {
	width := float32(1)
	switch kind {
	case graphWiki:
		width = 1.6
	case graphTag:
		dx, dy := xx-x, yy-y
		p.Line(x, y, x+dx*.42, y+dy*.42, 1.3, color)
		p.Line(x+dx*.57, y+dy*.57, xx, yy, 1.3, color)
		return
	}
	p.Line(x, y, xx, yy, width, color)
}

func (g *noteLibraryGraphState) paint(p *ui.Painter, r ui.Rect, t *ui.Theme, selected string) {
	if len(g.runs) != len(g.labels) || g.font != t.Font {
		g.font = t.Font
		g.runs = make([]ui.TextRun, len(g.labels))
		g.textWidths = make([]float32, len(g.labels))
		font := ui.Font{Size: 11, Family: g.font}
		for i, label := range g.labels {
			g.runs[i] = p.PrepareTextRun(label, font)
			g.textWidths[i] = p.TextWidth(label, font)
		}
	}
	p.ReserveOps(len(g.edges)*8 + len(g.runs)*20)
	g.placeLabels(r.W, r.H, selected)
	tr := g.transform
	position := func(n notegraph.RelationNode) (float32, float32) {
		return r.X + float32(tr.X+n.X*tr.Scale), r.Y + float32(tr.Y+n.Y*tr.Scale)
	}
	colors := noteGraphEdgeColors(t)
	for _, edge := range g.edges {
		a, b := g.snapshot.Nodes[edge.from], g.snapshot.Nodes[edge.to]
		x, y := position(a)
		xx, yy := position(b)
		color := colors[edge.kind].Mix(t.Surface, .44)
		if g.hover != "" {
			if a.ID == g.hover || b.ID == g.hover {
				color = colors[edge.kind]
			} else {
				color = color.Mix(t.Surface, .72)
			}
		}
		drawNoteGraphEdge(p, x, y, xx, yy, edge.kind, color)
	}
	for i, node := range g.snapshot.Nodes {
		bounds := g.plot[i].dot
		bounds.X, bounds.Y = bounds.X+r.X, bounds.Y+r.Y
		size := bounds.W / 2
		fill, outline := t.Surface, t.TextMuted
		if node.Type == notegraph.RelationNote {
			value, _ := notePalette(g.colors[node.NoteID], t.Dark)
			fill = ui.Hex(value)
		}
		if node.ID == g.hover || node.NoteID != "" && node.NoteID == selected || node.Pinned {
			outline = t.Accent
		}
		if g.dim(node.ID) {
			fill = fill.Mix(t.Surface, .65)
			outline = outline.Mix(t.Surface, .65)
		}
		p.Fill(bounds, fill, size)
		p.Stroke(bounds, outline, size, 1)
		if node.Pinned {
			p.Fill(ui.Rect{X: bounds.X + size - 2, Y: bounds.Y + size - 2, W: 4, H: 4}, outline, 1)
		}
	}
	for i, placed := range g.plot {
		bounds := placed.label
		if bounds.W == 0 {
			continue
		}
		bounds.X, bounds.Y = bounds.X+r.X, bounds.Y+r.Y
		text := t.Text
		if g.dim(g.snapshot.Nodes[i].ID) {
			text = t.TextMuted
		}
		p.Fill(bounds, t.Surface, 2)
		p.DrawTextRun(bounds.X+2, bounds.Y+1, g.runs[i], text)
	}
}

func (g *noteLibraryGraphState) dim(id string) bool {
	_, neighbor := g.neighbors[id]
	return g.hover != "" && !neighbor
}

func (g *noteLibraryGraphState) placeLabels(width, height float32, selected string) {
	g.plot = slices.Grow(g.plot[:0], len(g.snapshot.Nodes))[:len(g.snapshot.Nodes)]
	tr := g.transform
	for i, node := range g.snapshot.Nodes {
		r := float32(max(4, min(19, node.Radius*tr.Scale)))
		x, y := float32(tr.X+node.X*tr.Scale), float32(tr.Y+node.Y*tr.Scale)
		g.plot[i] = noteLibraryGraphPlacement{dot: ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}}
	}
	place := func(i int) {
		if g.plot[i].label.W > 0 {
			return
		}
		dot := g.plot[i].dot
		w, h := g.textWidths[i]+4, float32(16)
		for _, label := range [...]ui.Rect{
			{X: dot.X + dot.W + 2, Y: dot.Y + (dot.H-h)/2, W: w, H: h},
			{X: dot.X - w - 2, Y: dot.Y + (dot.H-h)/2, W: w, H: h},
			{X: dot.X + (dot.W-w)/2, Y: dot.Y + dot.H + 2, W: w, H: h},
			{X: dot.X + (dot.W-w)/2, Y: dot.Y - h - 2, W: w, H: h},
		} {
			if label.X < 0 || label.Y < 0 || label.X+w > width || label.Y+h > height {
				continue
			}
			blocked := false
			for _, other := range g.plot {
				if graphRectsOverlap(label, other.dot) || graphRectsOverlap(label, other.label) {
					blocked = true
					break
				}
			}
			if !blocked {
				g.plot[i].label = label
				break
			}
		}
	}
	if i, ok := g.indices[g.hover]; ok {
		place(i)
	}
	if i, ok := g.indices["note:"+selected]; ok {
		place(i)
	}
	for i, node := range g.snapshot.Nodes {
		if node.Type == notegraph.RelationNote {
			place(i)
		}
	}
	for i, node := range g.snapshot.Nodes {
		if node.Type != notegraph.RelationNote {
			place(i)
		}
	}
}

func graphRectsOverlap(a, b ui.Rect) bool {
	return b.W > 0 && a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}
