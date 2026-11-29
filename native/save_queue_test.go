package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestSaveQueueMoveSkipsHistoryAndTrashWrites(t *testing.T) {
	s, e := testStore(t), fixture()
	q := testSaveQueue(t, s, e)
	e.Selection["0"] = true
	e.Delete()
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	checkSaveRows(t, s, 1, 1)

	r := NativeRun{ID: "completed", ProjectID: e.Project.ID, NodeID: "1", Status: "succeeded", UpdatedAt: timestamp()}
	if err := s.SaveRun(r); err != nil {
		t.Fatal(err)
	}
	e.showRunOperation(*runOperation(r), false)
	r.ID, r.Status = "cancelled", "queued"
	if err := s.QueueRuns([]NativeRun{r}); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelRun(r.ID); err != nil {
		t.Fatal(err)
	}
	r, err := s.NativeRun(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.showRunOperation(cancelOperation(r), false)
	// BEFORE INSERT also detects attempted upserts that would write zero rows.
	saveTestSQL(t, s, `
		CREATE TRIGGER reject_history_replay BEFORE INSERT ON operation_events
		BEGIN SELECT RAISE(ABORT, 'unexpected history write'); END;
		CREATE TRIGGER reject_history_update BEFORE UPDATE ON operation_events
		BEGIN SELECT RAISE(ABORT, 'unexpected history update'); END;
		CREATE TRIGGER reject_trash_replay BEFORE INSERT ON canvas_trash
		BEGIN SELECT RAISE(ABORT, 'unexpected trash write'); END;
		CREATE TRIGGER reject_trash_update BEFORE UPDATE ON canvas_trash
		BEGIN SELECT RAISE(ABORT, 'unexpected trash update'); END;
	`)
	e.Selection["1"] = true
	e.BeginDrag()
	e.MoveDrag(30, 0)
	e.EndDrag()
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	checkSaveRows(t, s, 3, 1)
	reopened, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.editor.Node("1").Position.X; got != 330 {
		t.Fatalf("moved node X = %v, want 330", got)
	}
	q.Put(reopened.editor)
	if err = q.Flush(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveQueueRetriesUncommittedHistoryAndTrash(t *testing.T) {
	s, e := testStore(t), fixture()
	q := testSaveQueue(t, s, e)
	q.Put(e)
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	saveTestSQL(t, s, `
		CREATE TRIGGER fail_history BEFORE INSERT ON operation_events
		BEGIN SELECT RAISE(ABORT, 'history write failed'); END;
	`)
	e.Selection["0"] = true
	e.Delete()
	first := e.Events[0].ID
	if err := q.Flush(); err == nil || !strings.Contains(err.Error(), "history write failed") {
		t.Fatalf("failed save = %v", err)
	}
	checkSaveRows(t, s, 0, 0)
	projects, err := s.Projects()
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].Revision != 0 || len(projects[0].Graph.Nodes) != 3 {
		t.Fatalf("failed save changed the stored graph: %+v", projects)
	}

	saveTestSQL(t, s, "DROP TRIGGER fail_history")
	r := NativeRun{ID: "unsaved", ProjectID: e.Project.ID, NodeID: "0", Status: "failed", UpdatedAt: timestamp()}
	e.showRunOperation(*runOperation(r), true)
	q.Put(e)
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	checkSaveRows(t, s, 2, 1)
	events, err := s.Operations(e.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if events[0].ID != first || events[1].ID != runOperation(r).ID {
		t.Fatalf("retried history = %+v", events)
	}
}

func TestSaveSnapshotsAcknowledgeOnlyCommittedChanges(t *testing.T) {
	s, e := testStore(t), fixture()
	e.Selection["0"] = true
	e.Delete()
	first := e.Project
	first.Graph = cloneGraph(first.Graph)
	older := e.saveSnapshot(first)

	e.Selection["1"] = true
	e.Delete()
	newer := e.saveSnapshot(e.Project)
	if err := older.save(s); err != nil {
		t.Fatal(err)
	}
	checkSaveRows(t, s, 1, 1)
	saveTestSQL(t, s, `
		CREATE TRIGGER reject_history_replay BEFORE INSERT ON operation_events
		WHEN EXISTS (SELECT 1 FROM operation_events WHERE id = NEW.id)
		BEGIN SELECT RAISE(ABORT, 'unexpected history replay'); END;
		CREATE TRIGGER reject_trash_replay BEFORE INSERT ON canvas_trash
		WHEN EXISTS (SELECT 1 FROM canvas_trash WHERE id = NEW.id)
		BEGIN SELECT RAISE(ABORT, 'unexpected trash replay'); END;
	`)
	if err := newer.save(s); err != nil {
		t.Fatal(err)
	}
	checkSaveRows(t, s, 2, 2)
}

func TestSaveQueueUpdatesTrashWithLateResult(t *testing.T) {
	s, e := testStore(t), fixture()
	q := testSaveQueue(t, s, e)
	e.Selection["0"], e.Selection["1"] = true, true
	e.Delete()
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	saveTestSQL(t, s, `
		CREATE TRIGGER reject_unrelated_trash_insert BEFORE INSERT ON canvas_trash
		WHEN NEW.node_id <> '0'
		BEGIN SELECT RAISE(ABORT, 'unrelated trash write'); END;
	`)
	if !adoptGeneratedResult(e, "0", "late-image") {
		t.Fatal("late image did not update trash")
	}
	e.changed()
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	r := NativeRun{ID: "recover-after-restart", ProjectID: e.Project.ID, NodeID: "0", Status: "succeeded"}
	asset, err := s.ImportImage(tinyPNG(), r.ProjectID, r.NodeID, "recovered.png", "generation", r.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Result = asset.ID
	if err = s.SaveRun(r); err != nil {
		t.Fatal(err)
	}
	if _, err = newDesktop(s); err != nil {
		t.Fatal(err)
	}
	trash, err := s.Trashed(e.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range trash {
		if item.Node.ID == "0" {
			if item.Node.Asset != "late-image" || item.Display != "late-image" ||
				len(item.Assets) != 2 || item.Assets[0] != "late-image" || item.Assets[1] != asset.ID {
				t.Fatalf("trash entry dropped a late image: %+v", item)
			}
			return
		}
	}
	t.Fatal("missing updated trash entry")
}

func testSaveQueue(t *testing.T, s *Store, e *Editor) *saveQueue {
	t.Helper()
	q := newSaveQueue(s, func(string, int, error) {})
	t.Cleanup(func() { close(q.wake) })
	e.OnChange = func() { q.Put(e) }
	return q
}

func saveTestSQL(t *testing.T, s *Store, query string) {
	t.Helper()
	if _, err := s.DB.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func checkSaveRows(t *testing.T, s *Store, wantEvents, wantTrash int) {
	t.Helper()
	var events, trash int
	err := s.DB.QueryRow("SELECT (SELECT count(*) FROM operation_events), (SELECT count(*) FROM canvas_trash)").Scan(&events, &trash)
	if err != nil {
		t.Fatal(err)
	}
	if events != wantEvents || trash != wantTrash {
		t.Fatalf("stored history/trash = %d/%d, want %d/%d", events, trash, wantEvents, wantTrash)
	}
}

func BenchmarkSaveCanvasWithHistoryAndTrash(b *testing.B) {
	s, err := openStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	p := Project{ID: "benchmark", Name: "Save benchmark", SchemaVersion: 1}
	body := strings.Repeat("a", 2*1024)
	for i := range 500 {
		at := Point{X: float64(i)}
		var n Node
		if i < 300 {
			n = newNoteNode(p.ID, at, "")
			if err := n.setNoteBody(body); err != nil {
				b.Fatal(err)
			}
		} else {
			n = newNode(p.ID, at)
		}
		p.Graph.Nodes = append(p.Graph.Nodes, n)
	}
	at := timestamp()
	events := make([]Operation, 500)
	for i := range events {
		events[i] = Operation{ID: fmt.Sprint(i), ProjectID: p.ID, Action: "create", Text: "新建了 1 项内容", Nodes: []string{p.Graph.Nodes[i].ID}, At: at, UpdatedAt: at}
	}
	trash := make([]Trash, 100)
	for i := range trash {
		trash[i] = Trash{ID: fmt.Sprint(i), ProjectID: p.ID, Node: newNode(p.ID, Point{}), DeletedAt: at}
	}
	if err := s.SaveWithOperations(p, trash, events); err != nil {
		b.Fatal(err)
	}
	e := newEditor(p, nil, trash)
	e.Events = events
	e.Selection[p.Graph.Nodes[0].ID] = true
	q := newSaveQueue(s, func(string, int, error) {})
	b.Cleanup(func() { close(q.wake) })
	e.OnChange = func() { q.Put(e) }
	for b.Loop() {
		e.BeginDrag()
		e.MoveDrag(1, 0)
		e.EndDrag()
		if err := q.Flush(); err != nil {
			b.Fatal(err)
		}
	}
}
