package main

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"canvepp/native/internal/noteview"
)

func mustNote(t testing.TB, s *Store, id string) Note {
	t.Helper()
	n, err := s.Note(id)
	if err != nil {
		t.Fatal(id, err)
	}
	return n
}

func baselineNotesLibrary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	fixture, err := os.Open("testdata/global-notes-bb5d7e4.sqlite.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close()
	gz, err := gzip.NewReader(fixture)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	db, err := os.Create(filepath.Join(dir, "canvepp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(db, gz)
	if err := errors.Join(copyErr, db.Close()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGlobalNotesMigrateBaselineAndReopen(t *testing.T) {
	dir := baselineNotesLibrary(t)
	check := func(s *Store) Note {
		t.Helper()
		p, err := s.Projects()
		if err != nil || len(p) != 1 || len(p[0].Graph.Nodes) != 1 {
			t.Fatal(p, err)
		}
		card := p[0].Graph.Nodes[0]
		if card != (Node{ID: "legacy-live", ProjectID: "legacy-canvas", NoteID: "legacy-live", Kind: noteNodeKind,
			Position: Point{40, 55}, NoteSize: Point{370, 260}, PositionLocked: true}) {
			t.Fatal("migration did not reduce the canvas card to a reference", card)
		}
		live := mustNote(t, s, card.NoteID)
		if live.Body != "  ## 恢复标题\r\n\n- [ ] 原样恢复" || live.Title != "导入标题" || live.Color != "lavender" ||
			live.LegacyID != "source-id" || live.Revision != 2 || live.CreatedAt == "" {
			t.Fatal("migration lost body, metadata, or draft", live)
		}
		trash, err := s.Trashed(p[0].ID)
		if err != nil || len(trash) != 1 || trash[0].ID != "trash-row" || trash[0].Node.NoteID != "legacy-trash" ||
			trash[0].Node.Config.Text != "" || trash[0].Node.NoteColor != "" {
			t.Fatal("migration lost the card recycle bin", trash, err)
		}
		if n := mustNote(t, s, "legacy-trash"); n.Body != "回收站正文" || n.Color != "sand" || n.DeletedAt != "" {
			t.Fatal("card trash erroneously removed the note from the library", n)
		}
		if n := mustNote(t, s, "orphan"); n.Body != "未落盘的便签" {
			t.Fatal("orphan draft was lost", n)
		}
		rows, err := s.NoteWindows()
		if err != nil || !slices.Equal(rows, []NoteWindow{{NoteID: live.ID, X: 42, Y: 60, Width: 355, Height: 244, Pinned: true, Open: true}}) {
			t.Fatal("migration lost window state", rows, err)
		}
		list, err := s.ListNotes("", false)
		if err != nil || len(list) != 3 {
			t.Fatal("unexpected migrated note count", list, err)
		}
		var drafts int
		if err := s.DB.QueryRow("SELECT count(*) FROM note_drafts").Scan(&drafts); err != nil || drafts != 0 {
			t.Fatal("recovery did not retire drafts", drafts, err)
		}
		return live
	}
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := check(s)
	var marker string
	if err = s.DB.QueryRow("SELECT value FROM native_meta WHERE key='global_notes_v1'").Scan(&marker); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if check(r) != first {
		t.Fatal("reopen changed the migrated note")
	}
	var after string
	if err = r.DB.QueryRow("SELECT value FROM native_meta WHERE key='global_notes_v1'").Scan(&after); err != nil || after != marker {
		t.Fatal("migration ran again", after, err)
	}
}

func TestGlobalNotesMigrationRollsBackBeforeRetry(t *testing.T) {
	dir := baselineNotesLibrary(t)
	db, err := sql.Open("sqlite", filepath.Join(dir, "canvepp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TRIGGER block_note_migration BEFORE UPDATE ON canvas_trash
		BEGIN SELECT RAISE(ABORT, 'migration interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	if s, err := openStore(dir); err == nil {
		s.Close()
		t.Fatal("migration accepted a failing trash rewrite")
	}
	var legacy, global int
	if err = db.QueryRow("SELECT count(*) FROM pragma_table_info('note_drafts') WHERE name='node_id'").Scan(&legacy); err != nil || legacy != 1 {
		t.Fatal("migration left a half-migrated draft table", legacy, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='notes'").Scan(&global); err != nil || global != 0 {
		t.Fatal("migration left a partial note table", global, err)
	}
	if _, err = db.Exec("DROP TRIGGER block_note_migration"); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if mustNote(t, s, "legacy-live").Revision != 2 {
		t.Fatal("migration retry lost the draft")
	}
}

func TestGlobalNoteReferencesUndoCopyAndRecycle(t *testing.T) {
	s := testStore(t)
	n, err := s.CreateNote(NoteContent{Title: "My title", Body: "开头", Color: "rose"})
	if err != nil {
		t.Fatal(err)
	}
	from := newEditor(Project{ID: "from", Name: "原画布"}, nil, nil)
	to := newEditor(Project{ID: "to", Name: "目标画布"}, nil, nil)
	from.store, to.store = s, s
	a, err := from.PlaceNote(n.ID, Point{40, 50})
	if err != nil {
		t.Fatal(err)
	}
	b, err := to.PlaceNote(n.ID, Point{60, 80})
	if err != nil {
		t.Fatal(err)
	}
	c, err := to.PlaceNote(n.ID, Point{330, 80})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []*Editor{from, to} {
		if err := e.saveSnapshot(e.Project).save(s); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.SaveNoteWindow(NoteWindow{NoteID: n.ID, Open: true}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListNotes("my TITLE", false)
	if err != nil || len(list) != 1 || !list[0].Pinned || !slices.Equal(list[0].Canvases, []NoteCanvasReference{
		{ProjectID: "from", Name: "原画布", Count: 1}, {ProjectID: "to", Name: "目标画布", Count: 2},
	}) {
		t.Fatal("title search, counts, or pin failed", list, err)
	}
	if _, ok := to.matchCanvas(libraryQuery{"新文本"}); ok {
		t.Fatal("unexpected initial match")
	}
	edit := from.resolvedNote(a)
	edit.Config.Text = "新文本"
	if err = from.Edit(edit); err != nil {
		t.Fatal(err)
	}
	if id, ok := to.matchCanvas(libraryQuery{"新文本"}); !ok || id != b.ID {
		t.Fatal("search stayed stale", id, ok)
	}
	if to.resolvedNote(c).Config.Text != "新文本" || to.Node(c.ID).Config.Text != "" {
		t.Fatal("projection failed or wrote body onto a reference")
	}
	newer := to.resolvedNote(b)
	newer.Config.Text, newer.NoteColor = "别处的内容", "mint"
	if err = to.Edit(newer); err != nil {
		t.Fatal(err)
	}
	var conflict error
	from.noteHistoryError = func(err error) { conflict = err }
	from.Undo()
	if !errors.Is(conflict, errNoteConflict) || mustNote(t, s, n.ID).Body != newer.Config.Text {
		t.Fatal("stale undo overwrote the other canvas", conflict)
	}
	if _, err = s.UpdateNote(n.ID, n.Revision, n.Content()); !errors.Is(err, errNoteConflict) {
		t.Fatal("stale revision accepted", err)
	}
	to.Undo()
	if mustNote(t, s, n.ID).Body != "新文本" {
		t.Fatal("matching undo failed")
	}
	to.Redo()
	if mustNote(t, s, n.ID).Color != "mint" {
		t.Fatal("matching redo failed")
	}
	clip := to.Copy()
	if err = to.Paste(clip, Point{700, 220}); err != nil {
		t.Fatal(err)
	}
	copy := to.Selected()[0]
	if copy.NoteID == n.ID || mustNote(t, s, copy.NoteID).Title != n.Title || to.resolvedNote(copy).Config.Text != newer.Config.Text {
		t.Fatal("clipboard did not create an independent copy", copy)
	}
	n = mustNote(t, s, n.ID)
	if err = s.TrashNote(n.ID, n.Revision); err != nil {
		t.Fatal(err)
	}
	if from.Hit(Point{42, 52}) != "" || to.visible(b) || !to.visible(copy) {
		t.Fatal("trash hid the wrong card set")
	}
	if list, err := s.ListNotes("别处", true); err != nil || len(list) != 1 || list[0].Pinned {
		t.Fatal(list, err)
	}
	if err = s.RestoreNote(n.ID, n.Revision+1); err != nil || !to.visible(b) {
		t.Fatal("restore did not show references", err)
	}
	clear(to.Selection)
	to.Selection[c.ID] = true
	to.Delete()
	if err := to.saveSnapshot(to.Project).save(s); err != nil {
		t.Fatal(err)
	}
	n = mustNote(t, s, n.ID)
	if err = s.TrashNote(n.ID, n.Revision); err != nil {
		t.Fatal(err)
	}
	if err = s.PurgeNote(n.ID, n.Revision+1); err != nil {
		t.Fatal(err)
	}
	if err = to.saveSnapshot(to.Project).save(s); err != nil {
		t.Fatal("queued canvas after purge", err)
	}
	projects, err := s.Projects()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		for _, card := range p.Graph.Nodes {
			if card.NoteID == n.ID {
				t.Fatal("purge left or resurrected a reference", card)
			}
		}
		trash, err := s.Trashed(p.ID)
		if err != nil || slices.ContainsFunc(trash, func(t Trash) bool { return t.Node.NoteID == n.ID }) {
			t.Fatal("purge left a trash reference", trash, err)
		}
	}
	if mustNote(t, s, copy.NoteID).Body != newer.Config.Text {
		t.Fatal("purge removed clipboard copy")
	}
}

func TestGlobalNoteLibrarySessionReservesIDAcrossCards(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "原稿")
	a, e := f.a, f.e
	card := e.Project.Graph.Nodes[0]
	other, err := e.PlaceNote(card.NoteID, Point{350, 350})
	if err != nil {
		t.Fatal(err)
	}
	a.beginCanvasNote(card, false, nil)
	first := a.notes.active
	a.beginCanvasNote(other, false, nil)
	if a.notes.active != first {
		t.Fatal("duplicate card acquired a second editor")
	}
	if _, err = a.BeginGlobalNoteEdit(card.NoteID, noteview.EditorOptions{}); err == nil {
		t.Fatal("library acquired the same edit")
	}
	a.commitCanvasNote()
	edit, err := a.BeginGlobalNoteEdit(card.NoteID, noteview.EditorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.beginCanvasNote(other, false, nil)
	if a.notes.active != nil {
		t.Fatal("canvas acquired the library's edit")
	}
	a.noteSessionChanged(edit, "库中编辑")
	done := false
	a.EndGlobalNoteEdit(func(err error) {
		if err != nil {
			t.Error(err)
		}
		done = true
	})
	f.wait(t, nil, func() bool { return done })
	if got := e.resolvedNote(other).Config.Text; got != "库中编辑" {
		t.Fatal("reference failed to refresh", got)
	}
	if err := a.GlobalNoteHistory(false); err != nil || e.resolvedNote(card).Config.Text != "原稿" {
		t.Fatal("library undo did not refresh both cards", err)
	}
	if err := a.GlobalNoteHistory(true); err != nil || e.resolvedNote(card).Config.Text != "库中编辑" {
		t.Fatal("library redo did not refresh both cards", err)
	}
}

func BenchmarkGlobalNoteProjection300(b *testing.B) {
	dir := b.TempDir()
	s, err := openStore(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	e := newEditor(Project{ID: "bench"}, nil, nil)
	e.store = s
	for i := range 30 {
		n, err := s.CreateNote(NoteContent{Body: strings.Repeat("## 富文本\n- [ ] 计划\n", 60), Color: "mint"})
		if err != nil {
			b.Fatal(err)
		}
		for j := range 10 {
			if _, err = e.PlaceNote(n.ID, Point{float64(i * 260), float64(j * 220)}); err != nil {
				b.Fatal(err)
			}
		}
	}
	for b.Loop() {
		for _, card := range e.Project.Graph.Nodes {
			resolved := e.resolvedNote(card)
			if resolved.ConfigVersion != 1 || resolved.Config.Text == "" {
				b.Fatal("missing projection")
			}
			_ = e.canvasNoteLayout(resolved)
		}
	}
}

func TestGlobalNoteConcurrentUpdatesOnlyCommitOneRevision(t *testing.T) {
	s := testStore(t)
	n, err := s.CreateNote(NoteContent{Body: "原稿"})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, body := range []string{"第一稿", "第二稿"} {
		go func() {
			<-start
			_, err := s.UpdateNote(n.ID, n.Revision, NoteContent{Body: body, Color: n.Color})
			result <- err
		}()
	}
	close(start)
	a, b := <-result, <-result
	if !((a == nil && errors.Is(b, errNoteConflict)) || (b == nil && errors.Is(a, errNoteConflict))) {
		t.Fatal("concurrent writers did not produce one conflict", a, b)
	}
	if got := mustNote(t, s, n.ID); got.Revision != n.Revision+1 || got.Body == n.Body {
		t.Fatal("concurrent writes did not commit exactly once", got)
	}
}

func TestGlobalNotesMergeOldLibraryKeepsSourceUntouched(t *testing.T) {
	dir := baselineNotesLibrary(t)
	path := filepath.Join(dir, "canvepp.sqlite")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dest := testStore(t)
	report, err := dest.mergeLibrary(dir, true)
	if err != nil || report.Imported != 1 || report.NotesImported != 3 {
		t.Fatal(report, err)
	}
	if n := mustNote(t, dest, "legacy-live"); n.Revision != 2 || !strings.Contains(n.Body, "原样恢复") {
		t.Fatal("merging a legacy library did not recover its draft", n)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatal("source SQLite changed", err)
	}
}
