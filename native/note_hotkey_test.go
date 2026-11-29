package main

import (
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"testing"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestQuickNoteCanvasFallback(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, current := f.a, f.e
	add := func(id, updated string) *Editor {
		e := newEditor(Project{ID: id, Name: id, UpdatedAt: updated}, nil, nil)
		a.editors[id] = e
		a.order = append(a.order, id)
		return e
	}
	fixed := add("fixed", "2026-11-29T12:00:00Z")
	saved := add("saved", "2026-11-29T12:00:00.01Z")
	newest := add("newest", "2026-11-29T12:00:00.9Z")
	_ = add("older", "2026-11-29T11:00:00Z")
	if _, err := f.store.DB.Exec("INSERT INTO native_meta VALUES('active_project',?)", saved.Project.ID); err != nil {
		t.Fatal(err)
	}
	a.noteHotkey.config.Project = fixed.Project.ID
	expect := func(want *Editor) {
		t.Helper()
		got, err := a.quickNoteCanvas()
		if got != want || err != nil {
			t.Fatalf("target = %v, err = %v, want %s", got, err, want.Project.ID)
		}
	}
	expect(fixed)
	fixed.Project.DeletedAt = timestamp()
	expect(current)
	current.Project.DeletedAt = timestamp()
	expect(saved)
	saved.Project.DeletedAt = timestamp()
	expect(newest)
	for _, e := range a.editors {
		e.Project.DeletedAt = timestamp()
	}
	got, err := a.quickNoteCanvas()
	if err != nil || got.Project.Name != "快速记录" || a.editor != current {
		t.Fatal("quick capture did not create a canvas without switching the workspace", err)
	}
	expect(got)
	projects, err := f.store.Projects()
	if err != nil || len(projects) != 2 {
		t.Fatalf("the fallback canvas was not saved: %v, %v", projects, err)
	}
}

func TestQuickNotePosition(t *testing.T) {
	center := Point{380, -120}
	origin := Point{260, -220}
	e := newEditor(Project{ID: "layout"}, nil, nil)
	check := func(want Point, pending []Rect) {
		t.Helper()
		if got := quickNotePosition(e, center, pending); got != want {
			t.Fatalf("position = %v, want %v", got, want)
		}
	}
	check(origin, nil)
	n := newNode(e.Project.ID, origin)
	n.Adobe = &adobePlacement{W: 550, H: 198}
	e.Project.Graph.Nodes = []Node{n}
	check(Point{520, 0}, nil)
	check(Point{260, 0}, []Rect{{X: 520, Y: 0, W: 240, H: 200}})
	e.Project.Graph.Nodes[0].Position.X += defaultNoteWidth
	check(origin, nil)
}

func BenchmarkQuickNotePositionDenseCanvas(b *testing.B) {
	p := makeCanvasNoteFixture(25, canvasNodeLimit, defaultNoteWidth, defaultNoteHeight)
	e := newEditor(p, nil, nil)
	center := Point{24 + 12*260 + defaultNoteWidth/2, 24 + 10*220 + defaultNoteHeight/2}
	b.ResetTimer()
	for b.Loop() {
		quickNotePosition(e, center, nil)
	}
}

func TestQuickNoteCapacity(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	full := makeCanvasNoteFixture(25, canvasNodeLimit, defaultNoteWidth, defaultNoteHeight)
	e.Project.Graph.Nodes = full.Graph.Nodes
	e.reindex()
	if _, err := a.openQuickNote(); !errors.Is(err, errNoteCanvasFull) {
		t.Fatalf("full canvas returned %v", err)
	}
	a.noteWindows.open = make(map[string]*floatingNote)
	for i := range maxNoteWindows {
		a.noteWindows.open[fmt.Sprint(i)] = &floatingNote{}
	}
	if _, err := a.openQuickNote(); !errors.Is(err, errNoteWindowLimit) {
		t.Fatalf("full window set returned %v", err)
	}
	if len(e.Project.Graph.Nodes) != canvasNodeLimit || len(e.undo) != 0 {
		t.Fatal("capacity check altered the canvas")
	}
}

func attachEmptyQuickNote(f *canvasNoteEditFixture) *floatingNote {
	n := newNoteNode(f.e.Project.ID, Point{10, 20}, "butter")
	w := f.a.newFloatingNote(f.e, n, NoteWindow{NodeID: n.ID, Width: 240, Height: 200, Open: true, Pinned: true})
	w.edit.placing, w.edit.newNote = true, true
	f.a.noteWindows.open = map[string]*floatingNote{n.ID: w}
	return w
}

func TestQuickNoteCloseBeforeInput(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	w := attachEmptyQuickNote(f)
	id := w.record.NodeID
	f.a.CloseNoteWindow(id)
	if f.a.IsNoteWindowOpen(id) || f.e.Node(id) != nil || len(f.e.undo) != 0 {
		t.Fatal("closing blank capture created canvas content")
	}
	if _, err := f.store.NoteDraft(f.e.Project.ID, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("closing blank capture left a draft: %v", err)
	}
	if records, err := f.store.NoteWindows(); err != nil || len(records) != 0 {
		t.Fatalf("closing blank capture left a window record: %v, %v", records, err)
	}
}

func TestQuickNoteKeepsInputIfCanvasFillsAfterOpening(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	w := attachEmptyQuickNote(f)
	id := w.record.NodeID
	full := makeCanvasNoteFixture(25, canvasNodeLimit, defaultNoteWidth, defaultNoteHeight)
	e.Project.Graph.Nodes = full.Graph.Nodes
	e.reindex()
	const body = "第一次输入"
	a.noteSessionChanged(w.edit, body)
	if e.Node(id) != nil || !errors.Is(w.edit.err, errNoteCanvasFull) || w.edit.body != body {
		t.Fatal("canvas capacity failed to preserve the pending note")
	}
	a.CloseNoteWindow(id)
	if !a.IsNoteWindowOpen(id) || w.closing {
		t.Fatal("close discarded the pending note")
	}
	if err := a.lockNoteWindows(true); !errors.Is(err, errNoteCanvasFull) {
		t.Fatalf("quit preparation did not report the unsaved note: %v", err)
	}
	a.lockNoteWindows(false)
	e.Project.Graph.Nodes = e.Project.Graph.Nodes[:0]
	e.reindex()
	a.retryNoteWindow(w)
	if w.edit.placing || e.Node(id) == nil || len(e.undo) != 1 || len(e.Selection) != 0 {
		t.Fatal("first successful input did not insert one note or changed selection")
	}
	a.CloseNoteWindow(id)
	f.wait(t, nil, func() bool { return !a.IsNoteWindowOpen(id) })
	if err := a.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	if e.Node(id).Config.Text != body || len(e.undo) != 2 || f.savedBody(t, id) != body {
		t.Fatal("closing did not save the preserved input as its own undo step")
	}
}

func TestQuickNoteConfig(t *testing.T) {
	s := testStore(t)
	got, err := s.loadNoteHotkey()
	if err != nil || got != defaultNoteHotkey() {
		t.Fatalf("default configuration: %+v, %v", got, err)
	}
	want := noteHotkeyConfig{Enabled: false, Key: "alt+j", Project: "fixed-canvas"}
	if err := s.saveNoteHotkey(want); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"n", "alt+", "abc+n", "alt+alt+n", "alt+meta"} {
		config := want
		config.Key = key
		if err := s.saveNoteHotkey(config); err == nil {
			t.Errorf("saved an invalid shortcut: %q", key)
		}
	}
	got, err = s.loadNoteHotkey()
	if err != nil || got != want {
		t.Fatalf("configuration did not round trip: %+v, %v", got, err)
	}
}

func TestQuickNoteConflictState(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("quick note registration targets macOS and Windows")
	}
	if nsgotest.Target() != "" {
		t.Skip("uses the headless hotkey conflict response")
	}
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	a.noteHotkey.config = defaultNoteHotkey()
	var scope *core.Scope
	app := nsgotest.Start(t, func(c *core.Scope) core.Node {
		scope = c
		a.refreshNoteHotkey(scope)
		return nil
	}, nsgotest.HotKeyTaken(a.noteHotkey.config.Key))
	app.Settle()
	if status, _ := a.noteHotkey.status(); status != "被占用" {
		t.Fatalf("status = %s", status)
	}
	app.Post(func() {
		a.noteHotkey.config.Key = "alt+j"
		a.refreshNoteHotkey(scope)
	})
	app.Settle()
	if status, _ := a.noteHotkey.status(); status != "已启用" {
		t.Fatalf("after rebinding status = %s", status)
	}
	app.Post(func() {
		a.noteHotkey.config.Enabled = false
		a.refreshNoteHotkey(scope)
	})
	app.Settle()
	if status, _ := a.noteHotkey.status(); status != "已关闭" || a.noteHotkey.owner != nil {
		t.Fatalf("disabled status = %s, owner = %v", status, a.noteHotkey.owner)
	}
}

func TestQuickNoteSettingsRecorder(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	a.noteHotkey.config = defaultNoteHotkey()
	app := desktopFixture(t, a.settingsView, 850, 704, true)
	const record = "label:修改快速记录快捷键"
	app.Press(record)
	app.Key("j")
	if !a.noteHotkey.recording || a.noteHotkey.config.Key != defaultNoteHotkey().Key {
		t.Fatal("an unmodified key changed the shortcut")
	}
	app.Key("alt+j")
	if a.noteHotkey.recording || a.noteHotkey.config.Key != "alt+j" {
		t.Fatalf("shortcut was not recorded: %+v", a.noteHotkey)
	}
	app.Press(record)
	app.Key("escape")
	if a.noteHotkey.recording || a.noteHotkey.config.Key != "alt+j" {
		t.Fatal("Esc did not cancel recording")
	}
	app.Press("label:启用快速记录快捷键")
	if a.noteHotkey.config.Enabled {
		t.Fatal("settings switch did not disable the shortcut")
	}
	app.Press("label:快速记录目标画布")
	app.Press("label:" + f.e.Project.Name)
	if a.noteHotkey.config.Project != f.e.Project.ID {
		t.Fatal("settings picker did not set the fixed canvas")
	}
}

func TestNativeQuickNoteSettingsScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for screenshots")
	}
	for _, theme := range []string{"light", "dark"} {
		for _, size := range []struct{ width, height float32 }{{1000, 680}, {1440, 900}} {
			t.Run(fmt.Sprintf("%s-%gx%g", theme, size.width, size.height), func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "")
				a := f.a
				a.appearance = theme
				a.noteHotkey.config = defaultNoteHotkey()
				a.noteHotkey.state = core.HotKeyRegistered
				app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
					return ui.NewSurface(scope, a.settingsView, nil).Node()
				}, nsgotest.Size(core.Points(size.width), core.Points(size.height)), nsgotest.Environment(core.Environment{
					OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true, Dark: theme == "dark",
				}))
				for _, label := range []string{"修改快速记录快捷键", "启用快速记录快捷键", "快速记录目标画布"} {
					app.Find("label:" + label)
				}
				app.Find("text:已启用")
				app.Screenshot(fmt.Sprintf("macos-%gx%g-%s-settings", size.width, size.height, theme))
			})
		}
	}
}
