package main

import (
	"os"
	"slices"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPlaceholderGenerationKeepsNodeAndVersions(t *testing.T) {
	log := fixtureCodex(t)
	a := testDesktop()
	a.store = testStore(t)
	a.saves = newSaveQueue(a.store, func(string, int, error) {})
	defer close(a.saves.wake)
	e := a.editor
	e.OnChange = func() { a.changed(e) }
	e.Selection["0"] = true
	e.Node("0").PositionLocked = true
	before := *e.Node("0")
	edges := slices.Clone(e.Project.Graph.Edges)
	a.prompt, a.count = "测试原地生成", 2
	a.generate()
	a.generate()
	if len(a.runs) != 2 || !slices.Equal(e.Project.Graph.Edges, edges) || len(e.Project.Graph.Nodes) != 3 {
		t.Fatal("a repeated click or placeholder generation altered the graph")
	}
	for _, r := range a.runs {
		if r.NodeID != before.ID || len(r.Sources) != 0 || r.Params.N != 1 {
			t.Fatal("placeholder generated with an incorrect target or references", r)
		}
	}
	var results []NativeRun
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var err error
		results, err = a.store.NativeRuns()
		if err != nil {
			t.Fatal(err)
		}
		if len(results) == 2 && results[0].Status == "succeeded" && results[1].Status == "succeeded" {
			break
		}
	}
	if len(results) != 2 || results[0].Result == "" || results[1].Result == "" || results[0].Result == results[1].Result {
		t.Fatal("both generation results must be durable variants", results)
	}
	rpc, err := os.ReadFile(log)
	if err != nil || countLines(string(rpc), "turn/start") != 2 {
		t.Fatal("the run group did not submit each expected variant once", err)
	}
	reopened, err := newDesktop(a.store)
	if err != nil {
		t.Fatal(err)
	}
	node := reopened.editor.Node(before.ID)
	if node == nil || node.Asset != results[1].Result || node.Position != before.Position || node.Name != before.Name ||
		!node.PositionLocked || node.Config.Note != before.Config.Note || !slices.Equal(reopened.editor.Project.Graph.Edges, edges) {
		t.Fatal("reopening failed to adopt the first result at the original slot", node)
	}
	reopened.editor.Selection[node.ID] = true
	tt := nsgotest.Start(t, func(scope *core.Scope) core.Node { return ui.NewSurface(scope, reopened.view, nil).Node() }, nsgotest.Size(1440, 900))
	tt.Press("label:展开来源抽屉")
	tt.Press("label:切换到图片版本 2")
	if node.Asset != results[0].Result {
		t.Fatal("the alternate image could not be selected from the source drawer", node.Asset)
	}
	reopened.editor.Undo()
	if node.Asset != results[1].Result {
		t.Fatal("switching versions was not reversible")
	}
}

func TestGenerationRequestTargetsOtherCanvasWithoutTouchingUI(t *testing.T) {
	a := testDesktop()
	e2 := fixture()
	e2.Project.ID = "other"
	for i := range e2.Project.Graph.Nodes {
		e2.Project.Graph.Nodes[i].ProjectID = "other"
	}
	e2.Assets["reference"] = Asset{ID: "reference", ProjectID: "other", NodeID: "1", Width: 100, Height: 100}
	e2.Node("1").Asset = "reference"
	a.editors["other"] = e2
	a.prompt = "面板里的提示词"
	a.draftKey = "draft"
	a.draftSelection = []string{"0"}
	a.editor.Selection["0"] = true
	runs, err := a.prepareGeneration(generationRequest{ProjectID: "other", Prompt: "远程发起", Width: 800, Height: 600, Count: 2, References: []string{"1"}, Slots: []string{"0"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || len(e2.Project.Graph.Nodes) != 5 || len(e2.Project.Graph.Edges) != 4 {
		t.Fatal("the request did not build result nodes and links on the target canvas", runs)
	}
	for _, r := range runs {
		if r.ProjectID != "other" || e2.Node(r.NodeID) == nil || !a.running[r.ID] {
			t.Fatal("run not queued for the target canvas", r)
		}
	}
	if len(e2.Selection) != 0 {
		t.Fatal("the target canvas selection was changed")
	}
	if !a.editor.Selection["0"] || a.prompt != "面板里的提示词" || a.draftKey != "draft" {
		t.Fatal("the current canvas UI state changed", a.editor.Selection, a.prompt)
	}
	if _, err := a.prepareGeneration(generationRequest{ProjectID: "missing", Prompt: "x"}); err == nil {
		t.Fatal("unknown canvas must fail")
	}
	if runs, err := a.prepareGeneration(generationRequest{ProjectID: "other", Prompt: " ", Slots: []string{"0"}}); err == nil || runs != nil {
		t.Fatal("empty prompt must fail")
	}
	// The empty slot on the other canvas fills in place.
	e2.Node("0").Config = Config{}
	runs, err = a.prepareGeneration(generationRequest{ProjectID: "other", Prompt: "占位补图", Width: 512, Height: 512, Count: 1, Slots: []string{"0"}})
	if err != nil || len(runs) != 1 || runs[0].NodeID != "0" || len(e2.Project.Graph.Nodes) != 5 {
		t.Fatal("slot fill on another canvas failed", runs, err)
	}
}

func TestGenerationWithMixedSelectionLinksOnlyImageReferences(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.Assets["reference"] = Asset{ID: "reference", ProjectID: e.Project.ID, NodeID: "1", Width: 100, Height: 100}
	e.Node("1").Asset = "reference"
	e.Selection["0"], e.Selection["1"] = true, true
	a.prompt, a.count = "参考已有图", 2
	runs := a.prepareCanvasGeneration()
	if len(runs) != 2 || len(e.Project.Graph.Nodes) != 5 || len(e.Project.Graph.Edges) != 4 || e.Node("0").Asset != "" {
		t.Fatal("mixed selection created the wrong set of targets", runs)
	}
	for i, run := range runs {
		edge := e.Project.Graph.Edges[2+i]
		if len(run.Sources) != 1 || run.Sources[0].ID != "reference" || edge.Source != "1" || edge.Target != run.NodeID {
			t.Fatal("a blank slot was treated as an image reference", run, edge)
		}
	}
}
