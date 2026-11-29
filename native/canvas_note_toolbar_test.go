package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const (
	noteToolbarSelector = "label:便签工具栏"
	noteColorSelector   = "role:combobox 便签颜色"
)

func TestNSGoCanvasNoteToolbar(t *testing.T) {
	a, id := newCanvasNoteResizeFixture()
	a.store = testStore(t)
	e := a.editor
	app := desktopFixture(t, a.view, 1000, 680, true)
	at := noteResizeFixturePoint(e, id, .5, .5)
	app.HoverAt(canvasSelector, at)
	toolbar := app.Find(noteToolbarSelector).Bounds()
	if toolbar.Size.Width != 142 || toolbar.Size.Height != 40 ||
		len(app.Query("label:放大图片")) != 0 || len(app.Query("label:下载图片")) != 0 {
		t.Fatal("note toolbar has the wrong size or picture actions", toolbar)
	}
	if len(app.Query("label:钉到桌面")) != 1 {
		t.Fatal("note toolbar has no desktop pin action")
	}
	app.HoverAt(canvasSelector, core.Point{X: at.X, Y: at.Y - defaultNoteHeight/2 - 5})
	app.Advance(2 * nodeToolbarDismissDelay)
	app.Find(noteToolbarSelector)
	app.HoverAt(canvasSelector, core.Point{X: 45, Y: 45})
	app.Advance(nodeToolbarDismissDelay / 2)
	app.Find(noteToolbarSelector)
	app.Advance(nodeToolbarDismissDelay)
	if len(app.Query(noteToolbarSelector)) != 0 {
		t.Fatal("note toolbar remained after pointer left")
	}
	app.Focus(canvasSelector)
	app.Key("tab")
	if !e.Selection[id] || len(e.selectedImages()) != 0 || len(a.draftSelection) != 0 {
		t.Fatal("note selection also selected a picture for the inspector")
	}
	app.Key("shift+enter")
	app.Advance(20 * time.Millisecond)
	if !app.Find(noteColorSelector).Focused {
		t.Fatal("keyboard shortcut did not focus the color control")
	}
	app.Key("down")
	for _, color := range canvasNoteColorLabels {
		app.Find("label:" + color)
	}
	app.Key("end")
	app.Key("escape")
	if e.resolvedNote(*e.Node(id)).NoteColor != "butter" || len(e.undo) != 0 || len(app.Query("label:石墨灰")) != 0 {
		t.Fatal("Escape applied a color or left the menu open")
	}
	app.Key("down")
	app.Key("down")
	app.Key("enter")
	if e.resolvedNote(*e.Node(id)).NoteColor != "rose" || a.notes.color != "rose" || len(e.undo) != 1 || len(app.Query("label:玫瑰粉")) != 0 {
		t.Fatal("keyboard did not choose and close the color menu")
	}
	reopened, err := newDesktop(a.store)
	if err != nil || reopened.notes.color != "rose" {
		t.Fatalf("reopening did not restore last color: %v", err)
	}
	app.Focus(canvasSelector)
	app.Key("mod+z")
	if e.resolvedNote(*e.Node(id)).NoteColor != "butter" || a.notes.color != "rose" {
		t.Fatal("undo did not restore the note independently of the preference")
	}
	app.Key("n")
	app.Advance(20 * time.Millisecond)
	if a.notes.active == nil || a.notes.active.node.NoteColor != "rose" {
		t.Fatal("new note did not inherit the selected color")
	}
	app.PressAt(canvasSelector, core.Point{X: 45, Y: 45})
	app.HoverAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
	app.Press("role:button 锁定便签位置")
	if !e.Node(id).PositionLocked {
		t.Fatal("toolbar did not lock the note position")
	}
	app.Press("role:button 解锁便签位置")
	if e.Node(id).PositionLocked {
		t.Fatal("toolbar did not unlock the note position")
	}
	app.Press("label:锁定画布布局")
	app.HoverAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
	app.Find("label:画布布局已锁定")
	app.PressAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	app.HoverAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
	if a.notes.active == nil || len(app.Query(noteToolbarSelector)) != 0 {
		t.Fatal("editing an existing note did not hide its toolbar")
	}
	app.PressAt(canvasSelector, core.Point{X: 45, Y: 45})
	if a.notes.active != nil {
		t.Fatal("leaving the note did not finish editing")
	}
	app.HoverAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
	app.Press("role:button 删除便签")
	if e.Node(id) != nil || len(e.Trash) != 1 || e.Trash[0].Node.ID != id {
		t.Fatal("toolbar did not move the note to the recycle bin")
	}
	app.Key("mod+z")
	if e.Node(id) == nil {
		t.Fatal("removed note was not restored by undo")
	}
}

func TestNativeCanvasNoteToolbarScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit pixels and keyboard events")
	}
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, appearance := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, appearance)
			t.Run(name, func(t *testing.T) {
				a, id := newCanvasNoteResizeFixture()
				a.appearance = appearance
				e := a.editor
				n := e.Node(id)
				n.NoteSize.Y = 102
				n.Config.Text = canvasNoteTestBody
				app := desktopFixture(t, a.view, size.w, size.h, true)
				at := noteResizeFixturePoint(e, id, .5, .5)
				app.HoverAt(canvasSelector, at)
				app.Hover(noteColorSelector)
				app.Advance(2 * hintDelay)
				app.Screenshot(name + "-toolbar")
				app.PressAt(canvasSelector, at)
				if !e.Selection[id] || !app.Find(canvasSelector).Focused {
					t.Fatal("AppKit did not select the note and focus the canvas")
				}
				app.Key("shift+enter")
				app.Advance(20 * time.Millisecond)
				if !app.Find(noteColorSelector).Focused {
					t.Fatal("AppKit did not focus the toolbar from the canvas")
				}
				app.Key("down")
				app.Find("label:便签颜色菜单")
				app.Key("down")
				app.Screenshot(name + "-colors")
				app.Key("enter")
				if e.resolvedNote(*e.Node(id)).NoteColor != "rose" || len(e.undo) != 1 {
					t.Fatal("AppKit keyboard did not select the next color")
				}
			})
		}
	}
}
