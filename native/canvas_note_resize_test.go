package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func newCanvasNoteResizeFixture() (*desktop, string) {
	p := makeCanvasNoteFixture(1, 1, defaultNoteWidth, defaultNoteHeight)
	p.Graph.View = Viewport{X: 20, Y: 25, Zoom: 1}
	n := &p.Graph.Nodes[0]
	n.Position = Point{120, 100}
	n.Config.Text = "# 拍摄计划\n" + strings.Repeat("保留原图并核对拍摄记录。", 6)
	n.Name = noteName(n.Config.Text)
	a := testDesktop()
	e := newEditor(p, nil, nil)
	a.editor = e
	a.editors = map[string]*Editor{p.ID: e}
	a.order = []string{p.ID}
	return a, n.ID
}

func noteResizeFixturePoint(e *Editor, id string, x, y float64) core.Point {
	r := nodeRect(*e.Node(id), e.Assets)
	v := e.View
	return core.Point{X: core.Points(v.X + (r.X+x*r.W)*v.Zoom), Y: core.Points(v.Y + (r.Y+y*r.H)*v.Zoom)}
}

func sendNoteResizePointer(a *desktop, kind ui.InputKind, p core.Point) {
	a.canvasInput(ui.InputEvent{Kind: kind, X: float32(p.X), Y: float32(p.Y)})
}

func TestCanvasNoteResizeHandleHitAndVisibility(t *testing.T) {
	a, id := newCanvasNoteResizeFixture()
	e := a.editor
	check := func(at core.Point, want ui.Cursor) {
		t.Helper()
		_, handle := a.hitCanvasNoteHandle(Point{float64(at.X), float64(at.Y)})
		if want == ui.CursorDefault {
			if handle != nil {
				t.Fatalf("unexpected resize hit at %v: %s", at, handle.cursor.Name())
			}
		} else if handle == nil || handle.cursor != want {
			t.Fatalf("resize hit at %v: %v, want %s", at, handle, want.Name())
		}
	}
	right := noteResizeFixturePoint(e, id, 1, .5)
	check(right, ui.CursorDefault)
	e.Selection[id] = true
	for _, zoom := range []float64{.5, 1, 2} {
		e.View.Zoom = zoom
		right = noteResizeFixturePoint(e, id, 1, .5)
		check(core.Point{X: right.X + 6, Y: right.Y}, ui.CursorColResize)
		check(core.Point{X: right.X + 8, Y: right.Y}, ui.CursorDefault)
		check(noteResizeFixturePoint(e, id, .5, 1), ui.CursorRowResize)
		check(noteResizeFixturePoint(e, id, 1, 1), ui.CursorNwseResize)
		check(noteResizeFixturePoint(e, id, .5, .5), ui.CursorDefault)
	}
	e.Node(id).PositionLocked = true
	check(right, ui.CursorDefault)
	e.Node(id).PositionLocked = false
	e.Project.LayoutLocked = true
	check(right, ui.CursorDefault)
	e.Project.LayoutLocked = false
	image := newNode(e.Project.ID, Point{800, 200})
	if err := e.Add([]Node{image}, nil); err != nil {
		t.Fatal(err)
	}
	e.Selection[id], e.Selection[image.ID] = true, true
	check(right, ui.CursorDefault)
	delete(e.Selection, id)
	check(noteResizeFixturePoint(e, image.ID, 1, 1), ui.CursorDefault)
	delete(e.Selection, image.ID)
	e.Selection[id] = true
	for _, ratio := range []float32{1, 2, 4} {
		a.pixelRatio = ratio
		e.View.Zoom = 47 / (defaultNoteHeight * float64(ratio))
		check(noteResizeFixturePoint(e, id, 1, 1), ui.CursorDefault)
		e.View.Zoom = 48 / (defaultNoteHeight * float64(ratio))
		check(noteResizeFixturePoint(e, id, 1, 1), ui.CursorNwseResize)
		check(noteResizeFixturePoint(e, id, 1, .5), ui.CursorColResize)
	}
}

func TestCanvasNoteResizeDirectionsAndLimits(t *testing.T) {
	cases := []struct {
		name          string
		x, y          float64
		min, mid, max Point
	}{
		{"right", 1, .5, Point{160, 200}, Point{280, 200}, Point{720, 200}},
		{"bottom", .5, 1, Point{240, 120}, Point{240, 260}, Point{240, 960}},
		{"corner", 1, 1, Point{160, 120}, Point{280, 260}, Point{720, 960}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, id := newCanvasNoteResizeFixture()
			e := a.editor
			e.View.Zoom = .5
			e.Selection[id] = true
			n := *e.Node(id)
			at := noteResizeFixturePoint(e, id, tc.x, tc.y)
			sendNoteResizePointer(a, ui.InputPointerDown, at)
			if a.gesture != canvasNoteResizeGesture || e.drag != nil {
				t.Fatalf("handle press started %q", a.gesture)
			}
			for _, step := range []struct {
				dx, dy core.Points
				want   Point
			}{
				{-1000, -1000, tc.min}, {-2000, -2000, tc.min},
				{20, 30, tc.mid}, {1000, 1000, tc.max}, {2000, 2000, tc.max},
			} {
				sendNoteResizePointer(a, ui.InputPointerMove, core.Point{X: at.X + step.dx, Y: at.Y + step.dy})
				if got := e.Node(id); got.NoteSize != step.want || got.Position != n.Position || e.Project.Revision != 0 || len(e.undo) != 0 {
					t.Fatalf("preview size = %v, want %v, position = %v, revision = %d", got.NoteSize, step.want, got.Position, e.Project.Revision)
				}
			}
			sendNoteResizePointer(a, ui.InputPointerUp, core.Point{X: at.X + 2000, Y: at.Y + 2000})
			if got := e.Node(id); a.gesture != "" || got.NoteSize != tc.max || len(e.undo) != 1 || e.Project.Revision != 1 {
				t.Fatalf("release: size = %v, gesture = %q, undo = %d, revision = %d", got.NoteSize, a.gesture, len(e.undo), e.Project.Revision)
			}
			e.Undo()
			if got := e.Node(id); got.NoteSize != n.NoteSize || got.Position != n.Position || got.Config.Text != n.Config.Text || got.NoteColor != n.NoteColor {
				t.Fatalf("undo did not restore note: %+v", got)
			}
			e.Redo()
			if got := e.Node(id).NoteSize; got != tc.max {
				t.Fatalf("redo size = %v, want %v", got, tc.max)
			}
		})
	}
}

func TestCanvasNoteResizePersistsOnlyOnRelease(t *testing.T) {
	a, id := newCanvasNoteResizeFixture()
	e := a.editor
	e.Node(id).NoteSize = Point{}
	e.Selection[id] = true
	s := testStore(t)
	q := testSaveQueue(t, s, e)
	q.Put(e)
	checkStored := func(want Point) {
		t.Helper()
		if err := q.Flush(); err != nil {
			t.Fatal(err)
		}
		projects, err := s.Projects()
		if err != nil || len(projects) != 1 {
			t.Fatalf("stored projects: %v, %v", projects, err)
		}
		if got := projects[0].Graph.Nodes[0].NoteSize; got != want {
			t.Fatalf("saved size = %v, want %v", got, want)
		}
	}
	at := noteResizeFixturePoint(e, id, 1, 1)
	to := core.Point{X: at.X + 55, Y: at.Y + 65}
	sendNoteResizePointer(a, ui.InputPointerDown, at)
	sendNoteResizePointer(a, ui.InputPointerUp, at)
	if len(e.undo) != 0 || e.Project.Revision != 0 {
		t.Fatal("clicking a handle created a resize operation")
	}
	sendNoteResizePointer(a, ui.InputPointerDown, at)
	sendNoteResizePointer(a, ui.InputPointerMove, to)
	want := Point{295, 265}
	if got := e.Node(id).NoteSize; got != want {
		t.Fatalf("resize did not use the legacy fallback: %v", got)
	}
	q.Put(e)
	checkStored(Point{})
	snapshot, err := snapshotSession(e)
	if err != nil || snapshot.Graph.Nodes[0].NoteSize != (Point{}) {
		t.Fatalf("session captured the transient size: %v, %v", snapshot.Graph.Nodes, err)
	}
	a.canvasInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape})
	sendNoteResizePointer(a, ui.InputPointerUp, to)
	if got := e.Node(id).NoteSize; got != (Point{}) || a.gesture != "" || !e.Selection[id] || len(e.undo) != 0 || e.Project.Revision != 0 {
		t.Fatalf("cancel: size = %v, gesture = %q, selection = %v, undo = %d", got, a.gesture, e.Selection, len(e.undo))
	}
	sendNoteResizePointer(a, ui.InputPointerDown, at)
	sendNoteResizePointer(a, ui.InputPointerMove, to)
	sendNoteResizePointer(a, ui.InputPointerUp, to)
	checkStored(want)
	e.Undo()
	checkStored(Point{})
}

func TestNSGoCanvasNoteResizeInteraction(t *testing.T) {
	a, id := newCanvasNoteResizeFixture()
	e := a.editor
	var surface *ui.Surface
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, a.view, nil)
		return surface.Node()
	}, nsgotest.Size(1000, 680), nsgotest.Environment(core.Environment{
		OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true,
	}))
	app.Advance(220 * time.Millisecond)
	send := func(kind ui.InputKind, p core.Point) {
		app.Post(func() {
			sendNoteResizePointer(a, kind, p)
			surface.Invalidate()
		})
		app.Settle()
	}
	app.PressAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
	for _, tc := range []struct {
		x, y   float64
		cursor ui.Cursor
	}{{1, .5, ui.CursorColResize}, {.5, 1, ui.CursorRowResize}, {1, 1, ui.CursorNwseResize}} {
		app.HoverAt(canvasSelector, noteResizeFixturePoint(e, id, tc.x, tc.y))
		if got := app.Find(canvasSelector).Style.Cursor; got != tc.cursor {
			t.Fatalf("cursor = %s, want %s", got.Name(), tc.cursor.Name())
		}
		app.Advance(2 * hintDelay)
		app.Find("label:" + canvasNoteResizeHint)
	}
	at := noteResizeFixturePoint(e, id, 1, .5)
	to := core.Point{X: at.X + 175, Y: at.Y + 14}
	entry := e.noteLayouts[id]
	before := entry.layout
	app.HoverAt(canvasSelector, at)
	send(ui.InputPointerDown, at)
	send(ui.InputPointerMove, to)
	if got := e.Node(id).NoteSize; got != (Point{415, 200}) || len(e.undo) != 0 || entry.layout == before || entry.layout.Height() >= before.Height() {
		t.Fatalf("resize did not rewrap before release: size = %v, history = %d, text heights = %v and %v", got, len(e.undo), before.Height(), entry.layout.Height())
	}
	if len(app.Query("label:"+canvasNoteResizeHint)) != 0 || app.Find(canvasSelector).Style.Cursor != ui.CursorColResize {
		t.Fatal("drag did not keep the resize cursor and dismiss its hint")
	}
	app.Key("escape")
	send(ui.InputPointerUp, to)
	if e.Node(id).NoteSize != (Point{240, 200}) || len(e.undo) != 0 || entry.layout.Height() != before.Height() {
		t.Fatal("Escape did not restore the original note and its wrapping")
	}
	app.Press("label:锁定画布布局")
	app.HoverAt(canvasSelector, at)
	if got := app.Find(canvasSelector).Style.Cursor; got != ui.CursorPointer {
		t.Fatalf("locked note cursor = %s, want pointer", got.Name())
	}
}

func TestNativeCanvasNoteResizeScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit pixels and pointer events")
	}
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, appearance := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, appearance)
			t.Run(name, func(t *testing.T) {
				a, id := newCanvasNoteResizeFixture()
				a.appearance = appearance
				e := a.editor
				app := desktopFixture(t, a.view, size.w, size.h, true)
				app.PressAt(canvasSelector, noteResizeFixturePoint(e, id, .5, .5))
				at := noteResizeFixturePoint(e, id, 1, .5)
				app.HoverAt(canvasSelector, at)
				app.Advance(2 * hintDelay)
				app.Find("label:" + canvasNoteResizeHint)
				app.Screenshot(name + "-handles")
				app.DragAt(canvasSelector, at, core.Point{X: 170, Y: 12})
				if got := e.Node(id).NoteSize; got != (Point{410, 200}) || len(e.undo) != 1 {
					t.Fatalf("AppKit drag: size = %v, undo = %d", got, len(e.undo))
				}
				app.HoverAt(canvasSelector, core.Point{X: 70, Y: 70})
				app.Screenshot(name + "-resized")
				app.Key("mod+z")
				if got := e.Node(id).NoteSize; got != (Point{240, 200}) {
					t.Fatalf("AppKit undo: size = %v", got)
				}
				if size.w == 1000 && appearance == "light" {
					app.DragAt(canvasSelector, noteResizeFixturePoint(e, id, .5, 1), core.Point{X: 12, Y: -95})
					if got := e.Node(id).NoteSize; got != (Point{240, 120}) {
						t.Fatalf("AppKit bottom drag: size = %v", got)
					}
					app.Key("mod+z")
					app.DragAt(canvasSelector, noteResizeFixturePoint(e, id, 1, 1), core.Point{X: 80, Y: 55})
					if got := e.Node(id).NoteSize; got != (Point{320, 255}) || len(e.undo) != 1 {
						t.Fatalf("AppKit corner drag: size = %v, undo = %d", got, len(e.undo))
					}
					app.Key("mod+z")
				}
				app.Press("label:锁定画布布局")
				if !e.Project.LayoutLocked {
					t.Fatal("AppKit did not lock the canvas")
				}
				if size.w == 1000 && appearance == "light" {
					app.HoverAt(canvasSelector, core.Point{X: 70, Y: 70})
					app.Screenshot(name + "-locked")
				}
			})
		}
	}
}
