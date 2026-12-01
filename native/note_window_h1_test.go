package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNoteAutosaveGroupsAndPublishesAcrossHosts(t *testing.T) {
	for _, host := range []string{"canvas", "library", "window"} {
		t.Run(host, func(t *testing.T) {
			f := newCanvasNoteEditFixture(t, "原稿")
			a, e := f.a, f.e
			card := e.Project.Graph.Nodes[0]
			ref, err := e.PlaceNote(card.NoteID, Point{420, 90})
			if err != nil {
				t.Fatal(err)
			}
			w := attachTestNoteWindow(t, f)
			var edit *noteEditSession
			switch host {
			case "canvas":
				a.beginCanvasNote(card, false, nil)
				edit = a.notes.active
			case "library":
				var claimErr error
				a.claimNoteEdit(card.NoteID, nil, func(err error) { claimErr = err })
				if claimErr != nil {
					t.Fatal(claimErr)
				}
				edit, err = a.BeginGlobalNoteEdit(card.NoteID, noteview.EditorOptions{})
				if err != nil {
					t.Fatal(err)
				}
				a.notesLibrary.titleID = card.NoteID
				a.notesLibrary.title = "自动保存的标题"
			case "window":
				edit = w.edit
				title := "自动保存的标题"
				edit.tools.title = &title
			}
			historySize := len(e.undo)
			for _, body := range []string{"第一段", "第二段"} {
				a.noteSessionChanged(edit, body)
				if !edit.saving() || f.savedBody(t, card.NoteID) == body || a.canvasNoteForPaint(e, ref).Config.Text != body {
					t.Fatal("expected a live preview and a pending autosave")
				}
				if w.edit.passive {
					a.syncPassiveNote(w.edit, w.edit.note)
					if w.edit.input.Markdown() != body {
						t.Fatal("the passive desktop editor did not follow the current owner")
					}
				}
				f.wait(t, nil, func() bool { return f.savedBody(t, card.NoteID) == body })
				if edit.saving() || edit.err != nil {
					t.Fatal("the save status did not settle", edit.err)
				}
				if _, err := f.store.NoteDraft(card.NoteID); err == nil {
					t.Fatal("successful autosave left a recovery draft")
				}
			}
			if host == "canvas" {
				if len(e.undo) != historySize+1 {
					t.Fatal("autosaves split the canvas undo history", len(e.undo))
				}
				a.canvasHistory(e, false)
			} else {
				if mustNote(t, f.store, card.NoteID).Title != "自动保存的标题" || len(edit.committed.undo) != 1 {
					t.Fatal("autosave lost the title or split the undo history", edit.committed.undo)
				}
				a.changeNoteSessionHistory(edit, false)
			}
			if saved := mustNote(t, f.store, card.NoteID); saved.Body != "原稿" || saved.Title != "" {
				t.Fatal("one undo did not restore the pre-autosave values", saved)
			}
		})
	}
}

func TestNoteEditorHandoffWaitsForSaveAndRetries(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	card := e.Project.Graph.Nodes[0]
	w := attachTestNoteWindow(t, f)
	a.notesLibrary.selected = card.NoteID
	library := a.startLibraryNote(NoteListEntry{Note: w.edit.note, Pinned: true})
	if library == nil || !library.passive {
		t.Fatal("the library did not mount a passive toolbar beside a pinned note")
	}
	a.noteSessionChanged(w.edit, "窗口尚未保存")
	saveTestSQL(t, f.store, "CREATE TRIGGER h1_block BEFORE UPDATE ON notes BEGIN SELECT raise(FAIL,'H-1 blocked'); END")
	a.useNoteEditor(library, func() { t.Error("the library took ownership after a failed save") })
	f.wait(t, nil, func() bool { return a.notesLibrary.editorErr != nil })
	if a.noteEditOwner(card.NoteID) != w.edit || w.edit.body != "窗口尚未保存" || w.edit.ending {
		t.Fatal("save failure released the source editor")
	}
	saveTestSQL(t, f.store, "DROP TRIGGER h1_block")
	acquired := false
	a.useNoteEditor(library, func() { acquired = true })
	f.wait(t, nil, func() bool { return acquired })
	if a.notes.library != library || !w.edit.passive || f.savedBody(t, card.NoteID) != "窗口尚未保存" {
		t.Fatal("retry failed to save and release the desktop editor")
	}
	a.noteSessionChanged(library, "库中实时内容")
	a.syncPassiveNote(w.edit, w.edit.note)
	if w.edit.input.Markdown() != "库中实时内容" || f.savedBody(t, card.NoteID) != "窗口尚未保存" {
		t.Fatal("passive window must follow uncommitted library changes")
	}
	a.beginCanvasNote(card, false, nil)
	f.wait(t, nil, func() bool { return a.notes.active != nil })
	if a.notes.library != nil || !library.passive || a.notes.active.body != "库中实时内容" {
		t.Fatal("canvas did not take over from the library")
	}
	a.noteSessionChanged(a.notes.active, "画布实时内容")
	a.useNoteEditor(w.edit, func() { acquired = true })
	f.wait(t, nil, func() bool { return !w.edit.passive })
	if a.notes.active != nil || w.edit.input.Markdown() != "画布实时内容" {
		t.Fatal("floating editor did not take over from the canvas")
	}
}

func TestNativeNoteH1TitleAndToolbarTakeover(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for patched input")
	}
	f := newCanvasNoteEditFixture(t, "原稿")
	a := f.a
	w := attachTestNoteWindow(t, f)
	var showingLibrary bool
	var noteScope *core.Scope
	window := desktopFixture(t, func(c *ui.Context) {
		if showingLibrary {
			a.view(c)
		} else {
			noteScope = c.DesktopScope()
			a.noteWindowView(c, w)
		}
	}, 1440, 900, true)
	var before, after core.WindowFrame
	window.Post(func() { before = noteScope.Env().WindowFrame() })
	window.Settle()
	window.DragAt("label:便签标题", core.Point{X: 70, Y: 16}, core.Point{X: 95, Y: 23}, core.Point{X: 120, Y: 30})
	window.Post(func() { after = noteScope.Env().WindowFrame() })
	window.Settle()
	if after.X == before.X && after.Y == before.Y {
		t.Fatal("dragging the title did not move the AppKit window", before, after)
	}
	window.DoublePress("label:便签标题")
	window.Type("label:编辑便签标题", "桌面测试标题")
	window.Find("label:保存中")
	f.wait(t, window, func() bool { return mustNote(t, f.store, w.record.NoteID).Title == "桌面测试标题" })
	window.Find("label:已保存")
	window.Key("escape")

	window.Post(func() {
		showingLibrary = true
		a.openWorkspace(allNotes)
		a.refreshNotePreview(w.edit)
	})
	window.Settle()
	page := window
	page.Find("label:编辑便签正文")
	page.Press("label:任务列表")
	page.Find(noteBodySelector)
	if a.notes.library == nil || !w.edit.passive || !strings.HasPrefix(a.notes.library.body, "- [ ] ") {
		t.Fatal("library toolbar gesture did not transfer ownership and apply the requested format")
	}
	page.Find("label:保存中")
	f.wait(t, page, func() bool { return strings.HasPrefix(f.savedBody(t, w.record.NoteID), "- [ ] ") })
	page.Find("label:已保存")
	page.Post(func() {
		showingLibrary = false
		a.refreshNotePreview(a.notes.library)
	})
	page.Settle()
	page.Focus(noteBodySelector)
	page.Settle()
	if w.edit.passive || a.notes.library != nil {
		t.Fatal("focusing the desktop body did not take ownership back from the library")
	}
}

func TestNativeNoteH1Screenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for screenshots")
	}
	for _, theme := range []string{"light", "dark"} {
		for _, size := range []struct{ w, h, noteW, noteH float32 }{{1000, 680, 240, 200}, {1440, 900, 475, 300}} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "2026-08-31\n- [ ] 核对便签")
				a := f.a
				a.appearance = theme
				w := attachTestNoteWindow(t, f)
				window := desktopFixture(t, func(c *ui.Context) { a.noteWindowView(c, w) }, size.noteW, size.noteH, true)
				window.Find("label:取消置顶")
				window.Find("label:便签编辑工具栏")
				window.Screenshot(name + "-desktop")

				a.openWorkspace(allNotes)
				a.notesLibrary.selected = w.record.NoteID
				a.notesLibrary.modeLoaded, a.notesLibrary.mode = true, noteLibraryCalendar
				a.notesLibrary.calendar.goTo(time.Date(2026, 8, 31, 0, 0, 0, 0, time.Local))
				page := desktopFixture(t, a.view, size.w, size.h, true)
				page.Find("label:取消钉到桌面")
				cell := page.Find("label:2026 年 8 月 31 日，1 条便签").WindowFrame()
				scroll := page.Find("label:便签日历日期").WindowFrame()
				if cell.Origin.Y+cell.Size.Height > scroll.Origin.Y+scroll.Size.Height || cell.Size.Height < 72 {
					t.Fatalf("the sixth row was clipped: cell %v, viewport %v", cell, scroll)
				}
				page.Press("label:2026 年 8 月 31 日，1 条便签")
				page.Screenshot(name + "-calendar")
			})
		}
	}
}

func TestNoteTitleDragKeepsDoubleClickForRename(t *testing.T) {
	var drag noteTitleDrag
	renames := 0
	var offset ui.Point
	move := func(dx, dy float32) { offset = ui.Point{X: dx, Y: dy} }
	rename := func() { renames++ }
	drag.handle(ui.InputEvent{Kind: ui.InputPointerDown, Clicks: 1, PageX: 90, PageY: 10}, rename, move)
	drag.handle(ui.InputEvent{Kind: ui.InputPointerMove, PageX: 91, PageY: 10}, rename, move)
	if drag.active || offset != (ui.Point{}) {
		t.Fatal("a click below the drag threshold moved the window", offset)
	}
	drag.handle(ui.InputEvent{Kind: ui.InputPointerMove, PageX: 108, PageY: 14}, rename, move)
	if !drag.active || offset != (ui.Point{X: 18, Y: 4}) || renames != 0 {
		t.Fatal("dragging the title did not move the window by the pointer delta", offset)
	}
	drag.handle(ui.InputEvent{Kind: ui.InputPointerUp}, rename, move)
	drag.handle(ui.InputEvent{Kind: ui.InputPointerDown, Clicks: 2, PageX: 90}, rename, move)
	if drag.pressed || renames != 1 {
		t.Fatal("double click did not enter the rename field")
	}
}

func TestNoteDesktopAndWindowPinUseDistinctIcons(t *testing.T) {
	if icons["note-pin"] != noteDesktopGlyph || icons["note-unpin"] != noteDesktopActiveGlyph {
		t.Fatal("desktop actions do not use the matching picture-in-picture icons")
	}
	glyphs := map[*ui.SVG]bool{noteDesktopGlyph: true, noteDesktopActiveGlyph: true, noteWindowPinGlyph: true, noteWindowPinnedGlyph: true}
	if len(glyphs) != 4 {
		t.Fatal("desktop and window pin states must each have a distinct icon")
	}
	for _, tc := range []struct {
		pinned bool
		label  string
		icon   *ui.SVG
	}{
		{true, "取消置顶", noteWindowPinnedGlyph},
		{false, "置顶", noteWindowPinGlyph},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f := newCanvasNoteEditFixture(t, "正文")
			w := attachTestNoteWindow(t, f)
			w.record.Pinned = tc.pinned
			app := desktopFixture(t, func(c *ui.Context) {
				f.a.noteWindowView(c, w)
				_, ink := notePalette(w.color, c.Theme().Dark)
				ui.Icon(c, tc.icon).Absolute().Left(0).Bottom(0).Size(16, 16).TextColor(ui.Hex(ink)).Label("expected pin")
			}, 475, 300, true)
			btn := app.Find("label:" + tc.label)
			want := app.Find("label:expected pin").Ops
			if len(want) == 0 || len(btn.Children) != 1 || !reflect.DeepEqual(btn.Children[0].Ops, want) || btn.Props.Selected != tc.pinned {
				t.Fatalf("window pin rendering mismatch: expected %d draw ops, button has %d children, selected %t", len(want), len(btn.Children), btn.Props.Selected)
			}
			if got := len(app.Query("label:便签颜色")); got != 1 {
				t.Fatalf("desktop window has %d appearance buttons, want 1", got)
			}
		})
	}
}

func TestNoteLibraryAppearanceTakesOverPinnedEditor(t *testing.T) {
	for _, tc := range []struct {
		option, color, skin string
	}{
		{"天空蓝", "sky", ""},
		{"焦散", "butter", "caustics"},
	} {
		t.Run(tc.option, func(t *testing.T) {
			f := newCanvasNoteEditFixture(t, "正文")
			a := f.a
			w := attachTestNoteWindow(t, f)
			a.openWorkspace(allNotes)
			app := desktopFixture(t, a.view, 1000, 680, true)
			app.Find("label:编辑便签正文")
			if l := a.notesLibrary.preview; l == nil || !l.passive || a.notes.library != nil {
				t.Fatal("test requires a passive library editor and an open desktop editor")
			}
			app.Press("label:便签颜色")
			app.Press("label:" + tc.option)
			note := mustNote(t, f.store, w.record.NoteID)
			if note.Color != tc.color || note.SkinOverride != tc.skin ||
				w.color != tc.color || w.edit.note != note || !w.edit.passive ||
				a.notes.library == nil || a.notes.library.note != note || len(a.notes.libraryHistory.undo) != 1 {
				t.Fatalf("library appearance did not sync to the pinned editor: note %+v, window note %+v", note, w.edit.note)
			}
		})
	}
}

func TestNoteCanvasEditColorSyncsPinnedEditor(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	w := attachTestNoteWindow(t, f)
	card := f.e.Project.Graph.Nodes[0]
	app := desktopFixture(t, f.a.view, 1000, 680, true)
	app.HoverAt(canvasSelector, noteResizeFixturePoint(f.e, card.ID, .5, .5))
	app.Press("label:编辑便签")
	app.Press("label:便签颜色")
	app.Press("label:天空蓝")
	note := mustNote(t, f.store, card.NoteID)
	if note.Color != "sky" || w.color != "sky" || w.edit.note != note || !w.edit.passive {
		t.Fatal("canvas color did not immediately update the pinned note", note.Color, w.color)
	}
}

func TestNotesLibraryHeaderMovesNoteToTrashWithUndo(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	id := f.e.Project.Graph.Nodes[0].NoteID
	f.a.openWorkspace(allNotes)
	app := desktopFixture(t, f.a.view, 1000, 680, true)
	app.Press("label:移入回收站")
	if mustNote(t, f.store, id).DeletedAt == "" {
		t.Fatal("the detail action did not move the note to the trash")
	}
	app.Press("label:撤销移入回收站")
	if mustNote(t, f.store, id).DeletedAt != "" {
		t.Fatal("the undo action did not restore the note")
	}
}

func TestNoteWindowColorCommitsPendingBodyFirst(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	w := attachTestNoteWindow(t, f)
	f.a.noteSessionChanged(w.edit, "待保存正文")
	f.a.setFloatingNoteColor(w, "sky")
	f.wait(t, nil, func() bool { return w.color == "sky" })
	note := mustNote(t, f.store, w.record.NoteID)
	if note.Body != "待保存正文" || note.Color != "sky" || len(w.history.undo) != 2 {
		t.Fatalf("body and color did not save in distinct history entries: %+v (%d entries)", note, len(w.history.undo))
	}
}

func TestNoteTitleAutosaveFailurePreservesDraftForRetry(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	a := f.a
	w := attachTestNoteWindow(t, f)
	value := "待保存标题"
	w.edit.tools.title = &value
	saveTestSQL(t, f.store, "CREATE TRIGGER h1_title_block BEFORE UPDATE ON notes BEGIN SELECT raise(FAIL,'H-1 title blocked'); END")
	a.scheduleNoteAutosave(w.edit)
	f.wait(t, nil, func() bool { return w.edit.err != nil })
	if w.edit.saving() || mustNote(t, f.store, w.record.NoteID).Title != "" || *w.edit.tools.title != value {
		t.Fatal("title autosave failure did not preserve the pending edit")
	}
	if _, err := f.store.NoteDraft(w.record.NoteID); err != nil {
		t.Fatal("failed autosave lost the recovery row", err)
	}
	saveTestSQL(t, f.store, "DROP TRIGGER h1_title_block")
	a.retryNoteWindow(w)
	f.wait(t, nil, func() bool { return mustNote(t, f.store, w.record.NoteID).Title == value })
	if w.edit.err != nil || w.edit.saving() {
		t.Fatal("the retry did not settle the title status", w.edit.err)
	}
}

func BenchmarkNoteAutosaveCommit(b *testing.B) {
	store, err := openStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	a, err := newDesktop(store)
	if err != nil {
		b.Fatal(err)
	}
	note, err := store.CreateNote(NoteContent{Body: "原稿"})
	if err != nil {
		b.Fatal(err)
	}
	edit, err := a.BeginGlobalNoteEdit(note.ID, noteview.EditorOptions{})
	if err != nil {
		b.Fatal(err)
	}
	callbacks := make(chan func(), 1)
	a.notes.post = func(fn func()) { callbacks <- fn }
	long := strings.Repeat("便签正文\n\n", 1000)
	short := long + "一处改动"
	b.ReportAllocs()
	for b.Loop() {
		if edit.body == long {
			edit.body = short
		} else {
			edit.body = long
		}
		a.queueNoteSessionCommit(edit, false)
		a.settleCanvasNoteCommits()
		(<-callbacks)()
		if edit.err != nil {
			b.Fatal(edit.err)
		}
	}
}
