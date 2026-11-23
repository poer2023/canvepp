package main

import (
	"testing"
	"time"
)

func TestGenerateFromLockedLayout(t *testing.T) {
	fixtureCodex(t)
	a := testDesktop()
	a.store = testStore(t)
	a.saves = newSaveQueue(a.store, func(string, int, error) {})
	defer close(a.saves.wake)
	e := a.editor
	e.OnChange = func() { a.changed(e) }
	reference, err := a.store.ImportImage(tinyPNG(), e.Project.ID, "0", "reference.png", "import", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.Assets[reference.ID] = reference
	e.Node("0").Asset = reference.ID
	e.Selection["0"] = true
	e.toggleNodeLock("0")
	e.toggleCanvasLock()
	a.prompt = "布局锁生成测试"
	source := e.Node("0").Position
	a.generate()
	if len(a.runs) != 1 || len(e.Project.Graph.Nodes) != 4 || len(e.Project.Graph.Edges) != 3 {
		t.Fatal("generation did not create its output node and connection")
	}
	output := e.Node(a.runs[0].NodeID)
	pos := output.Position
	e.BeginDrag()
	e.MoveDrag(50, 50)
	e.EndDrag()
	if pos == source || pos != output.Position || !e.positionLocked(output) || e.Node("0").Position != source {
		t.Fatal("generated node shifted locked layout")
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		run, err := a.store.NativeRun(a.runs[0].ID)
		if err == nil && run.Status == "succeeded" && run.Result != "" {
			return
		}
		if err == nil && (run.Status == "failed" || run.Status == "unknown") {
			t.Fatal(run.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("fixture generation did not complete")
}
