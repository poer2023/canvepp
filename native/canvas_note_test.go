package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const canvasNoteTestBody = "# 拍摄计划\n**保留**原图与 *RAW*\n- [x] 相机与电池\n- [ ] 整理 `shoot/raw`\n1. [参考路线](https://example.test)\n  - ~~旧机身~~\n日出前集合 👩‍💻"

func makeCanvasNoteFixture(columns, count int, width, height float64) Project {
	p := Project{ID: "canvas-notes", Name: "画布便签验收", SchemaVersion: 1, CreatedAt: timestamp(), UpdatedAt: timestamp()}
	for i := range count {
		x := 24 + float64(i%columns)*(width+20)
		y := 24 + float64(i/columns)*(height+20)
		n := newNoteNode(p.ID, Point{x, y}, noteColors[i%len(noteColors)].Name)
		n.NoteSize = Point{width, height}
		n.Config.Text = strings.Replace(canvasNoteTestBody, "拍摄计划", fmt.Sprintf("拍摄计划 %03d", i+1), 1)
		n.Name = noteName(n.Config.Text)
		p.Graph.Nodes = append(p.Graph.Nodes, n)
	}
	return p
}

func startCanvasNoteFixture(t testing.TB, a *desktop, theme *ui.Theme, width, height core.Points, ratio float32) (*nsgotest.App, func()) {
	t.Helper()
	var surface *ui.Surface
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, func(c *ui.Context) {
			c.SetTheme(theme)
			ui.Box(c).Fill().Label("Canvas notes").Background(theme.Background).Draw(func(p *ui.Painter, r ui.Rect) {
				a.paintCanvas(p, r, false)
			})
		}, nil)
		return surface.Node()
	}, nsgotest.Size(width, height), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, PixelRatio: ratio}))
	return app, surface.Invalidate
}

func TestCanvasNoteCacheLifecycle(t *testing.T) {
	p := makeCanvasNoteFixture(1, 1, 240, 200)
	e := newEditor(p, nil, nil)
	n := p.Graph.Nodes[0]
	entry := e.canvasNoteLayout(n)
	if title := entry.firstLine(); title != "拍摄计划 001" || entry.doc.Blocks != nil {
		t.Fatalf("title = %q, parsed body = %v", title, entry.doc.Blocks != nil)
	}
	_, style := canvasNoteStyle(ui.LightTheme(), n.NoteColor)
	measures := 0
	measure := func(text string, _ ui.Font) float32 {
		measures++
		return float32(len(text) * 5)
	}
	layout := entry.bodyLayout(216, style, measure)
	if measures == 0 || entry.doc.Blocks == nil {
		t.Fatal("cold cache did not parse and measure the body")
	}
	measures = 0
	if allocs := testing.AllocsPerRun(10, func() { entry.bodyLayout(216, style, measure) }); allocs != 0 || measures != 0 {
		t.Fatalf("warm cache allocated %v and measured %d times", allocs, measures)
	}
	doc := &entry.doc.Blocks[0]
	n.NoteSize.X -= 90
	narrower := entry.bodyLayout(float32(n.NoteSize.X)-2*canvasNotePadding, style, measure)
	if narrower.Height() <= layout.Height() || &entry.doc.Blocks[0] != doc {
		t.Fatal("width change did not rewrap and retain the parsed document")
	}
	_, dark := canvasNoteStyle(ui.DarkTheme(), n.NoteColor)
	if darkLayout := entry.bodyLayout(entry.width, dark, measure); darkLayout == narrower || &entry.doc.Blocks[0] != doc {
		t.Fatal("theme change did not refresh layout colors and retain the parsed document")
	}
	n.Config.Text = "  \n# **新标题**\n第二行"
	if changed := e.canvasNoteLayout(n); changed != entry || entry.layout != nil || entry.doc.Blocks != nil || entry.firstLine() != "新标题" {
		t.Fatal("body change did not invalidate parsed text, layout and title")
	}
	entry.bodyLayout(216, dark, measure)
	e.deleteNodes([]Node{n})
	if e.noteLayouts[n.ID] != nil {
		t.Fatal("deleted node retained its layout cache")
	}
	e.Undo()
	if e.canvasNoteLayout(*e.Node(n.ID)) == entry {
		t.Fatal("restored node reused its deleted cache")
	}
	e.Project.Graph.Nodes = nil
	e.reindex()
	if len(e.noteLayouts) != 0 {
		t.Fatal("reindex retained a removed node's layout cache")
	}
}

func TestCanvasNotePaintCachesOnlyVisibleNotes(t *testing.T) {
	p := makeCanvasNoteFixture(20, 301, 96, 96)
	p.Graph.Nodes[300].Position.X = 10000
	e := newEditor(p, nil, nil)
	// Fit only the first 300 notes. The last note stays offscreen.
	fit := newEditor(Project{Graph: Graph{Nodes: p.Graph.Nodes[:300]}}, nil, nil)
	fit.Fit(1000, 680)
	e.View = fit.View
	a := &desktop{editor: e, frameTimes: make([]int64, 64)}
	app, invalidate := startCanvasNoteFixture(t, a, ui.LightTheme(), 1000, 680, 1)
	if len(e.noteLayouts) != 300 {
		t.Fatalf("cached %d nodes, want 300 onscreen nodes", len(e.noteLayouts))
	}
	cached := make(map[string]*noteview.Layout, 300)
	for id, entry := range e.noteLayouts {
		if entry.layout == nil || entry.doc.Blocks == nil {
			t.Fatalf("initial frame did not lay out node %s", id)
		}
		cached[id] = entry.layout
	}
	for i := range 6 {
		app.Post(func() {
			switch i {
			case 1:
				e.View.X += 5
				e.Project.Graph.Nodes[0].Position.Y += 3
			case 2:
				e.ZoomAt(Point{500, 340}, 1.25)
			case 3, 4:
				e.ZoomAt(Point{500, 340}, .5)
			case 5:
				e.View = fit.View
			}
			invalidate()
		})
		app.Settle()
		for id, entry := range e.noteLayouts {
			if entry.layout != cached[id] {
				t.Fatalf("frame %d changed the cache for node %s", i, id)
			}
		}
	}
	if a.paintCount < 7 {
		t.Fatalf("only %d paint callbacks ran", a.paintCount)
	}
}

func TestCanvasNotePaintColdZoomDegradation(t *testing.T) {
	for _, zoom := range []float64{.1, .2} {
		t.Run(fmt.Sprintf("%g", zoom), func(t *testing.T) {
			p := makeCanvasNoteFixture(20, 300, 96, 96)
			p.Graph.View = Viewport{X: 24, Y: 24, Zoom: zoom}
			a := &desktop{editor: newEditor(p, nil, nil), frameTimes: make([]int64, 64)}
			startCanvasNoteFixture(t, a, ui.LightTheme(), 1000, 680, 1)
			count := 0
			if zoom == .2 {
				count = 300
			}
			if len(a.editor.noteLayouts) != count {
				t.Fatalf("cached %d nodes, want %d", len(a.editor.noteLayouts), count)
			}
			for _, entry := range a.editor.noteLayouts {
				if !entry.titleReady || entry.title == "" || entry.doc.Blocks != nil || entry.layout != nil {
					t.Fatal("degraded frame did not use just the first line")
				}
			}
		})
	}
}

func TestCanvasNotePaintOverflowKeepsCompleteRowsAboveRule(t *testing.T) {
	p := makeCanvasNoteFixture(1, 1, 216, 102)
	p.Graph.View = Viewport{Zoom: 1}
	p.Graph.Nodes[0].Config.Text = "# TITLE\nFIRST\n- [x] HIDDEN_TASK\nNEXT"
	a := &desktop{editor: newEditor(p, nil, nil), frameTimes: make([]int64, 64)}
	app, _ := startCanvasNoteFixture(t, a, ui.LightTheme(), 1000, 680, 2)
	var drawing *nsgotest.View
	for _, child := range app.Find("label:Canvas notes").Children {
		if child.Drawing != nil {
			drawing = child
			break
		}
	}
	if drawing == nil {
		t.Fatal("note did not emit drawing commands")
	}
	var text []string
	rule := false
	for _, op := range drawing.Ops {
		if op.Kind.String() == "DrawFillText" {
			text = append(text, op.Text)
		}
		if op.Kind.String() == "DrawRoundRect" && op.X == 36 && op.Y == 113 && op.W == 192 && op.H == 1 {
			rule = true
		}
	}
	if !rule || !slices.Equal(text, []string{"TITLE", "FIRST"}) {
		t.Fatalf("overflow drew rule=%v and rows %v", rule, text)
	}
	n := p.Graph.Nodes[0]
	layout := a.editor.noteLayouts[n.ID].layout
	_, style := canvasNoteStyle(ui.LightTheme(), n.NoteColor)
	contentHeight := float32(n.NoteSize.Y) - 2*canvasNotePadding
	rowBottom := style.Body.LineHeight*(style.HeadingSizes[0]+style.Body.Size) + style.BlockGap
	if got := canvasNoteBodyHeight(layout, contentHeight, 1); math.Abs(float64(got-rowBottom)) > .01 || contentHeight-got < canvasNoteOverflowGap+1 {
		t.Fatalf("last row ends at %g, want %g with separation from the rule", got, rowBottom)
	}
}

func BenchmarkCanvasNotePaint300(b *testing.B) {
	p := makeCanvasNoteFixture(20, 300, defaultNoteWidth, defaultNoteHeight)
	e := newEditor(p, nil, nil)
	e.Fit(1100, 800)
	a := &desktop{editor: e, frameTimes: make([]int64, 2048)}
	app, invalidate := startCanvasNoteFixture(b, a, ui.LightTheme(), 1100, 800, 2)
	if len(e.noteLayouts) != 300 {
		b.Fatalf("cached %d notes before benchmark, want 300", len(e.noteLayouts))
	}
	for id, entry := range e.noteLayouts {
		if entry.layout == nil {
			b.Fatalf("node %s is below the full-text threshold", id)
		}
	}
	clear(a.frameTimes)
	fit := e.View
	for b.Loop() {
		e.View.X += 2
		e.ZoomAt(Point{550, 400}, 1.015)
		invalidate()
		app.Settle()
		e.View = fit
		invalidate()
		app.Settle()
	}
	times := slices.Clone(a.frameTimes)
	times = slices.DeleteFunc(times, func(ns int64) bool { return ns <= 0 })
	slices.Sort(times)
	b.ReportMetric(float64(times[int(float64(len(times)-1)*.95)])/1e6, "paintCPU_p95_ms")
}

func TestNativeCanvasNoteScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	for _, size := range []struct{ w, h core.Points }{{1000, 680}, {1440, 900}} {
		for _, dark := range []bool{false, true} {
			name, theme := "light", ui.LightTheme()
			if dark {
				name, theme = "dark", ui.DarkTheme()
			}
			name = fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, name)
			t.Run(name, func(t *testing.T) {
				p := makeCanvasNoteFixture(4, 7, 216, 206)
				p.Graph.View = Viewport{Zoom: 1}
				p.Graph.Nodes[3].NoteSize.Y = 102
				e := newEditor(p, nil, nil)
				e.Selection[p.Graph.Nodes[0].ID] = true
				a := &desktop{editor: e, hover: p.Graph.Nodes[1].ID, frameTimes: make([]int64, 64)}
				app, _ := startCanvasNoteFixture(t, a, theme, size.w, size.h, 2)
				app.Find("label:Canvas notes")
				app.Screenshot(name)
			})
		}
	}
}

func TestNativeCanvasNoteDegradationScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	p := makeCanvasNoteFixture(4, 7, 480, 400)
	p.Graph.View = Viewport{X: 60, Y: 60, Zoom: .11}
	a := &desktop{editor: newEditor(p, nil, nil), frameTimes: make([]int64, 64)}
	app, invalidate := startCanvasNoteFixture(t, a, ui.DarkTheme(), 1000, 680, 2)
	app.Screenshot("macos-title-only")
	app.Post(func() {
		a.editor.View.Zoom = .055
		invalidate()
	})
	app.Screenshot("macos-color-only")
}
