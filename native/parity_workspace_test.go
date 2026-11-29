package main

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const canvasSelector = "label:图片画布"
const textSelector = "label:编辑画布文字"

func desktopFixture(t *testing.T, view ui.View, width, height float32, reduced bool) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, view, nil).Node()
	}, nsgotest.Size(core.Points(width), core.Points(height)), nsgotest.Environment(core.Environment{
		OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: reduced,
	}))
	app.Advance(220 * time.Millisecond)
	return app
}

func TestNSGoCanvasTextWritesInPlaceAndReloads(t *testing.T) {
	a := testDesktop()
	a.createCanvas()
	e := a.editor
	app := desktopFixture(t, a.view, 1440, 900, false)
	canvas := app.Find(canvasSelector).Bounds()
	at := core.Point{X: canvas.Size.Width/2 - 8, Y: canvas.Size.Height/2 - 8}
	app.Press("label:文字工具")
	if !a.textPlacing {
		t.Fatal("text button did not arm the canvas")
	}
	app.PressAt(canvasSelector, at)
	app.Advance(20 * time.Millisecond)
	if a.textEdit == nil {
		t.Fatalf("canvas click did not start text edit: placing=%t at=%v", a.textPlacing, a.pointer)
	}
	field := app.Find(textSelector)
	oneLine := field.Bounds()
	if !field.Focused || math.Abs(float64(oneLine.Origin.X-canvas.Origin.X-at.X)) > 1 ||
		math.Abs(float64(oneLine.Origin.Y-canvas.Origin.Y-at.Y)) > 1 || oneLine.Size.Height >= 64 || oneLine.Size.Width >= 160 {
		t.Fatal("new text editor did not focus in place", oneLine, field.Focused)
	}
	app.Type(textSelector, "初版说明")
	app.Key("enter")
	app.Type(textSelector, "第二行")
	multiline := app.Find(textSelector).Bounds()
	if multiline.Origin != oneLine.Origin || multiline.Size.Height <= oneLine.Size.Height {
		t.Fatal("multiline editor did not grow in place", oneLine, multiline)
	}
	app.PressAt(canvasSelector, core.Point{X: 390, Y: 254})
	if len(e.Project.Graph.Nodes) != 1 || len(e.selectedImages()) != 0 {
		t.Fatal("text was inserted as an image")
	}
	node := e.Project.Graph.Nodes[0]
	if node.Config.Text != "初版说明\n第二行" || node.TextSize.Y < 50 || a.prompt != "" {
		t.Fatal("text, dimensions or the image prompt was lost", node, a.prompt)
	}
	app.HoverAt(canvasSelector, core.Point{X: 115, Y: 119})
	app.RightClick(canvasSelector)
	app.ChoosePopup("编辑文字")
	app.Advance(20 * time.Millisecond)
	app.Clear(textSelector)
	app.Type(textSelector, "修订后的文字")
	app.Key("mod+enter")
	if e.Node(node.ID).Config.Text != "修订后的文字" {
		t.Fatalf("shortcut did not save the edit: draft=%+v text=%q", a.textEdit, e.Node(node.ID).Config.Text)
	}
	app.HoverAt(canvasSelector, core.Point{X: 115, Y: 119})
	app.RightClick(canvasSelector)
	app.ChoosePopup("编辑文字")
	app.Advance(20 * time.Millisecond)
	app.Clear(textSelector)
	app.Type(textSelector, "Esc 保存")
	app.Key("escape")
	if a.textEdit != nil || len(e.Project.Graph.Nodes) != 1 || e.Node(node.ID).Config.Text != "Esc 保存" {
		t.Fatal("Escape did not save the text draft")
	}
	app.Key("mod+z")
	if e.Node(node.ID).Config.Text != "修订后的文字" {
		t.Fatal("undo did not restore the text before Escape")
	}
	app.Key("mod+z")
	if e.Node(node.ID).Config.Text != node.Config.Text {
		t.Fatal("undo lost the initial text")
	}
	app.Key("mod+shift+z")
	app.Key("mod+shift+z")
	e.Selection[node.ID] = true
	a.moveSelectionToTrash()
	if e.Node(node.ID) != nil || len(e.Trash) != 1 {
		t.Fatal("text did not reach trash")
	}
	e.Restore(e.Trash[0].ID)
	s := testStore(t)
	e.Project.Graph.View = e.View
	if err := s.SaveWithOperations(e.Project, e.Trash, e.Events); err != nil {
		t.Fatal(err)
	}
	reopened, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	layer := reopened.editor.Node(node.ID)
	if layer == nil || layer.Kind != textNodeKind || layer.Config.Text != "Esc 保存" ||
		!strings.Contains(reopened.editor.Events[0].Text, "文字") {
		t.Fatal("text and its history did not survive reload", layer)
	}
}

func TestNSGoTextAtCanvasEdgeKeepsWorldPosition(t *testing.T) {
	a := testDesktop()
	a.createCanvas()
	e := a.editor
	e.View.Zoom = .7
	app := desktopFixture(t, a.view, 1000, 680, true)
	canvas := app.Find(canvasSelector).Bounds()
	app.PressAt(canvasSelector, core.Point{X: 75, Y: 55})
	app.Key("t")
	x, y := canvas.Size.Width-20, canvas.Size.Height-105
	at := e.World(Point{float64(x), float64(y)})
	app.PressAt(canvasSelector, core.Point{X: x, Y: y})
	app.Advance(20 * time.Millisecond)
	app.Type(textSelector, "画布边缘的文字")
	field := app.Find(textSelector)
	r := field.Bounds()
	if !field.Focused || r.Origin.X+r.Size.Width > canvas.Origin.X+canvas.Size.Width+1 {
		t.Fatal("inline editor was clipped at the canvas edge", r, canvas)
	}
	app.Key("mod+enter")
	if len(e.Project.Graph.Nodes) != 1 || e.Project.Graph.Nodes[0].Position != at || e.View.Zoom != .7 {
		t.Fatal("revealing text changed its world position or the zoom")
	}
}

func TestNSGoSearchFocusFilterClearAndEscape(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		reduced bool
	}{{"animated", false}, {"reduced", true}} {
		t.Run(scenario.name, func(t *testing.T) {
			a := testDesktop()
			a.rail.Width = 248
			app := desktopFixture(t, a.view, 1000, 680, scenario.reduced)
			const search = "label:搜索画布"
			if r := app.Find(search).Bounds(); r.Size.Width > 31 {
				t.Fatal("closed search must only occupy one icon", r)
			}
			app.Press(search)
			app.Advance(180 * time.Millisecond)
			if !app.Find(search).Focused {
				t.Fatalf("opening search did not focus input: open=%t hadFocus=%t width=%.0f inputValid=%t matches=%d",
					a.canvasSearch.open, a.canvasSearch.hadFocus, a.rail.expandedWidth(), a.canvasSearch.input.Valid(), len(app.Query(search)))
			}
			app.Type(search, "找不到的画布")
			if a.canvasQuery != "找不到的画布" || len(a.filteredCanvases()) != 0 {
				t.Fatal("search did not filter", a.canvasQuery)
			}
			app.Key("escape")
			app.Advance(180 * time.Millisecond)
			if a.canvasSearch.open || a.canvasQuery == "" {
				t.Fatal("Escape lost a filter or failed to close search")
			}
			app.Find("label:搜索画布已筛选")
			app.Press(search)
			app.Advance(180 * time.Millisecond)
			if !app.Find(search).Focused {
				t.Fatal("reopening search did not return focus")
			}
			app.Press("label:清除搜索画布")
			if a.canvasQuery != "" || len(a.filteredCanvases()) != 1 {
				t.Fatal("clear did not restore results")
			}
			app.Press("label:打开画布：" + a.editor.Project.Name)
			app.Advance(200 * time.Millisecond)
			if a.canvasSearch.open {
				t.Fatal("empty unfocused search must collapse")
			}
		})
	}
}

func TestNSGoSettingsContentFitsAndScrolls(t *testing.T) {
	a := testDesktop()
	app := desktopFixture(t, a.settingsView, 640, 480, false)
	for _, width := range []core.Points{640, 850, 1440, 1800} {
		app.Resize(width, 480)
		r := app.Find("label:设置正文").Bounds()
		paneWidth := width - core.Points(settingsSidebarWidth) - canvasInset
		wantWidth := min(680, paneWidth-2*core.Points(pageInset))
		wantX := core.Points(settingsSidebarWidth) + (paneWidth-wantWidth)/2
		if math.Abs(float64(r.Origin.X-wantX)) > 2 || math.Abs(float64(r.Size.Width-wantWidth)) > 1 {
			t.Fatalf("settings content at %d is %v, want x=%v and w=%v", int(width), r, wantX, wantWidth)
		}
	}
	app.Resize(640, 480)
	app.Press("label:设置：快捷键")
	app.Advance(220 * time.Millisecond)
	app.Find("text:画布操作")
	app.Find("text:手势")
	app.Press("label:设置：通用")
	app.Advance(220 * time.Millisecond)
	app.Find("label:选择主题")
}

func TestNSGoWorkspacePickerSupportsKeyboard(t *testing.T) {
	a := testDesktop()
	app := desktopFixture(t, a.view, 1000, 680, false)
	const sort = "label:画布排序"
	app.Focus(sort)
	app.Key("down")
	app.Find("label:名称 A–Z")
	app.Key("end")
	app.Key("enter")
	if a.canvasSort != 2 || !app.Find(sort).Focused || len(app.Query("label:名称 A–Z")) != 0 {
		t.Fatal("keyboard selection did not apply and close the canvas sort popup", a.canvasSort)
	}
	app.Key("up")
	app.Find("label:最近创建")
	app.Key("home")
	app.Key("escape")
	if a.canvasSort != 2 || len(app.Query("label:最近创建")) != 0 {
		t.Fatal("Escape changed the selected sort order", a.canvasSort)
	}
}

func TestNSGoThemeGroupUsesArrowKeys(t *testing.T) {
	a := testDesktop()
	app := desktopFixture(t, a.settingsView, 850, 704, true)
	app.Focus("label:跟随系统")
	app.Key("right")
	app.Advance(20 * time.Millisecond)
	if a.appearance != "light" || !app.Find("label:浅色模式").Focused {
		t.Fatal("Right did not move focus and select the next theme", a.appearance)
	}
	app.Key("end")
	app.Advance(20 * time.Millisecond)
	if a.appearance != "dark" || !app.Find("label:深色模式").Focused {
		t.Fatal("End did not select the last theme", a.appearance)
	}
	app.Key("right")
	app.Advance(20 * time.Millisecond)
	if a.appearance != "" || !app.Find("label:跟随系统").Focused {
		t.Fatal("Right did not wrap to the first theme", a.appearance)
	}
}

func TestNSGoCanvasWheelDragAndUndo(t *testing.T) {
	a := testDesktop()
	e := a.editor
	e.View = Viewport{Zoom: 1}
	e.Node("0").Position = Point{X: 570, Y: 405}
	e.Node("1").Position = Point{X: 40, Y: 40}
	e.Node("2").Position = Point{X: 300, Y: 40}
	app := desktopFixture(t, a.view, 1440, 900, true)
	canvas := app.Find(canvasSelector).Bounds()
	center := core.Point{X: canvas.Size.Width / 2, Y: canvas.Size.Height / 2}
	oldNode := *e.Node("0")
	app.PressDown(canvasSelector)
	if a.gesture != "drag" || !e.Selection[oldNode.ID] {
		t.Fatal("center press did not select the image for drag", a.gesture, e.Selection, a.pointer)
	}
	app.HoverAt(canvasSelector, core.Point{X: center.X + 46, Y: center.Y + 27})
	app.PressUp(canvasSelector)
	want := Point{X: oldNode.Position.X + 46, Y: oldNode.Position.Y + 27}
	if e.Node(oldNode.ID).Position != want || len(e.undo) != 1 || a.gesture != "" {
		t.Fatal("drag did not move just the selected image in one operation", e.Node(oldNode.ID).Position, len(e.undo), a.gesture)
	}
	app.Key("mod+z")
	if *e.Node(oldNode.ID) != oldNode {
		t.Fatal("undo did not restore the previous image metadata and position")
	}
	pt := Point{float64(center.X), float64(center.Y)}
	anchor := e.World(pt)
	app.Wheel(canvasSelector, core.Point{Y: 120}, core.Modifiers{})
	wantZoom := math.Pow(1.06, canvasWheelNotches(120, false))
	if math.Abs(e.View.Zoom-wantZoom) > .001 || math.Hypot(e.World(pt).X-anchor.X, e.World(pt).Y-anchor.Y) > .02 {
		t.Fatal("wheel zoom moved the canvas point under the pointer", e.View, pt, anchor)
	}
	app.Wheel(canvasSelector, core.Point{Y: -120}, core.Modifiers{})
	if math.Abs(e.View.Zoom-1) > .001 {
		t.Fatal("equal wheel travel did not return to the original zoom", e.View)
	}
	app.Pinch(canvasSelector, 1, 1.07, 1.18)
	if math.Abs(e.View.Zoom-1.18) > .001 || math.Hypot(e.World(pt).X-anchor.X, e.World(pt).Y-anchor.Y) > .02 {
		t.Fatal("pinch did not apply the cumulative scale around the pointer", e.View, pt, anchor)
	}
	app.Press("label:放大画布")
	if a.gesture != "" || !e.Selection[oldNode.ID] {
		t.Fatal("zoom button activated canvas selection", e.Selection, a.gesture)
	}
	app.Press("label:锁定画布布局")
	app.Find("label:解锁画布布局")
	if !e.Project.LayoutLocked {
		t.Fatal("lock action did not update canvas state")
	}
	app.Press("label:解锁画布布局")
	if e.Project.LayoutLocked {
		t.Fatal("unlock action did not reach canvas state")
	}
}

func TestNSGoPicturePanelHeaderAlignmentAndDrag(t *testing.T) {
	a := testDesktop()
	a.panel = panelPlacement{X: 72, Y: 80, Open: true, Placed: true}
	app := desktopFixture(t, a.view, 1000, 680, false)
	const handle = "label:拖动图片设置"
	checkHeader := func(collapse string) {
		t.Helper()
		header := app.Find(handle).Bounds()
		title := app.Find(`text:"图片"`).Bounds()
		if title.Size.Height >= header.Size.Height {
			t.Fatal("picture title stretched to the full drag area", title, header)
		}
		midY := header.Origin.Y + header.Size.Height/2
		for _, bounds := range []core.Bounds{title, app.Find(collapse).Bounds(), app.Find("label:关闭图片设置").Bounds()} {
			if math.Abs(float64(bounds.Origin.Y+bounds.Size.Height/2-midY)) > .5 {
				t.Fatal("picture panel controls are off the header centerline", bounds, header)
			}
		}
	}
	checkHeader("label:收起图片设置")
	app.Press("label:收起图片设置")
	app.Advance(220 * time.Millisecond)
	checkHeader("label:展开图片设置")
	if !a.panel.Collapsed || app.Find("label:悬浮图片设置").Bounds().Size.Height != imagePanelHeaderHeight {
		t.Fatal("collapsing did not leave just the header", a.panel)
	}
	app.PressDown(handle)
	h := app.Find(handle).Bounds().Size
	app.HoverAt(handle, core.Point{X: h.Width/2 - 64, Y: h.Height / 2})
	app.PressUp(handle)
	if a.panelDragging || a.panel.DockX != "left" || a.panel.X != 12 || a.panel.Y != 80 {
		t.Fatal("dragging the collapsed header did not snap to the left edge", a.panel)
	}
	app.Press("label:展开图片设置")
	app.Advance(220 * time.Millisecond)
	checkHeader("label:收起图片设置")
	app.Press("label:关闭图片设置")
	if a.panel.Open || a.panelDragging {
		t.Fatal("closing the panel left it open or dragging", a.panel)
	}
}

func TestNSGoPictureTimelineSelectionAndLayoutReturn(t *testing.T) {
	a := testDesktop()
	e := a.editor
	for i, sample := range []struct {
		name string
		ago  int
	}{{"今天的图片", 0}, {"近期的图片", 3}, {"更早的图片", 9}} {
		n := &e.Project.Graph.Nodes[i]
		n.Asset = n.ID
		e.Assets[n.Asset] = Asset{ID: n.Asset, ProjectID: e.Project.ID, NodeID: n.ID,
			Name: sample.name + ".png", CreatedAt: time.Now().AddDate(0, 0, -sample.ago).UTC().Format(time.RFC3339Nano), Width: 800, Height: 500}
	}
	app := desktopFixture(t, a.view, 1440, 900, false)
	app.Press("label:" + allPictures)
	app.Advance(220 * time.Millisecond)
	app.Press("label:全部图片布局")
	app.Press("label:时间线")
	app.Advance(220 * time.Millisecond)
	for _, title := range []string{"今天", "近 7 天", "更早"} {
		if !slices.ContainsFunc(app.Query("text:"+title), func(view *nsgotest.View) bool { return view.Text == title }) {
			t.Fatal("missing timeline heading", title)
		}
	}
	app.Press("label:选择图片：今天的图片")
	if a.previewOpen {
		t.Fatal("timeline selection opened preview without Space")
	}
	app.Key("space")
	if !a.previewOpen || a.previewAsset.ID != e.Project.Graph.Nodes[0].Asset {
		t.Fatal("Space did not preview the selected original")
	}
	app.Key("escape")
	app.Press("label:全部图片布局")
	app.Press("label:齐边拼排")
	app.Advance(220 * time.Millisecond)
	if a.previewOpen || a.overview.selected == "" || a.overview.layout == pictureTimeline {
		t.Fatal("layout switch lost the selected image or preview ownership")
	}
}

func TestNSGoOperationHistoryRetainsOlderRecords(t *testing.T) {
	s := testStore(t)
	project := Project{ID: "legacy", Name: "旧版记录"}
	old := time.Now().AddDate(0, 0, -1).UTC().Format(time.RFC3339Nano)
	now := timestamp()
	events := []Operation{
		{ID: "move", ProjectID: project.ID, Action: "move", Text: "移动了 1 张图片", At: old, UpdatedAt: old},
		{ID: "create", ProjectID: project.ID, Action: "create", Text: "新建了 1 张图片", At: now, UpdatedAt: now},
	}
	if err := s.SaveWithOperations(project, nil, events); err != nil {
		t.Fatal(err)
	}
	a, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	app := desktopFixture(t, a.view, 1440, 900, false)
	app.Press("label:打开操作历史")
	app.Advance(220 * time.Millisecond)
	for _, caption := range []string{"今天", "昨天", "移动了 1 张图片", "新建了 1 张图片"} {
		app.Find("text:" + caption)
	}
	if got := summaryEvents(a.editor.Events); len(got) != 1 || got[0].Action != "create" {
		t.Fatal("legacy move entered the summary again", got)
	}
	app.Press("label:关闭当前侧栏页面")
	app.Advance(220 * time.Millisecond)
	if len(app.Query("text:移动了 1 张图片")) != 0 || a.dock.active != "" {
		t.Fatal("closing history retained controls or content")
	}
}

func TestNSGoGenerationFeedbackPlaysAndStops(t *testing.T) {
	a := testDesktop()
	a.editor.Selection["0"] = true
	var surface *ui.Surface
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, a.view, nil)
		return surface.Node()
	}, nsgotest.Size(1440, 900), nsgotest.Environment(env))
	change := func(fn func()) { surface.Update(fn); app.Advance(25 * time.Millisecond) }
	change(func() {
		a.prompt, a.count = "等候状态", 1
		a.prepareCanvasGeneration()
	})
	app.Find("label:等待生成")
	run := &a.runs[0]
	change(func() { run.Status = "running"; a.runRevision++ })
	app.Find("label:正在生成")
	paint := func() *nsgotest.View {
		for _, child := range app.Find(canvasSelector).Children {
			if child.Drawing != nil {
				return child
			}
		}
		t.Fatal("canvas did not emit draw commands")
		return nil
	}
	before := slices.Clone(paint().Ops)
	app.Advance(120 * time.Millisecond)
	if reflect.DeepEqual(before, paint().Ops) {
		t.Fatal("generation feedback stayed still while running")
	}
	env.ReduceMotion = true
	app.SetEnvironment(env)
	app.Advance(240 * time.Millisecond)
	before = slices.Clone(paint().Ops)
	app.Advance(400 * time.Millisecond)
	if !reflect.DeepEqual(before, paint().Ops) {
		t.Fatal("reduced motion continued to animate generation")
	}
	change(func() {
		run.Status = "failed"
		delete(a.running, run.ID)
		a.runRevision++
	})
	app.Find("label:生成未完成")
	if a.selectionGeneration().pending || len(app.Query("label:正在生成")) != 0 {
		t.Fatal("failed generation kept its running indicator or blocked retry")
	}
}
