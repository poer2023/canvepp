package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestNSGoCanvasContextMenuUsesSecondaryClickTarget(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.View = Viewport{Zoom: 1}
	e.Node("0").Position = Point{40, 40}
	e.Node("2").Position = Point{300, 40}
	e.Selection["0"] = true
	app := desktopFixture(t, a.view, 1440, 900, true)
	bounds := app.Find(canvasSelector).Bounds()
	e.Node("1").Position = Point{float64(bounds.Size.Width/2 - 32), float64(bounds.Size.Height/2 - 32)}

	// RightClick uses the center of the canvas. The mouse was last over node 0.
	app.HoverAt(canvasSelector, core.Point{X: 65, Y: 65})
	app.RightClick(canvasSelector)
	if len(e.Selection) != 1 || !e.Selection["1"] || a.gesture != "" {
		t.Fatal("secondary click did not select its own target", e.Selection, a.pointer, a.gesture)
	}
	app.ClosePopup()

	e.Selection["0"] = true
	app.RightClick(canvasSelector)
	if len(e.Selection) != 2 || !e.Selection["0"] || !e.Selection["1"] {
		t.Fatal("secondary click on a selected image broke the selection", e.Selection)
	}
	app.ClosePopup()

	delete(e.Selection, "1")
	app.HoverAt(canvasSelector, core.Point{X: 65, Y: 65})
	app.RightClick(canvasSelector)
	app.ChoosePopup("删除")
	if e.Node("1") != nil || e.Node("0") == nil || len(e.Trash) != 1 {
		t.Fatal("menu deleted an image from the previously selected group", e.Selection, e.Trash)
	}
}

func TestNSGoCanvasTextWrapsWithinItsHitBox(t *testing.T) {
	a := testDesktop()
	a.createCanvas()
	e := a.editor
	e.View = Viewport{Zoom: 1}
	app := desktopFixture(t, a.view, 1440, 900, true)
	app.Press("label:文字工具")
	app.PressAt(canvasSelector, core.Point{X: 110, Y: 114})
	app.Advance(20 * time.Millisecond)
	value := strings.Repeat("中文说明 e\u0301 ", 9) + "连续文字测试"
	app.Type(textSelector, value)
	field := app.Find(textSelector).Bounds()
	app.Key("mod+enter")

	n := &e.Project.Graph.Nodes[0]
	if n.Config.Text != value || n.TextSize.X > canvasTextW+2*canvasTextPad || math.Abs(float64(field.Size.Height)-n.TextSize.Y-2) > 1 {
		t.Fatal("saved text did not keep the editable text's bounds", n.TextSize, field.Size)
	}
	var rendered strings.Builder
	previousY, lines := float32(0), 0
	for _, child := range app.Find(canvasSelector).Children {
		for _, op := range child.Ops {
			if op.Kind != core.DrawFillText || op.Font.Size != canvasTextPt {
				continue
			}
			if lines > 0 && math.Abs(float64(op.Y-previousY)-canvasTextPt*canvasTextLeading) > .01 {
				t.Fatal("painted canvas text uses a different line spacing", previousY, op.Y)
			}
			if strings.HasPrefix(op.Text, "\u0301") {
				t.Fatal("wrapping split a combining mark from its grapheme", op.Text)
			}
			rendered.WriteString(op.Text)
			previousY = op.Y
			lines++
		}
	}
	if lines < 2 || rendered.String() != value {
		t.Fatal("canvas did not draw each saved line", lines, rendered.String())
	}

	// Revalidate an outdated extent as the renderer would for a saved canvas.
	wantSize, at := n.TextSize, n.Position
	n.TextSize = Point{36, 34}
	e.reindex()
	app.Press("label:放大画布")
	hit := Point{at.X + 20, at.Y + wantSize.Y - 6}
	if n.TextSize != wantSize || n.Position != at || e.Hit(hit) != n.ID || len(e.undo) != 1 {
		t.Fatal("updating the hit box changed the node position or history", n.TextSize, n.Position, e.Hit(hit), e.undo)
	}
}

func TestNSGoCanvasOriginalPreviewFitsAndKeepsEditorSelection(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.View = Viewport{Zoom: 1}
	n := e.Node("0")
	n.Asset = "sample-photo"
	e.Assets[n.Asset] = Asset{ID: n.Asset, Name: "测试原图.png", Width: 800, Height: 400}
	app := desktopFixture(t, a.view, 1440, 900, true)
	point := core.Point{X: 130, Y: 115}
	app.PressAt(canvasSelector, point)
	app.PressAt(canvasSelector, point)
	const preview = "label:原图预览"
	bounds := app.Find(preview).Bounds()
	want := math.Min(float64(bounds.Size.Width)/800, float64(bounds.Size.Height)/400)
	if !a.previewOpen || math.Abs(a.previewView.Zoom-want) > .01 {
		t.Fatal("original preview did not fit the image's aspect ratio", a.previewView, bounds)
	}
	app.Key("delete")
	if e.Node(n.ID) == nil || !e.Selection[n.ID] {
		t.Fatal("original preview let Delete reach the canvas")
	}
	center := Point{float64(bounds.Size.Width) / 2, float64(bounds.Size.Height) / 2}
	worldAtCenter := func() Point {
		v := a.previewView
		return Point{(center.X - v.X) / v.Zoom, (center.Y - v.Y) / v.Zoom}
	}
	anchor := worldAtCenter()
	app.Wheel(preview, core.Point{Y: 40}, core.Modifiers{})
	world := worldAtCenter()
	if a.previewView.Zoom <= want || math.Hypot(world.X-anchor.X, world.Y-anchor.Y) > .02 {
		t.Fatal("original preview wheel did not zoom around its pointer", a.previewView, anchor, world)
	}
	app.Key("escape")
	app.Advance(20 * time.Millisecond)
	if a.previewOpen || !e.Selection[n.ID] || !app.Find(canvasSelector).Focused {
		t.Fatal("closing original preview did not return to the existing canvas selection", e.Selection, a.previewOpen)
	}
}

func TestNSGoImageToolbarStaysReachableFromTheImage(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.View = Viewport{Zoom: 1}
	e.Node("0").Position = Point{80, 180}
	e.Node("1").Position = Point{420, 180}
	e.Node("2").Position = Point{780, 450}
	app := desktopFixture(t, a.view, 1440, 900, true)
	lock := "label:" + a.nodeLockLabel(e.Node("0"))

	app.HoverAt(canvasSelector, core.Point{X: 95, Y: 190})
	app.Find(lock)
	// Leave by the image's side, outside the narrow strip under the toolbar.
	app.HoverAt(canvasSelector, core.Point{X: 95, Y: 174})
	app.Advance(90 * time.Millisecond)
	if len(app.Query(lock)) != 1 {
		t.Fatal("the toolbar closed while the pointer crossed the gap")
	}
	app.Hover(lock)
	app.Advance(400 * time.Millisecond)
	app.Press(lock)
	if !e.Node("0").PositionLocked || e.Node("1").PositionLocked || len(e.Selection) != 0 {
		t.Fatal("the toolbar did not lock the hovered image independently of the canvas selection")
	}

	app.HoverAt(canvasSelector, core.Point{X: 650, Y: 450})
	app.Advance(400 * time.Millisecond)
	unlock := "label:" + a.nodeLockLabel(e.Node("0"))
	if len(app.Query(unlock)) != 0 {
		t.Fatal("the toolbar was still visible after leaving it")
	}
	app.HoverAt(canvasSelector, core.Point{X: 440, Y: 190})
	app.Press(lock)
	if !e.Node("1").PositionLocked || !e.Node("0").PositionLocked {
		t.Fatal("the toolbar did not follow the next image")
	}
}
