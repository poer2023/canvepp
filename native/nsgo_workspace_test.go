package main

import (
	"testing"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNSGoWorkspaceCreatesPlaceholder(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	a.createCanvas()
	a.saves = newSaveQueue(s, func(string, int, error) {})
	defer close(a.saves.wake)
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, a.view, nil).Node()
	}, nsgotest.Size(1150, 750))
	app.Press("role:button 新建图片")
	if len(a.editor.Project.Graph.Nodes) != 1 {
		t.Fatalf("placeholder count: %d", len(a.editor.Project.Graph.Nodes))
	}
	node := a.editor.Project.Graph.Nodes[0]
	if node.Asset != "" || node.ID == "" {
		t.Fatal("not an empty placeholder")
	}
	width := app.Find("label:宽度像素").Bounds()
	height := app.Find("label:高度像素").Bounds()
	if width.Size.Width < 25 || height.Size.Width < 25 || width.Origin.X+width.Size.Width >= height.Origin.X ||
		height.Origin.X+height.Size.Width > 1150 {
		t.Fatalf("pixel fields overflow the creation panel: %v %v", width, height)
	}
	app.Press("label:选择比例 · 1:1")
	app.Find("label:画幅比例")
	app.Press("label:4:3")
	app.Find("label:选择比例 · 4:3")
	if a.ratioMenuOpen || a.height != 768 {
		t.Fatal("ratio selection did not resize the draft and close the popup", a.width, a.height)
	}
	if err := a.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	projects, err := s.Projects()
	if err != nil || len(projects) != 1 || len(projects[0].Graph.Nodes) != 1 ||
		projects[0].Graph.Nodes[0].ID != node.ID {
		t.Fatalf("placeholder did not survive SQLite save: %v", err)
	}
}

func TestNSGoSettingsDataAndShortcuts(t *testing.T) {
	a := &desktop{appearance: "system"}
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, a.settingsView, nil).Node()
	}, nsgotest.Size(850, 704))
	app.Find("label:选择主题")
	app.Press("label:设置：数据")
	app.Find("text:备份与恢复")
	app.Find("label:导出备份")
	app.Press("label:设置：快捷键")
	app.Find("text:Adobe 快照")
	app.Find("text:画布操作")
}

func testDesktop() *desktop {
	e := fixture()
	return &desktop{editor: e, editors: map[string]*Editor{e.Project.ID: e}, order: []string{e.Project.ID}, left: "画布", count: 1, width: 1024, height: 1024, status: "已保存", running: map[string]bool{}, frameTimes: make([]int64, 2048)}
}
