package main

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestNativeEditorScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("requires the AppKit test host")
	}
	for _, size := range []struct{ width, height core.Points }{{1000, 680}, {1440, 900}} {
		for _, dark := range []bool{false, true} {
			name := fmt.Sprintf("macos-%gx%g-dark-%t", size.width, size.height, dark)
			t.Run(name, func(t *testing.T) {
				app := nsgotest.Start(t, func(scope *core.Scope) core.Node { return demoView(scope, dark) },
					nsgotest.Size(size.width, size.height),
					nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: dark}))
				app.PressAt("label:便签正文", core.Point{X: 16, Y: 52})
				app.Compose("label:便签正文", "nihao")
				app.Find("label:Markdown 源文")
				app.Screenshot(name)
			})
		}
	}
}

func TestDemoControls(t *testing.T) {
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node { return demoView(scope, false) },
		nsgotest.Size(1000, 680),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Press("label:缩放")
	app.ChoosePopup("25%")
	app.Find("text:缩放 25%")
	app.Press("label:缩放")
	app.ChoosePopup("400%")
	app.Find("text:缩放 400%")
	app.Press("label:便签颜色")
	app.ChoosePopup("薄荷")
	app.Find("text:薄荷")
	app.Press("label:切换主题")
	app.Find("text:深色")
}
