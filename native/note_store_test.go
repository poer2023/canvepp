package main

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func noteStoreFixture(t *testing.T, s *Store) (*Editor, Node) {
	t.Helper()
	e := newEditor(Project{ID: "notes", Name: "便签画布"}, nil, nil)
	e.store = s
	n := newNoteNode(e.Project.ID, Point{40, 55}, "lavender")
	n.NoteSize = Point{370, 260}
	n.Config.Text = "# 原正文\n**保留格式**"
	if err := e.Add([]Node{n}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	return e, *e.Node(n.ID)
}

func TestNoteDraftCommitIsAtomicAndPreservesNewerDraft(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	note := mustNote(t, s, n.NoteID)
	saveTestSQL(t, s, `CREATE TRIGGER reject_canvas_before_note_commit BEFORE UPDATE ON projects
		BEGIN SELECT RAISE(ABORT, 'draft changed canvas'); END`)
	draft, err := s.SaveNoteDraft(n.NoteID, "# 第一次提交")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.NoteDraft(n.NoteID); err != nil || got != draft {
		t.Fatal(got, err)
	}
	if mustNote(t, s, n.NoteID) != note {
		t.Fatal("draft modified committed content")
	}
	saveTestSQL(t, s, `CREATE TRIGGER reject_draft_retirement BEFORE DELETE ON note_drafts
		BEGIN SELECT RAISE(ABORT, 'draft retirement failed'); END`)
	if _, err := e.CommitNoteDraft(n.ID, note.Revision, draft); err == nil || mustNote(t, s, n.NoteID) != note || len(e.undo) != 1 {
		t.Fatal("note or history changed despite failed draft retirement", err)
	}
	if got, err := s.NoteDraft(n.NoteID); err != nil || got != draft {
		t.Fatal("failed commit lost draft", got, err)
	}
	saveTestSQL(t, s, "DROP TRIGGER reject_draft_retirement")
	newer, err := s.SaveNoteDraft(n.NoteID, "- [x] 第二次提交")
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.CommitNoteDraft(n.ID, note.Revision, draft)
	if err != nil || next.Body != draft.Body || len(e.undo) != 2 {
		t.Fatal("older snapshot did not commit once", next, err)
	}
	if err = s.DeleteNoteDraft(draft); err != nil {
		t.Fatal(err)
	}
	if got, err := s.NoteDraft(n.NoteID); err != nil || got != newer {
		t.Fatal("older commit or discard removed newer draft", got, err)
	}
	next, err = e.CommitNoteDraft(n.ID, next.Revision, newer)
	if err != nil || mustNote(t, s, n.NoteID).Body != newer.Body {
		t.Fatal(next, err)
	}
	if _, err := s.NoteDraft(n.NoteID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("committed draft still exists", err)
	}
	unchanged, err := s.SaveNoteDraft(n.NoteID, newer.Body)
	if err != nil {
		t.Fatal(err)
	}
	revision, undo := e.Project.Revision, len(e.undo)
	if _, err := e.CommitNoteDraft(n.ID, next.Revision, unchanged); err != nil {
		t.Fatal(err)
	}
	if e.Project.Revision != revision || len(e.undo) != undo {
		t.Fatal("unchanged note commit added an editor command")
	}
	if _, err := s.NoteDraft(n.NoteID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unchanged draft still exists", err)
	}
}

func TestNoteDraftsRecoverAtOpenAndRejectMissingNotes(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	image := newNode(n.ProjectID, Point{})
	if err := e.Add([]Node{image}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"missing", image.ID, "missing-project"} {
		if _, err := s.SaveNoteDraft(id, "非法草稿"); !errors.Is(err, errNoteMissing) {
			t.Fatal(id, err)
		}
	}
	body := "  ## 恢复标题\r\n\n- [ ] 原样恢复"
	if _, err := s.SaveNoteDraft(n.NoteID, body); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := openStore(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p, err := r.Projects()
	if err != nil || len(p) != 1 || !slices.Equal(p[0].Graph.Nodes, []Node{n, image}) || p[0].Revision != e.Project.Revision {
		t.Fatal("recovery changed card geometry or canvas revision", p, err)
	}
	if note := mustNote(t, r, n.NoteID); note.Body != body || note.Revision != 2 {
		t.Fatal("recovery lost body or revision", note)
	}
	if _, err := r.NoteDraft(n.NoteID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("draft survived recovery", err)
	}
}

func TestNotePurgeRemovesSideRecordsAndBlocksLateWrites(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	w := NoteWindow{NoteID: n.NoteID, X: -450.5, Y: 39, Width: 380, Height: 410, Pinned: true, Open: true}
	saveTestSQL(t, s, `CREATE TRIGGER reject_canvas_window_write BEFORE UPDATE ON projects
		BEGIN SELECT RAISE(ABORT, 'window changed canvas'); END`)
	for range 2 {
		if err := s.SaveNoteWindow(w); err != nil {
			t.Fatal(err)
		}
		if rows, err := s.NoteWindows(); err != nil || !slices.Equal(rows, []NoteWindow{w}) {
			t.Fatal(rows, err)
		}
		w.X, w.Open = 38.25, false
	}
	saveTestSQL(t, s, "DROP TRIGGER reject_canvas_window_write")
	if _, err := s.SaveNoteDraft(n.NoteID, "未提交草稿"); err != nil {
		t.Fatal(err)
	}
	e.Delete()
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeCard(n.ProjectID, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NoteDraft(n.NoteID); err != nil {
		t.Fatal("card purge touched the global draft", err)
	}
	if rows, err := s.NoteWindows(); err != nil || len(rows) != 1 {
		t.Fatal("card purge removed the global window", rows, err)
	}
	if err := s.TrashNote(n.NoteID, 1); err != nil {
		t.Fatal(err)
	}
	saveTestSQL(t, s, `CREATE TRIGGER reject_note_window_deletion BEFORE DELETE ON note_windows
		BEGIN SELECT RAISE(ABORT, 'window deletion failed'); END`)
	if err := s.PurgeNote(n.NoteID, 2); err == nil {
		t.Fatal("purge committed despite window deletion failure")
	}
	if _, err := s.NoteDraft(n.NoteID); err != nil {
		t.Fatal("failed purge lost draft", err)
	}
	saveTestSQL(t, s, "DROP TRIGGER reject_note_window_deletion")
	if err := s.PurgeNote(n.NoteID, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NoteDraft(n.NoteID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("purged note still has draft", err)
	}
	if rows, err := s.NoteWindows(); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if _, err := s.SaveNoteDraft(n.NoteID, "迟到的草稿"); !errors.Is(err, errNoteMissing) {
		t.Fatal(err)
	}
	if err := s.SaveNoteWindow(w); !errors.Is(err, errNoteMissing) {
		t.Fatal(err)
	}
}

func TestNoteBackupRestoresBodyStyleTrashAndWindow(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	throwaway := newNoteNode(n.ProjectID, Point{X: 500}, "rose")
	throwaway.Config.Text = "回收站正文"
	if err := e.Add([]Node{throwaway}, nil); err != nil {
		t.Fatal(err)
	}
	e.Delete()
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	w := NoteWindow{NoteID: n.NoteID, X: -15.25, Y: 20, Width: 300, Height: 410, Pinned: true, Open: true}
	if err := s.SaveNoteWindow(w); err != nil {
		t.Fatal(err)
	}
	const recoveredBody = "- [x] 备份草稿\n\n`原文`"
	if _, err := s.SaveNoteDraft(n.NoteID, recoveredBody); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	backup, restored := filepath.Join(dir, "backup"), filepath.Join(dir, "restore")
	if err := s.Backup(backup); err != nil {
		t.Fatal(err)
	}
	if err := restoreLibrary(backup, restored); err != nil {
		t.Fatal(err)
	}
	r, err := openStore(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p, err := r.Projects()
	if note := mustNote(t, r, n.NoteID); note.Body != recoveredBody || note.DisplayName() != "备份草稿" || note.Color != "lavender" {
		t.Fatal("restored note contents differ", note)
	}
	if err != nil || len(p) != 1 || !slices.Equal(p[0].Graph.Nodes, []Node{n}) {
		t.Fatalf("restored backup projects = %+v, %v", p, err)
	}
	if trash, err := r.Trashed(n.ProjectID); err != nil || len(trash) != 1 ||
		trash[0].Node.ID != throwaway.ID || trash[0].Node.NoteSize != throwaway.NoteSize ||
		mustNote(t, r, trash[0].Node.NoteID).Content() != (NoteContent{Body: throwaway.Config.Text, Color: throwaway.NoteColor}) {
		t.Fatalf("restored backup trash = %+v, %v", trash, err)
	}
	if windows, err := r.NoteWindows(); err != nil || !slices.Equal(windows, []NoteWindow{w}) {
		t.Fatalf("restored backup windows = %+v, %v", windows, err)
	}
	if _, err := s.NoteDraft(n.NoteID); err != nil {
		t.Fatalf("restoring backup changed the source draft: %v", err)
	}
}

func TestNoteTablesUpgradeV0613Library(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "canvepp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const body = `{"id":"old","name":"旧画布","schemaVersion":1,"graphRevision":8,"graph":{"nodes":[
		{"id":"i","projectId":"old","kind":"generate","name":"已有图片","position":{"x":30,"y":20},"config":{"text":"提示词"},"canvasScale":1.25},
		{"id":"t","projectId":"old","kind":"text","name":"已有文字","position":{"x":300,"y":20},"config":{"text":"文字正文"},"textSize":{"x":70,"y":40}}
	],"edges":[],"viewport":{"x":48,"y":48,"zoom":1}}}`
	if _, err := db.Exec("CREATE TABLE projects(id TEXT PRIMARY KEY,body TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects VALUES('old', ?)", body); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var raw string
	if err := s.DB.QueryRow("SELECT body FROM projects WHERE id='old'").Scan(&raw); err != nil || raw != body {
		t.Fatalf("migration rewrote the old canvas: %v", err)
	}
	p, err := s.Projects()
	if err != nil || len(p) != 1 || p[0].imageNodeCount() != 1 || p[0].Revision != 8 {
		t.Fatalf("old project = %+v, %v", p, err)
	}
	nodes := p[0].Graph.Nodes
	if len(nodes) != 2 || !nodes[0].isImage() || nodes[0].CanvasScale != 1.25 || !nodes[1].isText() ||
		nodes[1].Config.Text != "文字正文" || nodes[1].TextSize != (Point{70, 40}) {
		t.Fatalf("old nodes = %+v", nodes)
	}
	if windows, err := s.NoteWindows(); err != nil || len(windows) != 0 {
		t.Fatalf("new table in old library = %+v, %v", windows, err)
	}
	if _, err := s.NoteDraft("t"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("new draft table in old library = %v", err)
	}
}
