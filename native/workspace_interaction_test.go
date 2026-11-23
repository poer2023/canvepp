package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestNSGoSidebarKeepsScrollAfterFolding(t *testing.T) {
	a := testDesktop()
	for i := 0; i < 60; i++ {
		id := fmt.Sprintf("workspace-%02d", i)
		a.order = append(a.order, id)
		a.editors[id] = newEditor(Project{ID: id, Name: id}, nil, nil)
	}
	app := desktopFixture(t, a.view, 1000, 680, false)
	const directory = "id:画布目录滚动区"
	app.ScrollTo(directory, core.Point{Y: 720})
	app.Advance(100 * time.Millisecond)
	y := app.Find(directory).Offset.Y
	if y <= 0 {
		t.Fatal("fixture could not scroll the canvas directory")
	}
	app.Press("label:折叠侧栏")
	app.Advance(foldDuration + 20*time.Millisecond)
	app.Press("label:展开侧栏")
	app.Advance(foldDuration + 20*time.Millisecond)
	if got := app.Find(directory).Offset.Y; got != y {
		t.Fatalf("folding the sidebar changed the offset from %v to %v", y, got)
	}
}

func TestNSGoOperationHistoryKeepsScrollAcrossTabs(t *testing.T) {
	a := testDesktop()
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("workspace-op-%02d", i)
		a.editor.Events = append(a.editor.Events, Operation{ID: id, Text: id, Nodes: []string{"0"}, At: timestamp()})
	}
	a.openDock(dockHistory)
	a.openDock(dockOperations)
	app := desktopFixture(t, a.view, 1200, 720, false)
	const history = "id:操作历史滚动区"
	app.ScrollTo(history, core.Point{Y: 520})
	app.Advance(100 * time.Millisecond)
	const row = "label:定位：workspace-op-36"
	viewport := app.Find(history).Bounds()
	y := app.Find(row).Bounds().Origin.Y
	if y < viewport.Origin.Y || y >= viewport.Origin.Y+viewport.Size.Height {
		t.Fatal("fixture did not scroll the chosen operation into view")
	}
	app.Press("label:侧栏：图片历史")
	app.Advance(paneDuration + 20*time.Millisecond)
	a.editor.Events = append(a.editor.Events, Operation{ID: "new", Text: "新增操作", At: timestamp()})
	app.Press("label:侧栏：操作历史")
	app.Advance(paneDuration + 20*time.Millisecond)
	if got := app.Find(row).Bounds().Origin.Y; got != y {
		t.Fatalf("switching dock tabs with a new record moved the visible operation from %v to %v", y, got)
	}
}

func TestNSGoLogRowShowsTargetPicker(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.Node("0").Name = "第一张图"
	e.Node("1").Name = "第二张图"
	e.Events = []Operation{{ID: "bulk", Text: "移动两张图", Nodes: []string{"0", "1"}, At: timestamp()}}
	a.openDock(dockOperations)
	app := desktopFixture(t, a.view, 1200, 720, true)
	app.Press("label:定位：移动两张图")
	app.Find("label:定位图片：第一张图")
	app.Press("label:定位图片：第二张图")
	if len(e.Selection) != 1 || !e.Selection["1"] || len(app.Query("label:定位图片：第二张图")) != 0 || a.dock.active != dockOperations {
		t.Fatal("selecting a target did not close the picker and locate the image in the current canvas")
	}
}

func TestNSGoTrashGridShowsAndCancelsConfirmation(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.Selection["0"] = true
	e.Delete()
	a.openWorkspace("回收站")
	entries := a.visibleLibraryItems()
	if len(entries) != 1 {
		t.Fatal("fixture did not move one image to the recycle bin")
	}
	const cancel = "label:取消"
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:永久删除图片：" + entries[0].name)
	if !a.purgeOpen {
		t.Fatal("click did not retain the confirmation state")
	}
	app.Find(cancel)
	app.Key("escape")
	if a.purgeOpen || len(app.Query(cancel)) != 0 || len(e.Trash) != 1 {
		t.Fatalf("Escape did not cancel confirmation safely: open=%t entries=%d", a.purgeOpen, len(e.Trash))
	}
}

func TestNSGoHistoryLocatesOffscreenTrashCard(t *testing.T) {
	a := testDesktop()
	e := a.editor
	var pictures []Node
	for i := range 45 {
		id := fmt.Sprintf("trash-%02d", i)
		pictures = append(pictures, Node{ID: id, ProjectID: e.Project.ID, Name: id})
		e.Selection[id] = true
	}
	e.Add(pictures, nil)
	e.Delete()
	a.openWorkspace("回收站")
	entries := a.visibleLibraryItems()
	if len(entries) != len(pictures) {
		t.Fatalf("fixture moved %d items, want %d", len(entries), len(pictures))
	}
	target := entries[len(entries)-1]
	e.Events = []Operation{{ID: "locate-trash", Text: "定位已删除的图片", Nodes: []string{target.trash.Node.ID}, At: timestamp()}}
	a.openDock(dockOperations)
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:定位：定位已删除的图片")
	app.Advance(100 * time.Millisecond)
	if a.left != "回收站" || a.locatedTrashKey != target.key || a.trashView.scroll.Y <= 0 {
		t.Fatalf("locating history did not scroll to the deleted item: page=%q offset=%g", a.left, a.trashView.scroll.Y)
	}
	row := app.Find("label:恢复图片：" + target.name).Bounds()
	if row.Origin.Y < 110 || row.Origin.Y+row.Size.Height > 680 {
		t.Fatalf("target action is outside the visible trash viewport: %v", row)
	}
	const gallery = "id:画廊滚动区"
	app.ScrollTo(gallery, core.Point{Y: 290})
	want := app.Find(gallery).Offset
	app.Press("label:返回当前画布")
	app.Press("label:回收站")
	if got := app.Find(gallery).Offset; got != want {
		t.Fatalf("returning to trash scrolled back to the previous history target: got %v, want %v", got, want)
	}
}

func TestNSGoCanvasRowShowsMenuHintOnFocus(t *testing.T) {
	a := testDesktop()
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Focus("label:更多：" + a.editor.Project.Name)
	app.Advance(25 * time.Millisecond)
	if len(app.Query("text:更多操作")) == 0 {
		t.Fatal("focused canvas row menu did not show its command hint")
	}
}

func TestNSGoRailAndDockResizeWithoutCoveringCanvas(t *testing.T) {
	a := testDesktop()
	a.rail.Width = minSidebarWidth + 8
	a.openDock(dockHistory)
	app := desktopFixture(t, a.view, 1000, 680, true)
	const rail = "label:调整侧栏宽度"
	const dock = "label:调整右侧栏宽度"
	app.PressDown(rail)
	size := app.Find(rail).Bounds().Size
	for range 7 {
		app.HoverAt(rail, core.Point{X: size.Width/2 - 2, Y: size.Height / 2})
	}
	app.PressUp(rail)
	if a.railDragging || a.rail.Width != minSidebarWidth {
		t.Fatalf("rail drag did not stop at its minimum width: %+v dragging=%t", a.rail, a.railDragging)
	}
	app.Focus(dock)
	before := a.dock.width
	app.Key("right")
	if a.dock.width != before-16 {
		t.Fatalf("keyboard resized the dock from %v to %v, want %v", before, a.dock.width, before-16)
	}
	app.Key("left")
	if a.dock.width != before {
		t.Fatalf("opposite key did not put the dock back to %v", before)
	}
	left := app.Find(rail).Bounds()
	right := app.Find(dock).Bounds()
	canvas := app.Find(canvasSelector).Bounds()
	if canvas.Origin.X != left.Origin.X+left.Size.Width || canvas.Origin.X+canvas.Size.Width != right.Origin.X {
		t.Fatalf("splitters and canvas overlap or have a gap: %v %v %v", left, canvas, right)
	}
}
