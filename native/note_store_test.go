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

func TestNoteDraftCommitWaitsForSaveAndPreservesNewerDraft(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	saveTestSQL(t, s, `CREATE TRIGGER reject_canvas_before_note_commit BEFORE UPDATE ON projects
		BEGIN SELECT RAISE(ABORT, 'draft changed canvas'); END`)
	draft, err := s.SaveNoteDraft(n.ProjectID, n.ID, "# 第一次提交")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.NoteDraft(n.ProjectID, n.ID); err != nil || got != draft {
		t.Fatalf("draft = %+v, %v", got, err)
	}
	assertSaved := func(want string) {
		t.Helper()
		projects, err := s.Projects()
		if err != nil || len(projects) != 1 || projects[0].Graph.Nodes[0].Config.Text != want {
			t.Fatalf("canvas has not reached the expected stored revision: %v", err)
		}
	}
	assertSaved(n.Config.Text)
	saveTestSQL(t, s, "DROP TRIGGER reject_canvas_before_note_commit")

	if err := e.CommitNoteDraft(n, draft); err != nil {
		t.Fatal(err)
	}
	if len(e.undo) != 2 || e.Node(n.ID).Config.Text != draft.Body {
		t.Fatal("commit did not create one editor command")
	}
	saveTestSQL(t, s, `CREATE TRIGGER reject_draft_retirement BEFORE DELETE ON note_drafts
		BEGIN SELECT RAISE(ABORT, 'draft retirement failed'); END`)
	snapshot := e.saveSnapshot(e.Project)
	if err := snapshot.save(s); err == nil {
		t.Fatal("canvas committed despite failed draft retirement")
	}
	assertSaved(n.Config.Text)
	if got, err := s.NoteDraft(n.ProjectID, n.ID); err != nil || got != draft {
		t.Fatalf("failed save lost draft: %+v, %v", got, err)
	}
	saveTestSQL(t, s, "DROP TRIGGER reject_draft_retirement")
	newer, err := s.SaveNoteDraft(n.ProjectID, n.ID, "- [x] 第二次提交")
	if err != nil {
		t.Fatal(err)
	}
	if err := snapshot.save(s); err != nil {
		t.Fatal(err)
	}
	assertSaved(draft.Body)
	if got, err := s.NoteDraft(n.ProjectID, n.ID); err != nil || got != newer {
		t.Fatalf("older save removed the newer draft: %+v, %v", got, err)
	}
	if err := s.DeleteNoteDraft(draft); err != nil {
		t.Fatal(err)
	}
	if got, err := s.NoteDraft(n.ProjectID, n.ID); err != nil || got != newer {
		t.Fatalf("stale discard removed the newer draft: %+v, %v", got, err)
	}
	if err := e.CommitNoteDraft(*e.Node(n.ID), newer); err != nil {
		t.Fatal(err)
	}
	q := testSaveQueue(t, s, e)
	q.Put(e)
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	assertSaved(newer.Body)
	if _, err := s.NoteDraft(n.ProjectID, n.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("committed draft still exists: %v", err)
	}

	unchanged, err := s.SaveNoteDraft(n.ProjectID, n.ID, newer.Body)
	if err != nil {
		t.Fatal(err)
	}
	revision, undo := e.Project.Revision, len(e.undo)
	if err := e.CommitNoteDraft(*e.Node(n.ID), unchanged); err != nil {
		t.Fatal(err)
	}
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	if e.Project.Revision != revision || len(e.undo) != undo {
		t.Fatal("unchanged note commit added an editor command")
	}
	if _, err := s.NoteDraft(n.ProjectID, n.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unchanged committed draft still exists: %v", err)
	}
}

func TestNoteDraftsRecoverAtOpenAndRemoveMissingNodes(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	image := newNode(n.ProjectID, Point{})
	if err := e.Add([]Node{image}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	body := "  ## 恢复标题\r\n\n- [ ] 原样恢复"
	for _, record := range []struct{ projectID, nodeID, body string }{
		{n.ProjectID, n.ID, body},
		{n.ProjectID, "missing", "孤立草稿"},
		{n.ProjectID, image.ID, "图片的非法草稿"},
		{"missing", "missing-project", "孤立画布草稿"},
	} {
		if _, err := s.SaveNoteDraft(record.projectID, record.nodeID, record.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStore(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	projects, err := reopened.Projects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("reopened canvases = %d, %v", len(projects), err)
	}
	want := n
	want.Config.Text, want.Name = body, "恢复标题"
	want.ConfigVersion++
	if got := projects[0].Graph.Nodes; len(got) != 2 || got[0] != want || got[1] != image {
		t.Fatalf("reopened canvas nodes = %+v", got)
	}
	if projects[0].Revision != e.Project.Revision+1 {
		t.Fatal("recovery did not advance the canvas revision once")
	}
	var drafts int
	if err = reopened.DB.QueryRow("SELECT COUNT(*) FROM note_drafts").Scan(&drafts); err != nil || drafts != 0 {
		t.Fatalf("drafts after recovery = %d, %v", drafts, err)
	}
}

func TestNotePurgeRemovesSideRecordsAndBlocksLateWrites(t *testing.T) {
	s := testStore(t)
	e, n := noteStoreFixture(t, s)
	w := NoteWindow{NodeID: n.ID, X: -450.5, Y: 39, Width: 380, Height: 410, Pinned: true, Open: true}
	saveTestSQL(t, s, `CREATE TRIGGER reject_canvas_window_write BEFORE UPDATE ON projects
		BEGIN SELECT RAISE(ABORT, 'window changed canvas'); END`)
	if err := s.SaveNoteWindow(w); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.NoteWindows(); err != nil || !slices.Equal(rows, []NoteWindow{w}) {
		t.Fatalf("windows = %+v, %v", rows, err)
	}
	w.X, w.Open = 38.25, false
	if err := s.SaveNoteWindow(w); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.NoteWindows(); err != nil || !slices.Equal(rows, []NoteWindow{w}) {
		t.Fatalf("updated windows = %+v, %v", rows, err)
	}
	saveTestSQL(t, s, "DROP TRIGGER reject_canvas_window_write")
	draft, err := s.SaveNoteDraft(n.ProjectID, n.ID, "未提交草稿")
	if err != nil {
		t.Fatal(err)
	}
	e.Delete()
	if err := e.CommitNoteDraft(n, draft); !errors.Is(err, errNoteMissing) {
		t.Fatalf("draft resurrected a trashed note: %v", err)
	}
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NoteDraft(n.ProjectID, n.ID); err != nil {
		t.Fatalf("moving to trash deleted the draft: %v", err)
	}
	saveTestSQL(t, s, `CREATE TRIGGER reject_note_window_deletion BEFORE DELETE ON note_windows
		BEGIN SELECT RAISE(ABORT, 'window deletion failed'); END`)
	if _, err := s.PurgeCard(n.ProjectID, n.ID); err == nil {
		t.Fatal("permanent deletion committed despite window deletion failure")
	}
	if _, err := s.NoteDraft(n.ProjectID, n.ID); err != nil {
		t.Fatalf("failed purge lost the draft: %v", err)
	}
	saveTestSQL(t, s, "DROP TRIGGER reject_note_window_deletion")
	if _, err := s.PurgeCard(n.ProjectID, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NoteDraft(n.ProjectID, n.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("purged note draft still exists: %v", err)
	}
	if rows, err := s.NoteWindows(); err != nil || len(rows) != 0 {
		t.Fatalf("purged note windows = %+v, %v", rows, err)
	}
	if _, err := s.SaveNoteDraft(n.ProjectID, n.ID, "迟到的草稿"); !errors.Is(err, errNoteMissing) {
		t.Fatalf("draft write after purge = %v", err)
	}
	if err := s.SaveNoteWindow(w); !errors.Is(err, errNoteMissing) {
		t.Fatalf("window write after purge = %v", err)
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
	w := NoteWindow{NodeID: n.ID, X: -15.25, Y: 20, Width: 300, Height: 410, Pinned: true, Open: true}
	if err := s.SaveNoteWindow(w); err != nil {
		t.Fatal(err)
	}
	const recoveredBody = "- [x] 备份草稿\n\n`原文`"
	if _, err := s.SaveNoteDraft(n.ProjectID, n.ID, recoveredBody); err != nil {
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
	n.Config.Text, n.Name = recoveredBody, "备份草稿"
	n.ConfigVersion++
	if err != nil || len(p) != 1 || !slices.Equal(p[0].Graph.Nodes, []Node{n}) {
		t.Fatalf("restored backup projects = %+v, %v", p, err)
	}
	if trash, err := r.Trashed(n.ProjectID); err != nil || len(trash) != 1 ||
		trash[0].Node.ID != throwaway.ID || trash[0].Node.NoteColor != throwaway.NoteColor ||
		trash[0].Node.NoteSize != throwaway.NoteSize || trash[0].Node.Config.Text != throwaway.Config.Text {
		t.Fatalf("restored backup trash = %+v, %v", trash, err)
	}
	if windows, err := r.NoteWindows(); err != nil || !slices.Equal(windows, []NoteWindow{w}) {
		t.Fatalf("restored backup windows = %+v, %v", windows, err)
	}
	if _, err := s.NoteDraft(n.ProjectID, n.ID); err != nil {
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
	if _, err := s.NoteDraft("old", "t"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("new draft table in old library = %v", err)
	}
}
