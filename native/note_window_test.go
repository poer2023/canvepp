package main

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func attachTestNoteWindow(t *testing.T, f *canvasNoteEditFixture) *floatingNote {
	t.Helper()
	n := f.e.Project.Graph.Nodes[0]
	frame := NoteWindow{NoteID: n.NoteID, X: 124, Y: 80, Width: 240, Height: 200, Pinned: true, Open: true}
	if err := f.a.persistNoteWindow(frame); err != nil {
		t.Fatal(err)
	}
	w := f.a.newFloatingNote(f.e, n, frame)
	f.a.noteWindows.open = map[string]*floatingNote{n.ID: w}
	return w
}

func TestNoteWindowCommitsToItsOwnHistory(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "初稿")
	a, e := f.a, f.e
	w := attachTestNoteWindow(t, f)
	id := w.record.NoteID
	a.beginCanvasNote(*e.Node(id), false, nil)
	if a.notes.active != nil || !a.IsNoteWindowOpen(id) {
		t.Fatal("canvas did not reuse the floating editor")
	}
	a.createCanvas()
	other := a.editor
	a.noteSessionChanged(w.edit, "第一轮")
	a.commitNoteSession(w.edit)
	a.settleCanvasNoteCommits()
	a.noteSessionChanged(w.edit, "第二轮")
	f.wait(t, nil, func() bool { return mustNote(t, f.store, id).Body == "第一轮" })
	if len(w.history.undo) != 1 || len(e.undo) != 0 || len(other.undo) != 0 || !a.IsNoteWindowOpen(id) {
		t.Fatal("first snapshot did not stay in the floating stack")
	}
	a.commitNoteSession(w.edit)
	a.settleCanvasNoteCommits()
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	if mustNote(t, f.store, id).Body != "第二轮" || len(w.history.undo) != 2 || a.editor != other {
		t.Fatal("later input did not form its own undo step")
	}
	a.changeNoteSessionHistory(w.edit, false)
	if w.edit.input.Markdown() != "第一轮" {
		t.Fatal("window did not reload undo", w.edit.input.Markdown())
	}
	a.changeNoteSessionHistory(w.edit, true)
	if w.edit.input.Markdown() != "第二轮" {
		t.Fatal("window did not reload redo", w.edit.input.Markdown())
	}
	if err := a.saves.Flush(); err != nil || f.savedBody(t, id) != "第二轮" {
		t.Fatal("window did not save", err)
	}
}

func TestNoteWindowTracksCanvasAndOutlivesCardTrash(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "便签")
	a, e := f.a, f.e
	w := attachTestNoteWindow(t, f)
	id := w.record.NoteID
	n := e.resolvedNote(*e.Node(id))
	n.NoteColor, n.NoteSize = "mint", Point{320, 255}
	if err := e.Edit(n); err != nil {
		t.Fatal(err)
	}
	if w.color != "mint" || w.record.Width != 320 || w.record.Height != 255 {
		t.Fatal("window did not reflect color or size", w)
	}
	e.Undo()
	if w.color != "butter" || w.record.Width != 240 || w.record.Height != 200 {
		t.Fatal("undo did not restore color and size", w)
	}
	a.noteSessionChanged(w.edit, "尚未提交")
	f.wait(t, nil, func() bool { return w.edit.draft.Body == "尚未提交" })
	e.Selection[id] = true
	e.Delete()
	if !a.IsNoteWindowOpen(id) || e.resolvedNote(e.Trash[0].Node).Config.Text != "便签" {
		t.Fatal("card trash closed the window or committed its unfinished body")
	}
	if _, err := f.store.NoteDraft(id); err != nil {
		t.Fatal("card trash removed the floating draft", err)
	}
	a.afterNoteSessionCommit(w.edit, func(err error) {
		if err != nil {
			t.Error(err)
		}
	})
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	note := mustNote(t, f.store, id)
	if note.Body != "尚未提交" {
		t.Fatal("window lost its first commit after card trash", note)
	}
	if err := a.TrashGlobalNote(id, note.Revision); err != nil {
		t.Fatal(err)
	}
	if a.IsNoteWindowOpen(id) {
		t.Fatal("trashed note left a live floating editor")
	}
	if records, err := f.store.NoteWindows(); err != nil || len(records) != 1 || records[0].Open {
		t.Fatal(records, err)
	}
}

func TestNoteWindowCommitWinsBeforeOlderCanvasUndo(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	n := e.resolvedNote(e.Project.Graph.Nodes[0])
	n.Config.Text = "画布正文"
	if err := e.Edit(n); err != nil {
		t.Fatal(err)
	}
	w := attachTestNoteWindow(t, f)
	a.noteSessionChanged(w.edit, "窗内待保存")
	a.commitNoteSession(w.edit)
	a.settleCanvasNoteCommits()
	a.canvasHistory(e, false)
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	if got := mustNote(t, f.store, n.NoteID).Body; got != "窗内待保存" {
		t.Fatal("canvas undo overwrote the newer floating edit", got)
	}
	if _, err := f.store.NoteDraft(n.NoteID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("draft survived the commit", err)
	}
	a.noteSessionChanged(w.edit, "重新输入")
	a.CloseNoteWindow(n.NoteID)
	f.wait(t, nil, func() bool { return !a.IsNoteWindowOpen(n.NoteID) })
	if mustNote(t, f.store, n.NoteID).Body != "重新输入" {
		t.Fatal("window did not save its new draft on close")
	}
}

func TestNoteWindowExitWaitsAndRetries(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a := f.a
	w := attachTestNoteWindow(t, f)
	n := w.record.NoteID
	saveTestSQL(t, f.store, "CREATE TRIGGER reject_window_draft BEFORE INSERT ON note_drafts BEGIN SELECT RAISE(ABORT, 'W-1 draft blocked'); END")
	a.noteSessionChanged(w.edit, "退出前内容")
	a.lockNoteWindows(true)
	var done bool
	var saveErr error
	a.afterCanvasNoteCommits(func(err error) { done, saveErr = true, err })
	f.wait(t, nil, func() bool { return done })
	if saveErr == nil || mustNote(t, f.store, n).Body != "原稿" || !a.IsNoteWindowOpen(n) {
		t.Fatal("draft failure did not block quit", saveErr)
	}
	saveTestSQL(t, f.store, "DROP TRIGGER reject_window_draft")
	done = false
	a.afterCanvasNoteCommits(func(err error) { done, saveErr = true, err })
	f.wait(t, nil, func() bool { return done })
	if saveErr != nil || mustNote(t, f.store, n).Body != "退出前内容" || len(w.history.undo) != 1 {
		t.Fatal("retry did not commit once", saveErr)
	}
}

func TestNoteWindowFrameDebounceAndPreference(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	a, w := f.a, attachTestNoteWindow(t, f)
	saveTestSQL(t, f.store, "CREATE TABLE window_frame_writes(id INTEGER); CREATE TRIGGER count_window_frames AFTER UPDATE ON note_windows BEGIN INSERT INTO window_frame_writes VALUES(1); END")
	var initialFrame core.WindowFrame
	for i := range 100 {
		initialFrame = core.WindowFrame{X: -124.5, Y: 0, Width: 240.5 + core.Points(i), Height: 200, Move: true}
		a.noteWindowFrameChanged(w, initialFrame)
	}
	f.wait(t, nil, func() bool { return !w.frameDirty })
	var writes int
	if err := f.store.DB.QueryRow("SELECT COUNT(*) FROM window_frame_writes").Scan(&writes); err != nil || writes != 1 {
		t.Fatal("the burst of geometry changes should produce one write", writes, err)
	}
	if got := noteWindowFrame(a.noteWindows.saved[w.record.NoteID]); got != initialFrame {
		t.Fatal("frame coordinates changed after the SQLite round trip", got, initialFrame)
	}
	stale := NoteWindow{NoteID: "missing-note", Width: 240, Height: 200, Open: true}
	if err := f.store.SaveNoteWindow(stale); !errors.Is(err, errNoteMissing) {
		t.Fatal("stale window accepted", err)
	}
	if a.noteWindows.skipRestore {
		t.Fatal("restore must default to enabled")
	}
	a.setRestoreNoteWindows(false)
	restarted, err := newDesktop(f.store)
	if err != nil {
		t.Fatal(err)
	}
	restarted.restoreNoteWindows()
	if !restarted.noteWindows.skipRestore || len(restarted.noteWindows.open) != 0 {
		t.Fatal("restore preference did not persist")
	}
	if records, err := f.store.NoteWindows(); err != nil || len(records) != 1 || records[0] != w.record {
		t.Fatal("restore should clean stale records and retain the saved placement", records, err)
	}
	restarted.setRestoreNoteWindows(true)
	restarted, err = newDesktop(f.store)
	if err != nil || restarted.noteWindows.skipRestore {
		t.Fatal("restore preference could not be enabled again", err)
	}
}

func TestNoteWindowLimitDoesNotInsertNode(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "便签")
	a := f.a
	a.noteWindows.open = make(map[string]*floatingNote)
	for i := range maxNoteWindows {
		a.noteWindows.open[fmt.Sprint(i)] = &floatingNote{}
	}
	count := len(f.e.Project.Graph.Nodes)
	if id, err := a.openQuickNote(); id != "" || !errors.Is(err, errNoteWindowLimit) {
		t.Fatal("quick entry accepted a thirteenth window", id, err)
	}
	if len(f.e.Project.Graph.Nodes) != count || len(f.e.undo) != 0 {
		t.Fatal("a rejected quick entry left an extra note")
	}
}

func TestNoteWindowFailureClearsOpenState(t *testing.T) {
	for _, restored := range []bool{false, true} {
		t.Run(fmt.Sprintf("restore=%t", restored), func(t *testing.T) {
			f := newCanvasNoteEditFixture(t, "正文")
			a, n := f.a, f.e.Project.Graph.Nodes[0]
			record := NoteWindow{NoteID: n.NoteID, X: 124, Y: 80, Width: 240, Height: 200, Pinned: true}
			var wantRecords []NoteWindow
			if restored {
				wantRecords = []NoteWindow{record}
				saved := record
				saved.Open = true
				if err := a.persistNoteWindow(saved); err != nil {
					t.Fatal(err)
				}
			}
			w := a.newFloatingNote(f.e, n, record)
			w.opening, w.frameDirty = true, true
			a.noteWindows.open = map[string]*floatingNote{n.ID: w}
			if a.IsNoteWindowOpen(n.ID) {
				t.Fatal("the canvas shows a pin before the native window reports a frame")
			}
			a.saveNoteWindowFrame(w)
			a.noteWindowFailed(w, errNoteWindowOpen)
			if a.IsNoteWindowOpen(n.ID) || len(a.noteWindows.open) != 0 {
				t.Fatal("failed native creation left a floating editor")
			}
			if len(a.notices) != 1 || a.notices[0].text != errNoteWindowOpen.Error() {
				t.Fatal("native creation failure was not reported", a.notices)
			}
			records, err := f.store.NoteWindows()
			if err != nil || !slices.Equal(records, wantRecords) {
				t.Fatal("failed native creation persisted an open window or changed saved geometry", records, err)
			}
		})
	}
}

func TestNoteWindowStateWriteFailureKeepsCanvasUnpinned(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	a, n := f.a, f.e.Project.Graph.Nodes[0]
	w := a.newFloatingNote(f.e, n, NoteWindow{NoteID: n.NoteID, Pinned: true})
	w.opening = true
	a.noteWindows.open = map[string]*floatingNote{n.ID: w}
	saveTestSQL(t, f.store, "CREATE TRIGGER reject_window_open BEFORE INSERT ON note_windows BEGIN SELECT RAISE(ABORT, 'F-1 state blocked'); END")
	a.noteWindowFrameChanged(w, noteWindowFrame(NoteWindow{X: 10, Y: 20, Width: 240, Height: 200}))
	if a.IsNoteWindowOpen(n.ID) || len(a.noteWindows.open) != 0 || len(a.notices) != 1 {
		t.Fatal("state write failure left a floating editor or a missing error", a.notices)
	}
	if records, err := f.store.NoteWindows(); err != nil || len(records) != 0 {
		t.Fatal("state write failure left persisted state", records, err)
	}
}

func TestNativeNoteWindowEditingKeys(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for patched input")
	}
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	w := attachTestNoteWindow(t, f)
	id := w.record.NoteID
	app := desktopFixture(t, func(c *ui.Context) { a.noteWindowView(c, w) }, 240, 200, true)
	app.Post(a.createCanvas)
	app.Settle()
	app.Type(noteBodySelector, "修改")
	app.Key("mod+z")
	var body string
	app.Post(func() { body = w.edit.input.Markdown() })
	app.Settle()
	if body != "原稿" {
		t.Fatal("floating undo did not use the local typing history", body)
	}
	app.Key("mod+shift+z")
	app.Key("mod+enter")
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	if n := mustNote(t, f.store, id); n.Body != "原稿修改" || !app.Find(noteBodySelector).Focused || !a.IsNoteWindowOpen(id) {
		t.Fatal("the shortcut did not commit and retain typing focus", n.Body)
	}
	app.Type(noteBodySelector, "接着")
	app.Key("escape")
	app.Advance(20 * time.Millisecond)
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	if n := mustNote(t, f.store, id); n.Body != "原稿修改接着" || app.Find(noteBodySelector).Focused || !a.IsNoteWindowOpen(id) {
		t.Fatal("Escape did not commit, clear typing focus and keep the window open", n.Body)
	}
	app.Type(noteBodySelector, "失焦")
	app.Key("tab")
	if !app.Find("label:便签颜色").Focused {
		t.Fatal("the note toolbar is not keyboard reachable")
	}
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	if n := mustNote(t, f.store, id); n.Body != "原稿修改接着失焦" || len(w.history.undo) != 3 || len(e.undo) != 0 ||
		a.editor == e || len(a.editor.undo) != 0 {
		t.Fatal("leaving the editor did not commit a distinct undo step", n.Body, len(w.history.undo))
	}
}

func TestNativeNoteWindowScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for screenshots")
	}
	for _, theme := range []string{"light", "dark"} {
		for _, size := range []struct {
			mainW, mainH, noteW, noteH float32
		}{{1000, 680, 220, 160}, {1440, 900, 240, 200}} {
			t.Run(fmt.Sprintf("%s-%gx%g", theme, size.mainW, size.mainH), func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "# 周末采购\n- [ ] 茶叶\n- [x] 鲜花")
				a := f.a
				a.appearance = theme
				w := attachTestNoteWindow(t, f)
				note := desktopFixture(t, func(c *ui.Context) { a.noteWindowView(c, w) }, size.noteW, size.noteH, true)
				for _, label := range []string{"便签颜色", "取消置顶", "回到画布", "关闭便签窗口", "便签正文"} {
					note.Find("label:" + label)
				}
				note.Screenshot(fmt.Sprintf("macos-%gx%g-%s-note", size.noteW, size.noteH, theme))
				main := desktopFixture(t, a.view, size.mainW, size.mainH, true)
				main.Screenshot(fmt.Sprintf("macos-%gx%g-%s-canvas", size.mainW, size.mainH, theme))
			})
		}
	}
}
