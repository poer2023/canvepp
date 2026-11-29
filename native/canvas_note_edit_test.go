package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const noteBodySelector = "label:便签正文"

type canvasNoteEditFixture struct {
	a         *desktop
	e         *Editor
	store     *Store
	callbacks chan func()
}

func newCanvasNoteEditFixture(t *testing.T, body string) *canvasNoteEditFixture {
	t.Helper()
	s := testStore(t)
	p := makeCanvasNoteFixture(1, 1, 240, 200)
	if body == "" {
		p.Graph.Nodes = nil
	} else {
		p.Graph.Nodes[0].Position = Point{96, 90}
		if err := p.Graph.Nodes[0].setNoteBody(body); err != nil {
			t.Fatal(err)
		}
	}
	p.Graph.View = Viewport{Zoom: 1}
	if err := s.Save(p, nil); err != nil {
		t.Fatal(err)
	}
	return attachCanvasNoteEditFixture(t, s)
}

func attachCanvasNoteEditFixture(t *testing.T, s *Store) *canvasNoteEditFixture {
	t.Helper()
	a, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	a.fitNext = false
	f := &canvasNoteEditFixture{a: a, e: a.editor, store: s, callbacks: make(chan func(), 32)}
	a.notes.post = func(fn func()) { f.callbacks <- fn }
	a.saves = newSaveQueue(s, func(id string, rev int, err error) {
		a.postNoteDraft(func() { a.onCanvasSaved(id, rev, err) })
	})
	t.Cleanup(func() {
		if err := a.saves.Flush(); err != nil {
			t.Error(err)
		}
	})
	return f
}

func (f *canvasNoteEditFixture) wait(t *testing.T, app *nsgotest.App, done func() bool) {
	t.Helper()
	timeout := time.NewTimer(4 * time.Second)
	defer timeout.Stop()
	for !done() {
		select {
		case fn := <-f.callbacks:
			if app == nil {
				fn()
			} else {
				app.Post(fn)
				app.Settle()
			}
		case <-timeout.C:
			t.Fatal("timed out waiting for canvas note write")
		}
	}
}

func (f *canvasNoteEditFixture) draft(t *testing.T, id string) string {
	t.Helper()
	draft, err := f.store.NoteDraft(f.e.Project.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	return draft.Body
}

func (f *canvasNoteEditFixture) savedBody(t *testing.T, id string) string {
	t.Helper()
	var body string
	if err := f.store.DB.QueryRow(`
		SELECT coalesce(json_extract(value, '$.config.text'), '')
		FROM projects, json_each(projects.body, '$.graph.nodes')
		WHERE projects.id=? AND json_extract(value, '$.id')=?`, f.e.Project.ID, id).Scan(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestCanvasNoteDebouncesThousandChangesAndRecovers(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	_, err := f.store.DB.Exec(`
		CREATE TABLE note_test_writes (kind TEXT);
		CREATE TRIGGER note_test_project AFTER UPDATE ON projects BEGIN INSERT INTO note_test_writes VALUES('project'); END;
		CREATE TRIGGER note_test_insert AFTER INSERT ON note_drafts BEGIN INSERT INTO note_test_writes VALUES('draft'); END;
		CREATE TRIGGER note_test_update AFTER UPDATE ON note_drafts BEGIN INSERT INTO note_test_writes VALUES('draft'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	n := e.Project.Graph.Nodes[0]
	revision := e.Project.Revision
	a.beginCanvasNote(n, false, nil)
	app := desktopFixture(t, a.view, 1000, 680, true)
	start := time.Now()
	for i := 1; i <= 2; i++ {
		app.Type(noteBodySelector, strings.Repeat("x", 500))
		want := strings.Repeat("x", i*500) + "原稿"
		f.wait(t, app, func() bool { return a.notes.active.draft.Body == want })
	}
	var drafts, projects int
	if err = f.store.DB.QueryRow(`SELECT sum(kind='draft'), sum(kind='project') FROM note_test_writes`).
		Scan(&drafts, &projects); err != nil {
		t.Fatal(err)
	}
	if drafts != 2 || drafts > int(time.Since(start)/canvasNoteDraftDelay)+1 || projects != 0 ||
		len(e.undo) != 0 || e.Project.Revision != revision || f.savedBody(t, n.ID) != "原稿" {
		t.Fatalf("typing changed history or exceeded the write budget: drafts=%d, projects=%d, undo=%d, revision=%d",
			drafts, projects, len(e.undo), e.Project.Revision)
	}
	// Reopening without a host commit exercises startup recovery of the
	// last debounced write, as when the application process stops mid-edit.
	if err = f.store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStore(f.store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	saved, err := reopened.Projects()
	if err != nil || len(saved) != 1 || saved[0].Graph.Nodes[0].Config.Text != strings.Repeat("x", 1000)+"原稿" {
		t.Fatal("debounced draft was not recovered", err)
	}
}

func TestCanvasNoteRecoversAfterProcessKill(t *testing.T) {
	const crashDir = "CANVEPP_TEST_NOTE_CRASH_DIR"
	if dir := os.Getenv(crashDir); dir != "" {
		s, err := openStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		f := attachCanvasNoteEditFixture(t, s)
		app := desktopFixture(t, f.a.view, 1000, 680, true)
		app.Press("label:新建便签")
		app.Advance(20 * time.Millisecond)
		app.Type(noteBodySelector, "未提交的正文")
		f.wait(t, app, func() bool {
			return f.a.notes.active.draft.Body == "未提交的正文"
		})
		fmt.Println("draft-ready")
		// The parent kills this process with the editor still mounted.
		_, _ = os.Stdin.Read(make([]byte, 1))
		t.Fatal("child was not killed")
	}

	f := newCanvasNoteEditFixture(t, "")
	dir := f.store.Dir
	if err := f.store.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCanvasNoteRecoversAfterProcessKill$")
	cmd.Env = append(os.Environ(), crashDir+"="+dir)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	out := bufio.NewScanner(stdout)
	if !out.Scan() || out.Text() != "draft-ready" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("editing process didn't persist the draft", out.Text(), out.Err())
	}
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err == nil {
		t.Fatal("editing process exited normally")
	}
	reopened, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	p, err := reopened.Projects()
	if err != nil || len(p) != 1 || len(p[0].Graph.Nodes) != 1 || p[0].Graph.Nodes[0].Config.Text != "未提交的正文" {
		t.Fatal("new note was not recovered after the kill", p, err)
	}
}

func TestCanvasNoteCommitsBeforeCloseAndDiscardsAfterRemoval(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	n := e.Project.Graph.Nodes[0]
	a.beginCanvasNote(n, false, nil)
	a.noteSessionChanged(a.notes.active, "正文")
	var closed bool
	var closeErr error
	a.afterCanvasNoteCommits(func(err error) { closed, closeErr = true, err })
	if closed {
		t.Fatal("close proceeded before the final draft")
	}
	f.wait(t, nil, func() bool { return closed })
	if closeErr != nil || e.Node(n.ID).Config.Text != "正文" || len(e.undo) != 1 {
		t.Fatal("close did not receive the canvas command", closeErr, e.Node(n.ID))
	}
	if err := a.saves.Flush(); err != nil || f.savedBody(t, n.ID) != "正文" {
		t.Fatal("close flush did not persist the canvas command", err)
	}
	if _, err := f.store.NoteDraft(e.Project.ID, n.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("committed draft survived the canvas transaction", err)
	}
	a.beginCanvasNote(*e.Node(n.ID), false, nil)
	a.noteSessionChanged(a.notes.active, "应丢弃")
	f.wait(t, nil, func() bool { return a.notes.active.draft.Body == "应丢弃" })
	a.moveSelectionToTrash()
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	if a.notes.active != nil || e.Node(n.ID) != nil || e.Trash[0].Node.Config.Text != "正文" {
		t.Fatal("removing the node committed unfinished text or left an editor attached")
	}
	if _, err := f.store.NoteDraft(e.Project.ID, n.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("draft survived removal", err)
	}
}

func TestCanvasNoteCommitsOnWorkspaceNavigation(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	n := e.Project.Graph.Nodes[0]
	a.beginCanvasNote(n, false, nil)
	a.noteSessionChanged(a.notes.active, "创建画布前")
	a.createCanvas()
	if a.editor == e || a.notes.active != nil {
		t.Fatal("the old editor survived creation of another canvas")
	}
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	a.chooseSession(e)
	if got := e.Node(n.ID).Config.Text; got != "创建画布前" {
		t.Fatal("saving changed the wrong canvas", got)
	}

	a.beginCanvasNote(*e.Node(n.ID), false, nil)
	a.noteSessionChanged(a.notes.active, "打开页面前")
	a.openWorkspace(allPictures)
	if a.notes.active != nil {
		t.Fatal("the editor survived leaving the canvas")
	}
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	if err := a.saves.Flush(); err != nil || f.savedBody(t, n.ID) != "打开页面前" {
		t.Fatal("opening a different page lost the final draft", err)
	}
}

func TestCanvasNoteWaitsForNewNodeAndRetriesDraft(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	if _, err := f.store.DB.Exec(`CREATE TRIGGER note_test_fail BEFORE INSERT ON note_drafts BEGIN SELECT raise(FAIL,'draft unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	a.insertCanvasNote(Point{80, 90})
	edit := a.notes.active
	a.noteSessionChanged(edit, "新便签")
	a.commitCanvasNote()
	if edit.newRevision == 0 || edit.writing || len(e.undo) != 1 || e.undo[0].Label != "新建" {
		t.Fatal("draft bypassed the first canvas save")
	}
	f.wait(t, nil, func() bool { return edit.err != nil })
	if f.savedBody(t, edit.node.ID) != "" || edit.newRevision != 0 || e.Node(edit.node.ID).Config.Text != "" {
		t.Fatal("failed draft lost its saved node or changed its committed content")
	}
	if _, err := f.store.DB.Exec("DROP TRIGGER note_test_fail"); err != nil {
		t.Fatal(err)
	}
	a.retryCanvasNoteCommit(edit)
	f.wait(t, nil, func() bool { return len(a.notes.pending) == 0 })
	if err := a.saves.Flush(); err != nil || f.savedBody(t, edit.node.ID) != "新便签" || len(e.undo) != 2 {
		t.Fatal("retry did not commit the latest content", err)
	}
	var color string
	if err := f.store.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", canvasNoteColorKey).Scan(&color); err != nil || color != "butter" {
		t.Fatal("default color was not saved", color, err)
	}
}

func TestCanvasNoteReopeningRetriesFailedNewNodeSave(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	if _, err := f.store.DB.Exec(`CREATE TRIGGER note_test_fail BEFORE UPDATE ON projects BEGIN SELECT raise(FAIL,'canvas unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	a.insertCanvasNote(Point{80, 90})
	edit := a.notes.active
	a.noteSessionChanged(edit, "等候保存")
	a.commitCanvasNote()
	f.wait(t, nil, func() bool { return edit.err != nil })
	if edit.newRevision == 0 || edit.writing {
		t.Fatal("draft did not wait for the failed canvas save")
	}
	if _, err := f.store.DB.Exec("DROP TRIGGER note_test_fail"); err != nil {
		t.Fatal(err)
	}
	a.beginCanvasNote(*e.Node(edit.node.ID), false, nil)
	closed := false
	var closeErr error
	a.afterCanvasNoteCommits(func(err error) { closed, closeErr = true, err })
	f.wait(t, nil, func() bool { return closed })
	if closeErr != nil || e.Node(edit.node.ID).Config.Text != "等候保存" {
		t.Fatal("reopening did not retry and commit the waiting draft", closeErr)
	}
}

func TestCanvasNoteEntryPointsAndDeferredUndo(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a, e := f.a, f.e
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:新建便签")
	app.Advance(20 * time.Millisecond)
	if a.notes.active == nil || !app.Find(noteBodySelector).Focused || len(e.Project.Graph.Nodes) != 0 {
		t.Fatal("toolbar did not focus an uninserted note")
	}
	app.PressAt(canvasSelector, core.Point{X: 55, Y: 56})
	if a.notes.active != nil || len(e.Project.Graph.Nodes) != 0 || len(e.undo) != 0 {
		t.Fatal("leaving an untouched note changed the canvas")
	}
	a.notes.color = "mint"
	app.HoverAt(canvasSelector, core.Point{X: 115, Y: 135})
	app.Key("n")
	app.Advance(20 * time.Millisecond)
	if a.notes.active == nil || a.notes.active.node.Position != (Point{115, 135}) || a.notes.active.node.NoteColor != "mint" {
		t.Fatalf("N did not start a note at the canvas pointer: %+v", a.notes.active)
	}
	app.Type(noteBodySelector, "第一段")
	if len(e.undo) != 1 || len(e.Project.Graph.Nodes) != 1 {
		t.Fatal("first text did not create one node and one command")
	}
	id := e.Project.Graph.Nodes[0].ID
	// Test the same host callback with the cached SDK. The patched NSGo
	// target below exercises the actual Esc and Command/Control keys.
	a.commitCanvasNote()
	app.Post(func() { a.canvasHistory(e, false) })
	app.Settle()
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	if e.Node(id).Config.Text != "" || len(e.redo) != 1 {
		t.Fatal("undo issued during save did not undo the note body")
	}
	app.Post(func() { a.canvasHistory(e, true) })
	app.Settle()
	if e.Node(id).Config.Text != "第一段" {
		t.Fatal("redo did not restore the note body")
	}
	app.RightClick(canvasSelector)
	app.ChoosePopup("插入便签")
	if a.notes.active == nil || !a.notes.active.placing {
		t.Fatal("context menu did not start a provisional note")
	}
	a.commitCanvasNote()
}

func TestCanvasNoteCheckboxAndSmallZoom(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "- [ ] 取景\n后续")
	a, e := f.a, f.e
	n := e.Project.Graph.Nodes[0]
	app := desktopFixture(t, a.view, 1440, 900, true)
	app.PressAt(canvasSelector, core.Point{X: 113, Y: 108})
	if got := e.Node(n.ID).Config.Text; got != "- [x] 取景\n后续" || len(e.undo) != 1 || a.notes.active != nil {
		t.Fatal("checkbox did not directly toggle one task", got)
	}
	app.Key("mod+z")
	if e.Node(n.ID).Config.Text != n.Config.Text {
		t.Fatal("checkbox undo did not restore the original Markdown")
	}
	at := core.Point{X: 127, Y: 109}
	app.PressAt(canvasSelector, at)
	app.PressAt(canvasSelector, at)
	app.Advance(20 * time.Millisecond)
	if a.notes.active == nil {
		t.Fatal("double-click did not enter editing")
	}
	app.Type(noteBodySelector, "前")
	if !strings.HasPrefix(a.notes.active.input.Markdown(), "- [ ] 前") {
		t.Fatal("double-click did not position the initial caret", a.notes.active.input.Markdown())
	}
	app.PressAt(canvasSelector, core.Point{X: 650, Y: 320})
	if a.notes.active != nil {
		t.Fatal("clicking elsewhere did not end editing")
	}
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	e.View = Viewport{Zoom: .1}
	e.Selection[n.ID] = true
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	q := nodeRect(n, e.Assets)
	if a.notes.active == nil || e.View.Zoom != 1 ||
		math.Abs(e.View.X+q.X+q.W/2-a.canvasW/2) > 1 || math.Abs(e.View.Y+q.Y+q.H/2-a.canvasH/2) > 1 {
		t.Fatal("small note was not centered at 100% before focus", e.View)
	}
	a.commitCanvasNote()
}

func TestNativeCanvasNoteEditingAlignment(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit rendering")
	}
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, appearance := range []string{"light", "dark"} {
			for _, zoom := range []float64{1, 2} {
				name := fmt.Sprintf("%gx%g-%s-%.0f", size.w, size.h, appearance, zoom*100)
				t.Run(name, func(t *testing.T) {
					f := newCanvasNoteEditFixture(t, "# 画布便签\n第二行")
					a, e := f.a, f.e
					n := e.Project.Graph.Nodes[0]
					n.Position = Point{22, 21}
					e.Project.Graph.Nodes[0].Position = n.Position
					e.reindex()
					e.View.Zoom, a.appearance = zoom, appearance
					app := desktopFixture(t, a.view, size.w, size.h, true)
					canvas := app.Find(canvasSelector).Bounds()
					read := app.Capture()
					app.Screenshot(name + "-read")
					tap := core.Point{X: core.Points(42 * zoom), Y: core.Points(40 * zoom)}
					app.PressAt(canvasSelector, tap)
					app.Key("enter")
					app.Advance(20 * time.Millisecond)
					if !app.Find(noteBodySelector).Focused {
						t.Fatal("the native editor did not claim focus")
					}
					edited := app.Capture()
					app.Screenshot(name + "-edit")
					ratio := float64(read.Bounds().Dx()) / float64(size.w)
					x := float64(canvas.Origin.X) + (n.Position.X+canvasNotePadding)*zoom
					y := float64(canvas.Origin.Y) + (n.Position.Y+canvasNotePadding)*zoom
					pixels := func(x0, y0, x1, y1 float64) image.Rectangle {
						return image.Rect(int((x+x0*zoom)*ratio), int((y+y0*zoom)*ratio),
							int((x+x1*zoom)*ratio), int((y+y1*zoom)*ratio))
					}
					contrast := appearance == "dark"
					// Leave the insertion bar out of the heading comparison.
					assertCanvasNoteTextAlignment(t, read, edited, pixels(5, 0, 100, 34), contrast, ratio)
					assertCanvasNoteTextAlignment(t, read, edited, pixels(-3, 36, 50, 59), contrast, ratio)
					app.Key("escape")
					app.Advance(20 * time.Millisecond)
					returned := app.Capture()
					assertCanvasNoteTextAlignment(t, read, returned, pixels(5, 0, 100, 34), contrast, ratio)
					assertCanvasNoteTextAlignment(t, read, returned, pixels(-3, 36, 50, 59), contrast, ratio)
					var unchanged bool
					app.Post(func() { unchanged = a.notes.active == nil && len(e.undo) == 0 })
					app.Settle()
					if !unchanged {
						t.Fatal("Escape on an untouched note changed the canvas")
					}
				})
			}
		}
	}
}

func assertCanvasNoteTextAlignment(t *testing.T, before, after image.Image, region image.Rectangle, dark bool, ratio float64) {
	t.Helper()
	textBounds := func(img image.Image) image.Rectangle {
		var bounds image.Rectangle
		for y := region.Min.Y; y < region.Max.Y; y++ {
			for x := region.Min.X; x < region.Max.X; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				brightness := (r + g + b) / (3 * 257)
				if (!dark && brightness < 110) || (dark && brightness > 170) {
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if bounds.Empty() {
			t.Fatal("text was not rendered in its expected region", region)
		}
		return bounds
	}
	read, edited := textBounds(before), textBounds(after)
	dx := float64(edited.Min.X-read.Min.X) / ratio
	dy := float64(edited.Min.Y-read.Min.Y) / ratio
	if math.Abs(dx) > 1 || math.Abs(dy) > 1 ||
		math.Abs(float64(edited.Max.X-read.Max.X)/ratio) > 1 ||
		math.Abs(float64(edited.Max.Y-read.Max.Y)/ratio) > 1 {
		t.Fatalf("note text shifted by (%g, %g) pt, bounds %v → %v", dx, dy, read, edited)
	}
	t.Logf("note text shift (%g, %g) pt", dx, dy)
}

func TestNativeCanvasNoteEditingKeys(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for patched input")
	}
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	id := e.Project.Graph.Nodes[0].ID
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.PressAt(canvasSelector, core.Point{X: 128, Y: 108})
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	app.Type(noteBodySelector, "修改")
	app.Key("mod+z")
	var markdown string
	app.Post(func() { markdown = a.notes.active.input.Markdown() })
	app.Settle()
	if markdown != "原稿" {
		t.Fatal("focused undo did not undo typing inside the note", markdown)
	}
	app.Key("mod+shift+z")
	app.Key("escape")
	app.Advance(20 * time.Millisecond)
	// Press canvas undo before handling the asynchronous final draft.
	app.Key("mod+z")
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	var committed string
	app.Post(func() { committed = e.Node(id).Config.Text })
	app.Settle()
	if committed != "原稿" {
		t.Fatal("undo did not restore the original canvas text", committed)
	}
	app.Key("mod+shift+z")
	app.Post(func() { committed = e.Node(id).Config.Text })
	app.Settle()
	if committed != "修改原稿" {
		t.Fatal("redo did not restore the Escape commit", committed)
	}
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	app.Type(noteBodySelector, "再")
	app.Key("mod+enter")
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	app.Post(func() { committed = e.Node(id).Config.Text })
	app.Settle()
	if committed != "再修改原稿" {
		t.Fatal("Command + Enter did not save", committed)
	}
}
