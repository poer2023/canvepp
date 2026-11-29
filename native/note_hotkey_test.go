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

func TestQuickNoteCapacity(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	full := makeCanvasNoteFixture(25, canvasNodeLimit, defaultNoteWidth, defaultNoteHeight)
	e.Project.Graph.Nodes = full.Graph.Nodes
	e.reindex()
	if _, err := a.openQuickNote(); !errors.Is(err, errNoteWindowOpen) {
		t.Fatalf("the full canvas should not block window creation, got %v", err)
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
	n := newNoteNode("", Point{}, "butter")
	w := f.a.newFloatingNote(nil, n, NoteWindow{NoteID: n.ID, Width: 240, Height: 200, Open: true, Pinned: true})
	w.edit.placing, w.edit.newNote = true, true
	f.a.noteWindows.open = map[string]*floatingNote{n.ID: w}
	return w
}

func TestQuickNoteCloseBeforeInput(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	w := attachEmptyQuickNote(f)
	id := w.record.NoteID
	f.a.CloseNoteWindow(id)
	if _, err := f.store.Note(id); !errors.Is(err, errNoteMissing) || f.a.IsNoteWindowOpen(id) || f.e.Node(id) != nil || len(f.e.undo) != 0 {
		t.Fatal("closing blank capture created canvas content")
	}
	if _, err := f.store.NoteDraft(id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("closing blank capture left a draft: %v", err)
	}
	if records, err := f.store.NoteWindows(); err != nil || len(records) != 0 {
		t.Fatalf("closing blank capture left a window record: %v, %v", records, err)
	}
}

func TestQuickNoteKeepsInputIfStoreRejectsCreation(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	w := attachEmptyQuickNote(f)
	id := w.record.NoteID
	full := makeCanvasNoteFixture(25, canvasNodeLimit, defaultNoteWidth, defaultNoteHeight)
	e.Project.Graph.Nodes = full.Graph.Nodes
	e.reindex()
	saveTestSQL(t, f.store, `CREATE TRIGGER reject_quick_note BEFORE INSERT ON notes
		BEGIN SELECT RAISE(ABORT, 'notes unavailable'); END`)
	const body = "第一次输入"
	a.noteSessionChanged(w.edit, body)
	if w.edit.err == nil || w.edit.body != body {
		t.Fatal("creation failure did not preserve pending input", w.edit.err)
	}
	a.CloseNoteWindow(id)
	if !a.IsNoteWindowOpen(id) || w.closing {
		t.Fatal("close discarded pending capture")
	}
	if err := a.lockNoteWindows(true); err == nil {
		t.Fatal("quit did not report the unsaved note")
	}
	a.lockNoteWindows(false)
	saveTestSQL(t, f.store, "DROP TRIGGER reject_quick_note")
	a.retryNoteWindow(w)
	if w.edit.placing || e.Node(id) != nil || len(e.undo) != 0 || len(e.Selection) != 0 {
		t.Fatal("successful capture modified the active canvas")
	}
	a.CloseNoteWindow(id)
	f.wait(t, nil, func() bool { return !a.IsNoteWindowOpen(id) })
	if f.savedBody(t, id) != body || len(w.history.undo) != 1 || len(e.Project.Graph.Nodes) != canvasNodeLimit {
		t.Fatal("standalone input did not commit once or altered the full canvas")
	}
}

func TestQuickNoteConfig(t *testing.T) {
	s := testStore(t)
	got, err := s.loadNoteHotkey()
	if err != nil || got != defaultNoteHotkey() {
		t.Fatalf("default configuration: %+v, %v", got, err)
	}
	want := noteHotkeyConfig{Enabled: false, Key: "alt+j"}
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
	if len(app.Query("label:快速记录目标画布")) != 0 {
		t.Fatal("settings exposed a canvas destination for global capture")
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
				for _, label := range []string{"修改快速记录快捷键", "启用快速记录快捷键"} {
					app.Find("label:" + label)
				}
				app.Find("text:已启用")
				app.Screenshot(fmt.Sprintf("macos-%gx%g-%s-settings", size.width, size.height, theme))
			})
		}
	}
}
