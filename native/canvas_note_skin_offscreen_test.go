//go:build canvepp_note_skin_probe

package main

import (
	"image/color"
	"testing"

	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNativeNoteSkinOffscreen(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for Metal replay")
	}
	// Run without other shader tests so the AppKit canvas shader path starts cold.
	t.Run("standalone", func(t *testing.T) { probeNoteSkinOffscreen(t, false) })
	t.Run("with-direct-shader", func(t *testing.T) { probeNoteSkinOffscreen(t, true) })
}

func probeNoteSkinOffscreen(t *testing.T, direct bool) {
	t.Helper()
	paper, _ := skin.Lookup("paper")
	base := ui.Hex("#fff2a8")
	paint := paper.Program.Paint((skin.Params{Base: base, Ink: ui.Hex("#202020"), Intensity: 1}).Uniforms())
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		tile := cx.NewOffscreenImage(core.Size{Width: 64, Height: 64}, 2, func(d *core.Drawing) {
			d.DrawShader(paint, 0, 0, 64, 64)
		})
		return core.Canvas{Style: core.Style{Width: core.Pt(152), Height: core.Pt(90)}, Draw: func(d *core.Drawing, _ core.Size) {
			d.DrawImageFrom(tile.Source(), 0, 0, 64, 64, 8, 8, 64, 64)
			if direct {
				d.DrawShader(paint, 80, 8, 64, 64)
			}
		}}
	}, nsgotest.Size(152, 90))
	img := app.Capture()
	ratio := float64(img.Bounds().Dx()) / 152
	tileColors := map[color.NRGBA]bool{}
	opaquePixels := 0
	for y := 14; y < 66; y++ {
		for x := 14; x < 66; x++ {
			tile := color.NRGBAModel.Convert(img.At(int(float64(x)*ratio), int(float64(y)*ratio))).(color.NRGBA)
			tileColors[tile] = true
			if tile.A == 255 && tile.G >= 180 && tile.B < 210 {
				opaquePixels++
			}
		}
	}
	t.Logf("Offscreen shader colors=%d, opaque pixels in expected color range=%d/2704", len(tileColors), opaquePixels)
	if len(tileColors) < 5 || opaquePixels < 2500 {
		t.Fatal("offscreen texture does not preserve shader output")
	}
}
