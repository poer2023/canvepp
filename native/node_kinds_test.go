package main

import (
	"slices"
	"testing"

	ui "canvepp/native/internal/nsview"
)

func TestNodeKindPredicates(t *testing.T) {
	for _, tc := range []struct {
		kind                         string
		image, text, note, holdsText bool
	}{
		{kind: imageNodeKind, image: true},
		{kind: textNodeKind, text: true, holdsText: true},
		{kind: noteNodeKind, note: true, holdsText: true},
		{kind: "generate", image: true},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			n := Node{Kind: tc.kind}
			if n.isImage() != tc.image || n.isText() != tc.text || n.isNote() != tc.note || n.holdsText() != tc.holdsText {
				t.Fatalf("incorrect predicates for %q", tc.kind)
			}
		})
	}
}

func TestImageSelectionAndCountExcludeNotes(t *testing.T) {
	e := fixture()
	e.Node("1").Kind = textNodeKind
	e.Node("2").Kind = noteNodeKind
	e.Selection["0"], e.Selection["1"], e.Selection["2"] = true, true, true
	if got := e.selectedImages(); len(got) != 1 || got[0].ID != "0" {
		t.Fatalf("selected images = %v, want only image 0", got)
	}
	if got := e.Project.imageNodeCount(); got != 1 {
		t.Fatalf("image count = %d, want 1", got)
	}
}

func TestCanvasGenerationExcludesNotes(t *testing.T) {
	for _, tc := range []struct {
		name, asset       string
		references, slots []string
	}{
		{name: "empty-slot", slots: []string{"0"}},
		{name: "reference", asset: "asset", references: []string{"0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testDesktop()
			e := a.editor
			n := e.Node("0")
			n.Kind, n.Asset = noteNodeKind, tc.asset
			e.Selection[n.ID] = true
			if tc.asset != "" {
				e.Assets[tc.asset] = Asset{ID: tc.asset, ProjectID: e.Project.ID, NodeID: n.ID, Width: 100, Height: 100}
			}
			a.prompt = "keep the note unchanged"
			before := cloneGraph(e.Project.Graph)
			if runs := a.prepareCanvasGeneration(); len(runs) != 0 {
				t.Fatalf("canvas generation queued %d runs for a note", len(runs))
			}
			req := generationRequest{ProjectID: e.Project.ID, Prompt: a.prompt, Width: 1024, Height: 1024, References: tc.references, Slots: tc.slots}
			if runs, err := a.prepareGeneration(req); err != nil || len(runs) != 0 {
				t.Fatalf("explicit generation queued %d runs for a note, error: %v", len(runs), err)
			}
			if len(a.runs) != 0 || !slices.Equal(e.Project.Graph.Nodes, before.Nodes) || !slices.Equal(e.Project.Graph.Edges, before.Edges) {
				t.Fatal("generation changed the canvas or its run list")
			}
		})
	}
}

func TestSelectingNoteDoesNotOpenImagePanel(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.View = Viewport{Zoom: 1}
	n := e.Node("0")
	n.Kind = noteNodeKind
	a.canvasInput(ui.InputEvent{Kind: ui.InputPointerDown, X: float32(n.Position.X + 10), Y: float32(n.Position.Y + 10)})
	if !e.Selection[n.ID] || a.panel.Open {
		t.Fatalf("note click selection = %v, image panel open = %t", e.Selection, a.panel.Open)
	}
	a.syncDraft()
	if a.panel.Open || len(a.draftSelection) != 0 {
		t.Fatalf("note draft selection = %v, image panel open = %t", a.draftSelection, a.panel.Open)
	}
}

func TestNoteOperationQuantities(t *testing.T) {
	for _, tc := range []struct {
		label string
		nodes []nodeDelta
		want  string
	}{
		{"新建", []nodeDelta{{After: &Node{ID: "note", Kind: noteNodeKind}}}, "新建了 1 张便签"},
		{"粘贴", []nodeDelta{{After: &Node{ID: "note", Kind: noteNodeKind}}, {After: &Node{ID: "image", Kind: imageNodeKind}}}, "粘贴了 2 项内容"},
		{"恢复", []nodeDelta{{After: &Node{ID: "note", Kind: noteNodeKind}}}, "恢复了 1 张便签"},
		{"删除", []nodeDelta{{Before: &Node{ID: "note", Kind: noteNodeKind}}}, "将 1 张便签移入回收站"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			e := fixture()
			e.recordCommand(command{Label: tc.label, Nodes: tc.nodes}, "")
			if len(e.Events) != 1 || e.Events[0].Text != tc.want {
				t.Fatalf("operation receipts = %v, want %q", e.Events, tc.want)
			}
		})
	}
}

func TestLegacyNodeKindsRemainImages(t *testing.T) {
	for _, kind := range []string{"generate", ""} {
		n := Node{Kind: kind}
		if !n.isImage() || n.isText() || n.isNote() {
			t.Fatalf("kind %q should be treated as an image", kind)
		}
	}
	e := newEditor(Project{ID: "p", Graph: Graph{Nodes: []Node{{ID: "a", Kind: "generate"}, {ID: "b", Kind: noteNodeKind}}}}, nil, nil)
	e.Selection["a"], e.Selection["b"] = true, true
	if got := e.selectedImages(); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("selectedImages = %v", got)
	}
	if e.Project.imageNodeCount() != 1 {
		t.Fatalf("imageNodeCount = %d", e.Project.imageNodeCount())
	}
}
