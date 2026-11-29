package main

import (
	"testing"
	"time"
)

func TestNSGoOperationHistoryLocatesNote(t *testing.T) {
	a, _ := newCanvasNoteResizeFixture()
	e := a.editor
	n := newNoteNode(e.Project.ID, Point{2000, 3600}, "butter")
	n.Config.Text = "记录"
	if err := e.Add([]Node{n}, nil); err != nil {
		t.Fatal(err)
	}
	n.Config.Text = "新正文"
	if err := e.Edit(n); err != nil {
		t.Fatal(err)
	}
	a.changeCanvasNoteColor(e.Node(n.ID), "mint")
	e.Undo()
	e.Redo()
	n = *e.Node(n.ID)
	n.NoteSize = Point{250, 230}
	if err := e.Edit(n); err != nil {
		t.Fatal(err)
	}
	want := []struct{ action, text string }{
		{"create", "新建了 1 张便签"}, {"edit-note", "编辑了便签"}, {"note-color", "修改了便签颜色"},
		{"undo", "撤销：修改了便签颜色"}, {"redo", "重做：修改了便签颜色"},
	}
	if len(e.Events) != len(want) {
		t.Fatalf("history has %d records, want %d", len(e.Events), len(want))
	}
	for i, event := range e.Events {
		if event.Action != want[i].action || event.Text != want[i].text || len(event.Nodes) != 1 || event.Nodes[0] != n.ID {
			t.Fatalf("history event %d = %+v, want %+v for note %s", i, event, want[i], n.ID)
		}
		targets := e.operationTargets(event)
		if len(targets) != 1 || targets[0].kind != "便签" || targets[0].name != n.Name {
			t.Fatalf("history did not resolve the note by ID: %+v", targets)
		}
	}
	clear(e.Selection)
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:打开操作历史")
	app.Advance(220 * time.Millisecond)
	app.Press("label:定位：修改了便签颜色")
	center := e.World(Point{a.canvasW / 2, a.canvasH / 2})
	if a.left != "画布" || len(e.Selection) != 1 || !e.Selection[n.ID] || !nodeRect(n, e.Assets).Contains(center) {
		t.Fatalf("history did not select and locate the note in the canvas: %v, %v", e.Selection, center)
	}
	e.Delete()
	if targets := e.operationTargets(e.Events[0]); len(targets) != 1 || targets[0].kind != "便签" || targets[0].trashID == "" {
		t.Fatalf("deleted note did not resolve to its recycle bin entry: %+v", targets)
	}
}
