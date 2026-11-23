package nsview

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPointerFocusDoesNotShowKeyboardHint(t *testing.T) {
	var option, next Handle
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			Column(c).Fill().Children(func() {
				ButtonBase(c.Key("option")).Label("Option").Size(120, 30).Bind(&option).OnClick(func() {})
				ButtonBase(c.Key("next")).Label("Next").Size(120, 30).Bind(&next).OnClick(func() {})
			})
		}, nil).Node()
	}, nsgotest.Size(300, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Press("label:Option")
	app.Advance(20 * time.Millisecond)
	if !option.element.Focused() || option.element.FocusVisible() {
		t.Fatalf("pointer focus focused=%t native=%t visible=%t", option.element.Focused(),
			app.Find("label:Option").Focused, option.element.FocusVisible())
	}
	app.Key("tab")
	app.Advance(20 * time.Millisecond)
	if !next.element.FocusVisible() || option.element.FocusVisible() {
		t.Fatal("tab should transfer visible keyboard focus")
	}
}

func TestMeasureTextKeepsExplicitLineBreaks(t *testing.T) {
	var oneLine, twoLines float32
	nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			_, oneLine = c.MeasureText(500, Span{Text: "第一行", Size: 15})
			_, twoLines = c.MeasureText(500, Span{Text: "第一行\n第二行", Size: 15})
		}, nil).Node()
	}, nsgotest.Size(600, 200))
	if oneLine <= 0 || twoLines != 2*oneLine {
		t.Fatalf("assistant text measurement lost an explicit line: one=%v two=%v", oneLine, twoLines)
	}
}

func TestVerticalScrollPreservesFormControlHeight(t *testing.T) {
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			Scroll(c).Label("Form").Size(200, 100).Children(func() {
				Box(c).FillWidth().Height(84).Label("Prompt")
				Box(c).FillWidth().Height(84).Label("Parameters")
			})
		}, nil).Node()
	}, nsgotest.Size(300, 200))
	if height := app.Find("label:Prompt").Bounds().Size.Height; height != 84 {
		t.Fatalf("a short viewport compressed the prompt to %v", height)
	}
	app.ScrollTo("label:Form", core.Point{Y: 68})
	if offset := app.Find("label:Form").Offset.Y; offset != 68 {
		t.Fatalf("the fixed-height form did not scroll to its end: %v", offset)
	}
}

func TestDialogBackdropDismissesWithoutActivatingWorkspace(t *testing.T) {
	var open bool
	var backgroundKeys, dismissed int
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			c.OnShortcut(Cmd, KeyComma, func() { backgroundKeys++ })
			Box(c).Fill().Label("Workspace").Children(func() {
				ButtonBase(c).Label("Open").Size(80, 32).OnClick(func() { open = true })
			})
			DialogBase(c, &open, func() { dismissed++ }, func(backdrop, panel Element) {
				backdrop.Background(RGBA(0, 0, 0, .3))
				panel.Size(120, 100).Label("Confirmation")
			})
		}, nil).Node()
	}, nsgotest.Size(360, 240), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Press("label:Open")
	app.PressAt("label:Workspace", core.Point{X: 180, Y: 120})
	if !open {
		t.Fatal("pressing inside the dialog dismissed it")
	}
	app.Key("cmd+,")
	if backgroundKeys != 0 {
		t.Fatal("dialog let the key reach the workspace")
	}
	app.PressAt("label:Workspace", core.Point{X: 25, Y: 200})
	if open || dismissed != 1 {
		t.Fatal("pressing the backdrop did not dismiss the dialog")
	}
	app.Press("label:Open")
	app.Key("escape")
	if open || dismissed != 2 {
		t.Fatal("Escape did not dismiss the dialog")
	}
}
