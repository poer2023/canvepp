package main

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestInspectorInheritsInputPixels(t *testing.T) {
	a := drawerFixture()
	e := a.editor
	src := e.Assets["a"]
	src.Width, src.Height = 1536, 1024
	e.Assets[src.ID] = src
	e.selectNodes(false, "1")
	app := desktopFixture(t, a.view, 1000, 680, true)
	change := func(edit func()) {
		app.Post(func() {
			edit()
			a.notePreviewRedraw()
		})
		app.Settle()
	}
	check := func(width, height string) {
		t.Helper()
		if w, h := app.Find("label:宽度像素").Text, app.Find("label:高度像素").Text; w != width || h != height {
			t.Fatalf("pixel fields = %s × %s, want %s × %s", w, h, width, height)
		}
	}
	check("1536", "1024")
	app.Find("label:选择比例 · 3:2")
	app.Screenshot("linked-node-pixels")
	if board := a.companionBoard(e); board.Defaults.Width != 1536 || board.Defaults.Height != 1024 {
		t.Fatalf("phone default differs from desktop: %+v", board.Defaults)
	}
	change(func() {
		version := src
		version.ID, version.Width, version.Height = "portrait", 900, 1600
		e.Assets[version.ID] = version
		parent := *e.Node("0")
		parent.Asset = version.ID
		e.Edit(parent)
	})
	check("900", "1600")
	change(e.Undo)
	check("1536", "1024")
	app.Type("label:编辑提示词", "保留瓶身")
	edge := e.Project.Graph.Edges[0]
	change(func() { e.Do(command{Label: "断开连线", RemovedEdges: []Edge{edge}}) })
	check("1024", "1024")
	change(e.Undo)
	check("1536", "1024")
	var runs []NativeRun
	change(func() { runs = a.prepareCanvasGeneration() })
	if len(runs) != 1 || runs[0].Params.Size != "1536x1024" {
		t.Fatalf("generation did not use the displayed size: %+v", runs)
	}
	change(func() { e.selectNodes(false, "1") })
	app.Press("label:选择比例 · 3:2")
	app.Press("label:1:1")
	app.Clear("label:宽度像素")
	app.Type("label:宽度像素", "1024")
	check("1024", "1024")
	change(func() { e.selectNodes(false, "0") })
	check("1024", "1024")
	change(func() { e.selectNodes(false, "1") })
	check("1024", "1024")
	if board := a.companionBoard(e); board.Defaults.Width != 1024 || e.Node("1").Config.PixelMode != pixelsManual {
		t.Fatal("a saved manual size was replaced by the incoming image")
	}
}

func TestInspectorRatioPopoverDoesNotCoverItsTitleWithAHint(t *testing.T) {
	a := drawerFixture()
	n := a.editor.Node("1")
	n.Config.Text, n.Config.CreationStarted = "保留创作草稿", true
	n.Config.Params = Params{Size: "1920x1080", N: 4, Quality: "high"}
	app := desktopFixture(t, a.view, 1000, 680, false)
	const panel = "label:悬浮图片设置"
	const trigger = "label:选择比例 · 16:9"
	const popup = "label:画幅比例"
	before := app.Find(panel).Bounds()
	app.Press(trigger)
	app.Advance(200 * time.Millisecond)
	app.Find("text:画幅")
	if !app.Find("label:16:9").Focused {
		t.Fatal("the current ratio did not take focus when the chooser opened")
	}
	got := 0
	for _, label := range app.Texts() {
		if label == "16:9" {
			got++
		}
	}
	if got != 2 {
		t.Fatalf("want ratio text only on the trigger and choice, got %d instances", got)
	}
	if app.Find(panel).Bounds() != before || app.Find(popup).Bounds().Size.Width != 272 {
		t.Fatal("opening the ratio chooser changed the panel or chooser width")
	}
	anchorBox, popupBox := app.Find(trigger).Bounds(), app.Find(popup).Bounds()
	if popupBox.Origin.X+popupBox.Size.Width != anchorBox.Origin.X+anchorBox.Size.Width ||
		popupBox.Origin.Y != anchorBox.Origin.Y+anchorBox.Size.Height+4 {
		t.Fatalf("ratio chooser should have a 4 pt gap and align to the trailing edge, got %v beside %v", popupBox, anchorBox)
	}
	app.Key("left")
	if !app.Find("label:2:3").Focused {
		t.Fatal("Left did not move to the adjacent ratio option")
	}
	app.Key("up")
	app.Key("right")
	if !app.Find("label:4:3").Focused {
		t.Fatal("the ratio grid did not keep rows and columns reachable")
	}
	app.Key("enter")
	if a.ratioMenuOpen || a.height != 1440 || !app.Find("label:选择比例 · 4:3").Focused {
		t.Fatal("choosing a ratio did not close the chooser and return focus", a.ratioMenuOpen, a.height)
	}
	app.Key("down")
	app.Advance(20 * time.Millisecond)
	if !app.Find("label:4:3").Focused {
		t.Fatal("Down on the trigger should open the chooser on the current ratio")
	}
	app.Key("escape")
	if a.ratioMenuOpen || a.prompt != "保留创作草稿" || !app.Find("label:选择比例 · 4:3").Focused {
		t.Fatal("Escape lost the draft or did not return focus")
	}
	app.Press("label:选择比例 · 4:3")
	app.Press("label:选择比例 · 4:3")
	if a.ratioMenuOpen {
		t.Fatal("a second press on the open trigger should dismiss the chooser")
	}
}

func TestInspectorActionsAndDrawerFollowViewportWithoutMutatingDraft(t *testing.T) {
	a := drawerFixture()
	n := a.editor.Node("1")
	n.Config.Text, n.Config.CreationStarted = "保留创作草稿", true
	n.Config.Params = Params{Size: "1920x1080", N: 4, Quality: "high"}
	before := cloneGraph(a.editor.Project.Graph)
	app := desktopFixture(t, a.view, 1440, 900, false)
	const generate = "label:生成 4 张图片"
	const prompt = "label:编辑提示词"
	const actionWidth = "label:宽度像素"
	const actionHeight = "label:高度像素"
	width, height := app.Find(actionWidth).Bounds(), app.Find(actionHeight).Bounds()
	if math.Abs(float64(width.Size.Width-height.Size.Width)) > 1 || width.Size.Height != height.Size.Height || width.Origin.Y != height.Origin.Y {
		t.Fatalf("linked fields should line up at equal size, got %v and %v", width, height)
	}
	action := app.Find(generate).Bounds()
	for _, label := range []string{"label:下载当前图片", "label:放大当前图片", "label:移入回收站"} {
		r := app.Find(label).Bounds()
		if math.Abs(float64(r.Origin.Y+r.Size.Height/2-action.Origin.Y-action.Size.Height/2)) > 1 || r.Origin.X+r.Size.Width > action.Origin.X {
			t.Fatalf("%s is out of the action row, got %v with generate %v", label, r, action)
		}
	}
	app.Press("label:展开来源抽屉")
	app.Advance(250 * time.Millisecond)
	app.Press("label:开始新创作")
	app.Advance(250 * time.Millisecond)
	if app.Find(prompt).Text != "保留创作草稿" || !reflect.DeepEqual(before, a.editor.Project.Graph) {
		t.Fatal("switching source to creation mutated the draft")
	}
	app.Resize(1000, 360)
	app.Advance(250 * time.Millisecond)
	view := a.editor.View
	if got := app.Find(prompt).Bounds().Size.Height; got != creationPromptHeight {
		t.Fatalf("reducing the viewport shrank the prompt to %v pt", got)
	}
	const trigger = "label:选择比例 · 16:9"
	const popup = "label:画幅比例"
	// NSGo treats the multiline prompt as a scroll target itself.
	// The ratio control selects the surrounding form's scroll view.
	app.Scroll(trigger, 65)
	app.Press(trigger)
	app.Advance(200 * time.Millisecond)
	anchorBeforeScroll, popupBeforeScroll := app.Find(trigger).Bounds(), app.Find(popup).Bounds()
	if popupBeforeScroll.Origin.Y+popupBeforeScroll.Size.Height+4 != anchorBeforeScroll.Origin.Y {
		t.Fatalf("short viewport should flip the popup while keeping the gap, got %v beside %v", popupBeforeScroll, anchorBeforeScroll)
	}
	app.Scroll(trigger, 15)
	anchorAfterScroll, popupAfterScroll := app.Find(trigger).Bounds(), app.Find(popup).Bounds()
	if anchorBeforeScroll.Origin.Y-anchorAfterScroll.Origin.Y != 15 || popupBeforeScroll.Origin.Y-popupAfterScroll.Origin.Y != 15 {
		t.Fatal("ratio popover did not follow its scroll anchor", anchorBeforeScroll, anchorAfterScroll, popupBeforeScroll, popupAfterScroll)
	}
	app.Key("escape")
	app.Scroll(trigger, 250)
	app.Advance(250 * time.Millisecond)
	panel, after := app.Find("label:悬浮图片设置").Bounds(), app.Find(generate).Bounds()
	if after.Origin.Y < panel.Origin.Y+core.Points(imagePanelHeaderHeight) || after.Origin.Y+after.Size.Height > panel.Origin.Y+panel.Size.Height+1 {
		t.Fatalf("scrolled actions did not fit inside the panel: action %v, panel %v", after, panel)
	}
	if a.editor.View != view || !reflect.DeepEqual(before, a.editor.Project.Graph) {
		t.Fatal("scrolling or switching drawers affected the canvas")
	}
}

func TestInspectorNarrowPixelFieldsAndGenerationChoice(t *testing.T) {
	a := testDesktop()
	a.store = testStore(t)
	a.editor.Selection["0"] = true
	app := desktopFixture(t, a.view, 500, 680, true)
	const width = "label:宽度像素"
	const height = "label:高度像素"
	w, h := app.Find(width).Bounds(), app.Find(height).Bounds()
	title := app.Find("text:目标像素").Bounds()
	if app.Find("label:悬浮图片设置").Bounds().Size.Width != 226 ||
		w.Size.Width < 30 || h.Size.Width < 30 || w.Origin.Y != h.Origin.Y || w.Origin.Y < title.Origin.Y+title.Size.Height {
		t.Fatalf("226 pt panel must put both usable pixel fields below the label, got %v, %v, %v", title, w, h)
	}
	app.Press("label:选择比例 · 16:9")
	app.Press("label:自由像素")
	app.Clear(width)
	app.Type(width, "9")
	if app.Find(width).Text != "9" || a.editor.Node("0").Config.Params.Size != "1920x1080" {
		t.Fatal("partially written width should remain visible without replacing the saved dimensions")
	}
	app.Type(width, "60")
	app.Clear(height)
	app.Type(height, "768")
	app.Press("label:生成 3 张")
	if got := a.editor.Node("0").Config.Params; got.Size != "960x768" || got.N != 3 {
		t.Fatal("the independent dimensions and output count should be saved together", got)
	}
	const parallel = "label:多张图片并行生成"
	app.Press(parallel)
	app.Press("label:生成 1 张")
	if len(app.Query(parallel)) != 0 {
		t.Fatal("one image should hide the parallel switch")
	}
	app.Press("label:生成 3 张")
	reopened, err := newDesktop(a.store)
	if err != nil || !reopened.parallelGeneration || !a.parallelGeneration {
		t.Fatal("parallel mode did not survive a count change and reopening", err)
	}
	app.Press(parallel)
	reopened, err = newDesktop(a.store)
	if err != nil || reopened.parallelGeneration || a.parallelGeneration {
		t.Fatal("switching back to serial mode did not persist", err)
	}
}

func TestInspectorBottomDockRemainsAnchoredWhenFoldReverses(t *testing.T) {
	a := drawerFixture()
	a.panel = panelPlacement{DockX: "right", DockY: "bottom", Open: true, Placed: true}
	app := desktopFixture(t, a.view, 1440, 900, false)
	const panel = "label:悬浮图片设置"
	full := app.Find(panel).Bounds()
	app.Press("label:收起图片设置")
	app.Advance(foldDuration / 3)
	partial := app.Find(panel).Bounds()
	if partial.Size.Height >= full.Size.Height || partial.Size.Height <= imagePanelHeaderHeight ||
		partial.Origin.Y+partial.Size.Height != full.Origin.Y+full.Size.Height {
		t.Fatal("collapsing the bottom-docked panel should keep the bottom edge while animating", full, partial)
	}
	app.Press("label:展开图片设置")
	app.Advance(foldDuration / 3)
	reversed := app.Find(panel).Bounds()
	if reversed.Size.Height <= partial.Size.Height || reversed.Size.Height >= full.Size.Height ||
		reversed.Origin.Y+reversed.Size.Height != full.Origin.Y+full.Size.Height {
		t.Fatal("reopening mid-fold should animate back around the same bottom edge", partial, reversed, full)
	}
	app.Advance(foldDuration)
	if app.Find(panel).Bounds() != full || a.panel.DockX != "right" || a.panel.DockY != "bottom" {
		t.Fatal("reversing the fold changed the settled geometry or docking", a.panel)
	}
}
