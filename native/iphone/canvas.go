package main

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
)

const minZoom, maxZoom = 0.04, 6

type screenBox struct{ x, y, w, h float32 }

func (b screenBox) inside(p core.Point) bool {
	return float32(p.X) >= b.x && float32(p.X) <= b.x+b.w &&
		float32(p.Y) >= b.y && float32(p.Y) <= b.y+b.h
}

func (b screenBox) enlarged() screenBox {
	w, h := max(b.w, 44), max(b.h, 44)
	return screenBox{b.x + (b.w-w)/2, b.y + (b.h-h)/2, w, h}
}

func (b screenBox) within(size core.Size) bool {
	return b.x+b.w > 0 && b.y+b.h > 0 && b.x < float32(size.Width) && b.y < float32(size.Height)
}

func validGeometry(n companion.Node) bool {
	return n.Width > 0 && n.Height > 0 &&
		math.Abs(n.X)+math.Abs(n.Y)+n.Width+n.Height < math.MaxFloat32/32
}

func (v viewport) screen(x, y float64, size core.Size) (float32, float32) {
	return float32((x-v.X)*v.Zoom + float64(size.Width)/2), float32((y-v.Y)*v.Zoom + float64(size.Height)/2)
}

func (v viewport) node(n companion.Node, size core.Size) screenBox {
	x, y := v.screen(n.X, n.Y, size)
	return screenBox{x, y, float32(n.Width * v.Zoom), float32(n.Height * v.Zoom)}
}

func (v viewport) transform(size core.Size, from, to core.Point, factor float64) viewport {
	if v.Zoom == 0 {
		v.Zoom = 1
	}
	scale := min(max(v.Zoom*factor, minZoom), maxZoom)
	x := float64(size.Width) / 2
	y := float64(size.Height) / 2
	return viewport{
		X:    v.X + (float64(from.X)-x)/v.Zoom - (float64(to.X)-x)/scale,
		Y:    v.Y + (float64(from.Y)-y)/v.Zoom - (float64(to.Y)-y)/scale,
		Zoom: scale,
	}
}

func fitViewport(board *companion.Board, size core.Size) viewport {
	left, top := math.Inf(1), math.Inf(1)
	right, bottom := math.Inf(-1), math.Inf(-1)
	for _, n := range board.Nodes {
		if validGeometry(n) {
			left, top = min(left, n.X), min(top, n.Y)
			right, bottom = max(right, n.X+n.Width), max(bottom, n.Y+n.Height)
		}
	}
	if math.IsInf(left, 1) {
		return viewport{Zoom: 1}
	}
	w, h := max(float64(size.Width)-36, 1), max(float64(size.Height)-44, 1)
	return viewport{X: left + (right-left)/2, Y: top + (bottom-top)/2,
		Zoom: min(max(min(w/(right-left), h/(bottom-top)), minZoom), 1.4)}
}

func (a *phone) fitInitial(s *boardSession) {
	if s.view.GetUntracked().Zoom == 0 && s.size.Width > 0 && s.size.Height > 0 {
		if board := s.board.GetUntracked(); board != nil && len(board.Nodes) > 0 {
			s.view.Set(fitViewport(board, s.size))
		}
	}
}

func (a *phone) fitBoard(s *boardSession) {
	if board := s.board.GetUntracked(); board != nil {
		s.view.Set(fitViewport(board, s.size))
		a.rememberView(s)
		a.scheduleThumbnails()
	}
}

func (a *phone) focusPhone(s *boardSession, id string) {
	if n, ok := findNode(s.board.GetUntracked(), id); ok && validGeometry(n) {
		size := s.size
		scale := s.view.GetUntracked().Zoom
		if size.Width > 0 && size.Height > 0 {
			scale = max(scale, min((float64(size.Width)-36)/n.Width, (float64(size.Height)-44)/n.Height, 1.5))
		}
		s.view.Set(viewport{X: n.X + n.Width/2, Y: n.Y + n.Height/2, Zoom: max(scale, minZoom)})
		a.rememberView(s)
		a.showTasks.Set(false)
		a.scheduleThumbnails()
	}
}

func (a *phone) zoomBy(s *boardSession, at core.Point, factor float64) {
	s.view.Set(s.view.GetUntracked().transform(s.size, at, at, factor))
	a.rememberView(s)
	a.scheduleThumbnails()
}

type canvasGesture struct {
	count     int
	start     core.Point
	last      core.Point
	distance  float64
	moved     bool
	holdTimer func() bool
	recording bool
}

func (g *canvasGesture) cancelHold() {
	if g.holdTimer != nil {
		g.holdTimer()
		g.holdTimer = nil
	}
}

func (a *phone) armImageSpeech(s *boardSession, at core.Point) {
	board := s.board.GetUntracked()
	id := hitNode(board, s.view.GetUntracked(), s.size, at)
	n, ok := findNode(board, id)
	if !ok || n.AssetVersionID == "" || a.capture != nil {
		return
	}
	ref := companion.Reference{NodeID: id, AssetVersionID: n.AssetVersionID}
	s.gesture.holdTimer = a.cx.AfterFunc(450*time.Millisecond, func() {
		g := &s.gesture
		g.holdTimer = nil
		if g.count != 1 || g.moved || a.capture != nil || !a.foreground || a.active.GetUntracked() != s.id {
			return
		}
		current, ok := findNode(s.board.GetUntracked(), id)
		if !ok || current.AssetVersionID != ref.AssetVersionID {
			return
		}
		if !s.multi.GetUntracked() || !slices.Contains(s.selection.GetUntracked(), ref) {
			a.chooseNode(s, id)
		}
		if slices.Contains(s.selection.GetUntracked(), ref) {
			g.recording = true
			a.startCapture(s, s.selectedTarget())
		}
	})
}

func (a *phone) canvasTouches(s *boardSession, e core.TouchEvent) {
	g := &s.gesture
	if e.Phase == core.TouchCancel {
		g.cancelHold()
		if g.recording && a.capture != nil && a.capture.board == s {
			a.preserveSpeech(a.capture, "录音已取消，草稿已保留。")
		}
		if g.moved {
			a.rememberView(s)
		}
		*g = canvasGesture{}
		return
	}
	var pair [2]core.Point
	var center, released core.Point
	n := 0
	for _, t := range e.Touches {
		if e.Phase == core.TouchEnd && t.Changed {
			released = t.Position
			continue
		}
		if n < len(pair) {
			pair[n] = t.Position
		}
		center.X += t.Position.X
		center.Y += t.Position.Y
		n++
	}
	if n == 0 {
		g.cancelHold()
		if g.recording {
			if a.capture != nil && a.capture.board == s {
				a.finishSpeech()
			}
		} else if g.count > 0 && g.moved {
			a.rememberView(s)
		} else if g.count == 1 && gap(g.start, released) < 7 {
			a.chooseNode(s, hitNode(s.board.GetUntracked(), s.view.GetUntracked(), s.size, released))
		}
		*g = canvasGesture{}
		return
	}
	p := core.Point{X: center.X / core.Points(n), Y: center.Y / core.Points(n)}
	distance := 0.0
	if n >= 2 {
		distance = gap(pair[0], pair[1])
	}
	if n != g.count {
		if g.count == 0 {
			g.start = p
			if n == 1 {
				a.armImageSpeech(s, p)
			}
		} else {
			g.cancelHold()
		}
		g.moved = g.moved || n > 1
		g.count, g.last, g.distance = n, p, distance
		return
	}
	if !g.moved && gap(g.start, p) < 7 {
		return
	}
	g.cancelHold()
	if g.recording {
		return
	}
	scale := 1.0
	if g.distance > 1 && distance > 1 {
		scale = distance / g.distance
	}
	s.view.Set(s.view.GetUntracked().transform(s.size, g.last, p, scale))
	g.last, g.distance, g.moved = p, distance, true
	a.scheduleThumbnails()
}

func gap(a, b core.Point) float64 {
	return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
}

func hitNode(board *companion.Board, view viewport, size core.Size, p core.Point) string {
	if board == nil {
		return ""
	}
	nearest, distance := "", math.Inf(1)
	for i := len(board.Nodes) - 1; i >= 0; i-- {
		n := board.Nodes[i]
		if !validGeometry(n) {
			continue
		}
		b := view.node(n, size)
		if b.inside(p) {
			return n.ID
		}
		if b.enlarged().inside(p) && b.within(size) {
			if d := gap(p, core.Point{X: core.Points(b.x + b.w/2), Y: core.Points(b.y + b.h/2)}); d < distance {
				nearest, distance = n.ID, d
			}
		}
	}
	return nearest
}

func (a *phone) canvasSurface(cx *core.Scope, s *boardSession) core.Node {
	return core.View{
		TestID: "canvas-touch-area",
		Style:  core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0), Overflow: core.Hidden, CornerRadius: 10},
		OnLayout: func(b core.Bounds) {
			s.size = b.Size
			a.fitInitial(s)
			a.scheduleThumbnails()
		},
		OnTouch: func(e core.TouchEvent) { a.canvasTouches(s, e) },
		OnWheel: func(e core.WheelEvent) { a.zoomBy(s, e.Position, math.Exp(-float64(e.Delta.Y)/240)) },
		Children: []core.Node{core.Canvas{
			TestID: "spatial-canvas", Label: "空间画布",
			Style: core.Style{FlexGrow: 1},
			OnAccessibilityAction: func(e core.CanvasActionEvent) {
				if e.Action == core.ActionActivate {
					a.chooseNode(s, e.NodeID)
				}
			},
			Draw: func(d *core.Drawing, size core.Size) { a.paintCanvas(cx, s, d, size) },
		}},
	}
}

func (a *phone) paintCanvas(cx *core.Scope, s *boardSession, d *core.Drawing, size core.Size) {
	p := colors(cx)
	view := s.view.Get()
	if view.Zoom < minZoom || view.Zoom > maxZoom {
		view = viewport{Zoom: 1}
	}
	drawGrid(d, p, view, size)
	board := s.board.Get()
	if board == nil {
		return
	}
	_ = a.thumbs.changed.Get()
	refs := a.visibleTarget(s).References
	selected := make(map[string]bool)
	for _, ref := range s.selection.Get() {
		selected[ref.NodeID] = true
	}
	selected[s.inspection.Get()] = true
	labels := make(map[companion.Reference]string, len(refs))
	for i, ref := range refs {
		labels[ref] = referenceLabel(i)
	}
	boxes := make(map[string]screenBox, len(board.Nodes))
	for _, n := range board.Nodes {
		if validGeometry(n) {
			boxes[n.ID] = view.node(n, size)
		}
	}
	drawEdges(d, p, board.Edges, boxes, size)
	runByNode := make(map[string]companion.Run)
	for _, run := range board.Runs {
		if _, exists := runByNode[run.NodeID]; !exists {
			runByNode[run.NodeID] = run
		}
	}
	for _, n := range board.Nodes {
		b, visible := boxes[n.ID]
		if !visible || !b.within(size) {
			continue
		}
		label, run := labels[companion.Reference{NodeID: n.ID, AssetVersionID: n.AssetVersionID}], runByNode[n.ID]
		thumb := a.thumbs.files[thumbnailKey{s.id, n.AssetVersionID}]
		drawCanvasNode(d, p, b, n, label, thumb, run, selected[n.ID], view.Zoom)
		d.Node(core.CanvasNode{
			ID: n.ID, TestID: "node-" + n.ID, Bounds: boxBounds(b.enlarged(), size),
			Role: core.RoleButton, Label: nodeTitle(n), Selected: selected[n.ID],
			ValueText: canvasNodeValue(n, label, run),
			Actions:   core.CanvasActionActivate,
		})
	}
}

func boxBounds(b screenBox, size core.Size) core.Bounds {
	left, top := max(0, b.x), max(0, b.y)
	w, h := min(b.x+b.w, float32(size.Width))-left, min(b.y+b.h, float32(size.Height))-top
	return core.Bounds{Origin: core.Point{X: core.Points(left), Y: core.Points(top)}, Size: core.Size{Width: core.Points(w), Height: core.Points(h)}}
}

func canvasNodeValue(n companion.Node, label string, run companion.Run) string {
	var parts []string
	if label != "" {
		parts = append(parts, "参考 "+label)
	}
	if n.Text != "" {
		parts = append(parts, n.Text)
	}
	if run.Status != "" {
		parts = append(parts, runLabel(run.Status))
	}
	return strings.Join(parts, "，")
}

func drawGrid(d *core.Drawing, p palette, v viewport, size core.Size) {
	w, h := float32(size.Width), float32(size.Height)
	d.SetFillColor(p.canvas).FillRect(0, 0, w, h)
	if w == 0 || h == 0 {
		return
	}
	step := v.Zoom * 56
	for step < 14 {
		step *= 2
	}
	x, y := v.screen(0, 0, size)
	startX := math.Mod(math.Mod(float64(x), step)+step, step)
	startY := math.Mod(math.Mod(float64(y), step)+step, step)
	d.SetFillColor(p.dot)
	for y := float32(startY); y < h; y += float32(step) {
		for x := float32(startX); x < w; x += float32(step) {
			d.FillRect(x, y, 1, 1)
		}
	}
}

func drawEdges(d *core.Drawing, p palette, edges []companion.Edge, nodes map[string]screenBox, size core.Size) {
	d.SetStrokeColor(p.edge).SetLineWidth(1.3)
	for _, edge := range edges {
		from, f := nodes[edge.Source]
		to, t := nodes[edge.Target]
		if !f || !t {
			continue
		}
		x1, y1, x2, y2 := from.x+from.w, from.y+from.h/2, to.x, to.y+to.h/2
		if from.x+from.w/2 > to.x+to.w/2 {
			x1, x2 = from.x, to.x+to.w
		}
		if max(x1, x2) < 0 || min(x1, x2) > float32(size.Width) ||
			max(y1, y2) < 0 || min(y1, y2) > float32(size.Height) {
			continue
		}
		mid := (x1 + x2) / 2
		d.BeginPath().MoveTo(x1, y1).CubicTo(mid, y1, mid, y2, x2, y2).Stroke()
	}
}

func drawCanvasNode(d *core.Drawing, p palette, b screenBox, n companion.Node, label string, thumb thumbnail, run companion.Run, selected bool, scale float64) {
	r := min(float32(10*scale), b.w/4, b.h/4)
	fill := p.surface
	if n.Kind == "note" {
		fill = core.RGB(0xfff2a8)
		if p.dark {
			fill = core.RGB(0x454029)
		}
	}
	d.SetFillColor(fill).BeginPath().RoundRect(b.x, b.y, b.w, b.h, r).Fill()
	d.Save().BeginPath().RoundRect(b.x, b.y, b.w, b.h, r).Clip()
	switch n.Kind {
	case "note", "text":
		if s := float32(min(15*scale, 38)); s >= 4 {
			inset := float32(12 * scale)
			drawTextBlock(d, p.ink, n.Text, screenBox{b.x + inset, b.y + inset, b.w - 2*inset, b.h - 2*inset}, s)
		}
	default:
		if len(thumb.source.Data) > 0 {
			src := thumb.source
			scale := min(b.w/float32(src.Size.Width), b.h/float32(src.Size.Height))
			w, h := float32(src.Size.Width)*scale, float32(src.Size.Height)*scale
			d.DrawImageIn(src, b.x+(b.w-w)/2, b.y+(b.h-h)/2, w, h)
		} else if b.w >= 44 && b.h >= 24 {
			text := nodeTitle(n)
			if !thumb.retryAt.IsZero() {
				text = "缩略图不可用"
			}
			top := float32(10)
			if label != "" {
				top = 27
			}
			drawTextBlock(d, p.muted, text, screenBox{b.x + 10, b.y + top, b.w - 20, b.h - top - 8}, 11)
		}
	}
	d.Restore()
	if n.Kind != "text" || selected {
		border, line := p.rule, float32(1)
		if selected {
			border, line = p.accent, 2
		}
		d.SetStrokeColor(border).SetLineWidth(line).BeginPath().RoundRect(b.x, b.y, b.w, b.h, r).Stroke()
	}
	if label != "" {
		drawCanvasTag(d, p.button, p.onButton, label, b.x+4, b.y+4)
	}
	if run.Status != "" && run.Status != "succeeded" && b.w >= 54 && b.h >= 44 {
		ink := p.ink
		if run.Status == "failed" || run.Status == "unknown" {
			ink = p.warning
		}
		drawCanvasTag(d, p.surface, ink, runLabel(run.Status), b.x+4, b.y+b.h-23)
	}
}

func drawCanvasTag(d *core.Drawing, fill, ink core.Color, label string, x, y float32) {
	font := core.Font{Size: 10, Weight: core.FontWeightSemibold, Language: "zh-Hans"}
	w := max(d.MeasureText(label, font)+12, 19)
	d.SetFillColor(fill).BeginPath().RoundRect(x, y, w, 19, 5).Fill()
	d.SetFillColor(ink).SetTextAlign(core.TextAlignCenter).SetTextBaseline(core.BaselineMiddle).
		FillText(label, x+w/2, y+9.5, font).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineAlphabetic)
}

func drawTextBlock(d *core.Drawing, ink core.Color, text string, b screenBox, size float32) {
	if text == "" || b.w <= 0 || b.h < size {
		return
	}
	font := core.Font{Size: core.Points(size), Language: "zh-Hans"}
	d.SetFillColor(ink)
	y, lineHeight := b.y+size, size*1.35
	for line := range strings.SplitSeq(text, "\n") {
		for {
			linePart := line
			if len(line) > 160 {
				linePart = line[:160]
				for !utf8.ValidString(linePart) {
					linePart = linePart[:len(linePart)-1]
				}
			}
			for d.MeasureText(linePart, font) > b.w && linePart != "" {
				_, bytes := utf8.DecodeLastRuneInString(linePart)
				linePart = linePart[:len(linePart)-bytes]
			}
			if linePart == "" && line != "" {
				break
			}
			d.FillText(linePart, b.x, y, font)
			y += lineHeight
			if y > b.y+b.h {
				return
			}
			line = line[len(linePart):]
			if line == "" {
				break
			}
		}
	}
}

func runLabel(status string) string {
	switch status {
	case "queued":
		return "排队中"
	case "running", "generating":
		return "生成中"
	case "succeeded":
		return "已生成"
	case "failed":
		return "生成失败"
	case "cancelled":
		return "已取消"
	case "unknown":
		return "结果待查询"
	default:
		return status
	}
}
