package main

import (
	"fmt"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCanvasTextLayoutsShapeOnceAcrossTenCommits(t *testing.T) {
	const nodes, commits = 300, 10
	p := Project{Graph: Graph{Nodes: make([]Node, nodes)}}
	for i := range p.Graph.Nodes {
		p.Graph.Nodes[i] = Node{ID: fmt.Sprint(i), Kind: textNodeKind, Config: Config{Text: "相同正文"}}
	}
	e := newEditor(p, nil, nil)

	var surface *ui.Surface
	var shaped, built int
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, func(c *ui.Context) {
			built++
			e.syncCanvasTextBounds(func(text string, font ui.Font, wrap float32) *ui.TextLayout {
				shaped++
				return c.ShapeText(text, font, wrap)
			})
			ui.Textf(c, "commit %d", built)
		}, nil)
		return surface.Node()
	})
	if built == 0 || built > commits {
		t.Fatalf("initial view commits = %d, want between 1 and %d", built, commits)
	}
	for built < commits {
		before := built
		surface.Update(func() {})
		app.Advance(20 * time.Millisecond)
		if got := built - before; got != 1 {
			t.Fatalf("view commits per invalidation = %d, want 1", got)
		}
	}
	if shaped != nodes || len(e.textLayouts.nodes) != nodes {
		t.Fatalf("shape calls = %d, cached nodes = %d, want %d of each", shaped, len(e.textLayouts.nodes), nodes)
	}
}

func TestCanvasTextLayoutTracksEditUndoAndDelete(t *testing.T) {
	first := Node{ID: "first", Kind: textNodeKind, Config: Config{Text: "一\n二"}, TextSize: Point{1, 1}}
	second := Node{ID: "second", Kind: textNodeKind, Config: Config{Text: "三"}}
	e := newEditor(Project{Graph: Graph{Nodes: []Node{first, second}}}, nil, nil)
	var shaped []string
	shape := func(text string, font ui.Font, wrap float32) *ui.TextLayout {
		shaped = append(shaped, text)
		return ui.ShapeText(text, font, wrap)
	}
	e.syncCanvasTextBounds(shape)
	originalSize := e.Node(first.ID).TextSize
	if originalSize == first.TextSize || len(shaped) != 3 {
		t.Fatal("initial bounds were not measured", originalSize, shaped)
	}

	edited := *e.Node(first.ID)
	edited.Config.Text = "一\n较长的第二段"
	e.Edit(edited)
	shaped = nil
	e.syncCanvasTextBounds(shape)
	if len(shaped) != 1 || shaped[0] != "较长的第二段" || e.Node(first.ID).TextSize.X <= originalSize.X {
		t.Fatal("edit did not update only the changed paragraph and its bounds", shaped, e.Node(first.ID).TextSize)
	}
	e.Undo()
	e.syncCanvasTextBounds(shape)
	if e.Node(first.ID).TextSize != originalSize || e.Node(first.ID).Config.Text != first.Config.Text {
		t.Fatal("undo did not restore the text bounds", e.Node(first.ID))
	}
	e.Redo()
	e.syncCanvasTextBounds(shape)
	if e.Node(first.ID).TextSize.X <= originalSize.X {
		t.Fatal("redo did not refresh the text bounds", e.Node(first.ID))
	}

	e.deleteNodes([]Node{*e.Node(first.ID)})
	if _, ok := e.textLayouts.nodes[first.ID]; ok {
		t.Fatal("deleted node retained its layout")
	}
	shaped = nil
	e.syncCanvasTextBounds(shape)
	if len(shaped) != 0 {
		t.Fatal("deleting a node reshaped other nodes", shaped)
	}
	e.Restore(e.Trash[len(e.Trash)-1].ID)
	e.syncCanvasTextBounds(shape)
	if len(shaped) != 2 || e.Node(first.ID).Config.Text != edited.Config.Text ||
		e.Node(first.ID).TextSize.X <= originalSize.X {
		t.Fatal("restored node did not rebuild its layout", shaped, e.Node(first.ID))
	}

	font := ui.Font{Size: 32, LineHeight: canvasTextLeading}
	got := e.canvasTextLayout(second.ID, second.Config.Text, 8, font.Size, shape)
	wantW, wantH := ui.ShapeText(second.Config.Text, font, 8).Size()
	if w, h := got.Size(); w != wantW || h != wantH {
		t.Fatal("node layout kept the old width or font size", w, h)
	}
}
