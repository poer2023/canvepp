package main

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func TestLibrarySearchNamesAndReadings(t *testing.T) {
	for _, tc := range []struct {
		query, name string
		want        bool
	}{
		{"飞书文档", "文档 - 飞书", true}, {"文档 飞书", "飞书设计文档", true}, {"AI设计", "设计 - AI", true}, {"飞书 飞轮", "文档 - 飞书", false},
		{"wxds", "微信读书", true}, {"weixindushu", "微信读书", true}, {"weiXduS", "微信读书", true},
		{"ｗｘｄｓ Cover", "微信读书 Cover", true}, {"w", "微信读书", false}, {"w", "Web 稿件", true},
		{"ws", "微信读书", false}, {"xxx", "微信读书", false}, {"sb", "松 柏", false},
	} {
		if got := parseLibraryQuery(tc.query).matches(tc.name); got != tc.want {
			t.Errorf("%q in %q: got %t", tc.query, tc.name, got)
		}
	}
}

func drawerFixture() *desktop {
	a := testDesktop()
	e := a.editor
	assets := []Asset{
		{ID: "a", ProjectID: e.Project.ID, NodeID: "0", Source: "import", Name: "原图.png", Width: 1024, Height: 1024},
		{ID: "b", ProjectID: e.Project.ID, NodeID: "1", Source: "codex", Name: "夕阳.png", RunID: "r1", Parents: []string{"a"}, Width: 1024, Height: 1024},
		{ID: "c", ProjectID: e.Project.ID, NodeID: "2", Source: "codex", Name: "透明.png", RunID: "r2", Parents: []string{"a", "b"}, Width: 1024, Height: 1024},
	}
	for i, asset := range assets {
		e.Assets[asset.ID] = asset
		e.Project.Graph.Nodes[i].Asset = asset.ID
		e.Project.Graph.Nodes[i].Config = Config{Params: defaults()}
	}
	a.runs = []NativeRun{
		{ID: "r1", ProjectID: e.Project.ID, NodeID: "1", Prompt: "背景改成夕阳", Params: defaults(), Sources: []Asset{assets[0]}, Result: "b", Status: "succeeded", CreatedAt: "2026-11-06T00:00:00Z"},
		{ID: "r2", ProjectID: e.Project.ID, NodeID: "2", Prompt: "保留人物，透明背景", Params: defaults(), Sources: []Asset{assets[0], assets[1]}, Result: "c", Status: "succeeded", CreatedAt: "2026-11-06T01:00:00Z"},
	}
	e.Node("1").Config.Text = a.runs[0].Prompt
	e.Node("2").Config.Text = a.runs[1].Prompt
	e.Selection["1"] = true
	return a
}
func TestImageLineageUsesVersionsAndSurvivesMissingEdgesAndNodes(t *testing.T) {
	a := drawerFixture()
	e := a.editor
	e.Node("1").Config.Text = "下一步的可修改草稿"
	e.Project.Graph.Edges = nil
	r, ok := a.sourceRecord(e.Assets["b"])
	if !ok || r.Prompt != "背景改成夕阳" || !reflect.DeepEqual(r.Sources, []string{"a"}) {
		t.Fatal("source was inferred from editable config", r)
	}
	if children := a.subsequentRecords(e.Assets["a"]); !reflect.DeepEqual(children, []string{"r2", "r1"}) {
		t.Fatal("ordered multiple-parent history", children)
	}
	e.Selection = map[string]bool{"1": true, "2": true}
	e.Delete()
	if !slices.Contains(a.subsequentRecords(e.Assets["b"]), "r2") {
		t.Fatal("deletion erased provenance")
	}
	unknown := Asset{ID: "unknown", ProjectID: e.Project.ID, NodeID: "0", Source: "codex", RunID: "missing"}
	e.Assets[unknown.ID] = unknown
	e.Node("0").Config.Text = "不可作为历史的草稿"
	r, _ = a.sourceRecord(unknown)
	if r.Prompt != "" {
		t.Fatal("missing history was fabricated", r)
	}
	h := a.imageHistory()
	for i := 0; i < 100; i++ {
		e.Project.Revision++
		if a.imageHistory() != h {
			t.Fatal("moving a card rebuilt history")
		}
	}
}

func TestLegacyImageRecordsReadImmutableReferencesAndParameters(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	raw := `{"id":"legacy","projectId":"project","nodeId":"1","mode":"manual","status":"succeeded","inputSnapshot":{"prompt":"原始提示词","params":{"size":"2048x1024","n":2},"sourceAssetVersionIds":["b","a"]},"assetVersionIds":["c","d"]}`
	if _, err := s.DB.Exec("INSERT INTO runs VALUES(?,?,?)", "legacy", "project", raw); err != nil {
		t.Fatal(err)
	}
	records, err := s.ImageRecords()
	if err != nil || len(records) != 1 {
		t.Fatal(records, err)
	}
	r := records[0]
	if r.Prompt != "原始提示词" || r.Params.Size != "2048x1024" || r.Params.N != 2 || !reflect.DeepEqual(r.Sources, []string{"b", "a"}) || len(r.Results) != 2 {
		t.Fatal(r)
	}
}

func TestSelectionDraftSyncAvoidsPerFrameCopies(t *testing.T) {
	a := testDesktop()
	for i := 0; i < 500; i++ {
		n := newNode(a.editor.Project.ID, Point{})
		n.ID = fmt.Sprint(i)
		if i < len(a.editor.Project.Graph.Nodes) {
			a.editor.Project.Graph.Nodes[i] = n
		} else {
			a.editor.Project.Graph.Nodes = append(a.editor.Project.Graph.Nodes, n)
		}
		a.editor.Selection[n.ID] = true
	}
	a.editor.reindex()
	a.syncDraft()
	if allocs := testing.AllocsPerRun(100, a.syncDraft); allocs != 0 {
		t.Fatalf("unchanged selection allocated %v times", allocs)
	}
	delete(a.editor.Selection, "0")
	a.syncDraft()
	if len(a.draftSelection) != 499 {
		t.Fatal("selection change not reflected")
	}
	clear(a.editor.Selection)
	a.editor.Selection["1"] = true
	a.syncDraft()
	if a.prompt != a.editor.Node("1").Config.Text {
		t.Fatal("wrong selected prompt")
	}
}

func TestTrashToastCannotUndoAnotherEditOrCanvas(t *testing.T) {
	a := testDesktop()
	original := a.editor
	original.Selection["0"] = true
	a.moveSelectionToTrash()
	undoIndex := func() int {
		for i, n := range a.notices {
			if noticeCanUndo(n, a.editor) {
				return i
			}
		}
		return -1
	}
	if undoIndex() < 0 {
		t.Fatal("missing undo after delete")
	}
	a.editor = fixture()
	a.undoNotice(undoIndex())
	if original.Node("0") != nil {
		t.Fatal("undid a different canvas")
	}
	a.editor = original
	original.Undo()
	original.Redo()
	a.undoNotice(undoIndex())
	if original.Node("0") != nil {
		t.Fatal("stale toast undid a later command")
	}
}
