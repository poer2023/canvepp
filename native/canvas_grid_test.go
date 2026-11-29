package main

import (
	"math"
	"testing"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCanvasGridStep(t *testing.T) {
	for _, test := range []struct{ zoom, want float32 }{
		{.05, 25.6}, {.25, 32}, {.5, 32}, {.68, 43.52}, {.6875, 22}, {1, 32}, {4, 128},
	} {
		if got := canvasGridStep(test.zoom); got != test.want {
			t.Errorf("zoom %g: got step %g, want %g", test.zoom, got, test.want)
		}
	}
}

func TestCanvasGridUsesThemeInkAndKeepsDotPitch(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		ink, paper := theme.Border, theme.Background
		for _, zoom := range []float32{.5, 1, 4} {
			step := canvasGridStep(zoom)
			tile := canvasGridTile(canvasGridTileKey{step: step, scale: 2, ink: ink, paper: paper})
			for _, x := range []int{4, 4 + int(step*2)} {
				pixel := tile.ColorAt(x, 4)
				if pixel == paper || !betweenChannels(pixel.R, ink.R, paper.R) || !betweenChannels(pixel.G, ink.G, paper.G) ||
					!betweenChannels(pixel.B, ink.B, paper.B) || tile.ColorAt(x+2, 4) != paper {
					t.Errorf("zoom %g, ink %v: expected a 1 pt dot at x=%d, got %v", zoom, ink, x, pixel)
				}
			}
		}
	}
}

func betweenChannels(value, a, b uint8) bool {
	return value >= min(a, b) && value <= max(a, b)
}

func BenchmarkCanvasGrid(b *testing.B) {
	for _, test := range []struct {
		name string
		draw func(*ui.Painter, ui.Rect)
	}{
		{"Paths", func(p *ui.Painter, r ui.Rect) {
			const step = 32
			const origin = 48
			ink := p.Theme().Border
			for x := r.X + float32(math.Mod(origin, step)); x < r.X+r.W; x += step {
				for y := r.Y + float32(math.Mod(origin, step)); y < r.Y+r.H; y += step {
					p.Fill(ui.Rect{X: x, Y: y, W: 1, H: 1}, ink, .5)
				}
			}
		}},
		{"Bitmap", func(p *ui.Painter, r ui.Rect) {
			drawCanvasGrid(p, r, p.Theme(), 48, 48, 1)
		}},
	} {
		b.Run(test.name, func(b *testing.B) {
			var redraw func()
			draws := 0
			app := nsgotest.Start(b, func(scope *core.Scope) core.Node {
				revision := core.NewSignal(scope, uint64(0))
				redraw = func() { revision.Update(func(n uint64) uint64 { return n + 1 }) }
				return ui.NewSurface(scope, func(c *ui.Context) {
					ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
						revision.Get()
						test.draw(p, r)
						draws++
					})
				}, nil).Node()
			}, nsgotest.Size(1440, 900))
			app.Settle()
			start := draws
			b.ReportAllocs()
			for b.Loop() {
				redraw()
				app.Settle()
			}
			if got := draws - start; got != b.N {
				b.Fatalf("rendered %d times across %d iterations", got, b.N)
			}
		})
	}
}
