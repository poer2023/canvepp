package noteview

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNativeRichLayoutLatency(t *testing.T) {
	testNativeLayoutLatency(t, richBenchmarkDocument(), 301)
}

func TestNativeRichContentScreenshots(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	const pending = "note-asset:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff.png"
	source := "# 便签附件\n==黄色== <mark data-hl=\"rose\">玫瑰</mark> <mark data-hl=\"mint\">薄荷</mark> " +
		"<mark data-hl=\"sky\">天空</mark> <mark data-hl=\"lavender\">淡紫</mark> <mark data-hl=\"gray\">灰色</mark>\n" +
		"[拍摄清单.pdf](file-ref:file_itinerary)\n" +
		"![示例图](" + richImageSource + ` "w=180 align=right")` + "\n" +
		"![待加载](" + pending + ` "w=160 align=left")`
	doc := notedoc.Parse(source)
	pixels := image.NewRGBA(image.Rect(0, 0, 180, 100))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{R: 109, G: 153, B: 205, A: 255}), image.Point{}, draw.Src)
	draw.Draw(pixels, image.Rect(0, 56, 180, 100), image.NewUniform(color.RGBA{R: 58, G: 119, B: 107, A: 255}), image.Point{}, draw.Src)
	draw.Draw(pixels, image.Rect(130, 11, 155, 36), image.NewUniform(color.RGBA{R: 254, G: 227, B: 157, A: 255}), image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(pixels)
	resolve := ImageResolver(func(src string) ImageContent {
		if src == richImageSource {
			return ImageContent{Bitmap: bitmap, Width: 180, Height: 100}
		}
		return ImageContent{Width: 160, Height: 90}
	})
	for _, size := range []struct{ w, h core.Points }{{1000, 680}, {1440, 900}} {
		for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
			name := "light"
			if theme.Dark {
				name = "dark"
			}
			name = fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, name)
			t.Run(name, func(t *testing.T) {
				var cache Cache
				style := DefaultStyle(theme)
				style.ResolveImage = &resolve
				app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
					return ui.NewSurface(scope, func(c *ui.Context) {
						c.SetTheme(theme)
						ui.Box(c).Fill().Label("便签附件").Background(theme.Background).Draw(func(p *ui.Painter, _ ui.Rect) {
							origin := ui.Point{X: 42, Y: 42}
							layout := cache.Layout(doc, 330, style, nil, p.TextWidth)
							p.Fill(ui.Rect{X: 24, Y: 24, W: 366, H: layout.Height() + 36}, theme.Surface, 6)
							layout.Paint(p, origin, PaintOptions{})
						})
					}, nil).Node()
				}, nsgotest.Size(size.w, size.h))
				app.Find("label:便签附件")
				app.Screenshot(name)
			})
		}
	}
}
