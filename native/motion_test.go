package main

import (
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNSGoWorkspaceFoldKeepsIntermediateGeometry(t *testing.T) {
	a := testDesktop()
	a.editor.Selection["0"] = true
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, a.view, nil).Node()
	}, nsgotest.Size(1100, 740))
	app.Advance(foldDuration + 50*time.Millisecond)
	width := func() core.Points {
		return app.Find("label:图片画布").Bounds().Size.Width
	}
	full := width()
	app.Press("label:打开操作历史")
	app.Advance(foldDuration / 3)
	middle := width()
	app.Advance(foldDuration)
	docked := width()
	if !(full > middle && middle > docked) {
		t.Fatalf("dock opening skipped the intermediate frame: %v, %v, %v", full, middle, docked)
	}
	app.Press("label:关闭当前侧栏页面")
	app.Advance(foldDuration / 3)
	middle = width()
	app.Advance(foldDuration)
	if !(docked < middle && middle < full) || width() != full {
		t.Fatalf("dock closing did not restore the canvas: %v, %v, %v", docked, middle, width())
	}
}
