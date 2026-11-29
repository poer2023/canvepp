package main

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func noteSkinPaintFixture(t testing.TB, draw func(*ui.Painter, ui.Rect, int)) (*nsgotest.App, func()) {
	t.Helper()
	var redraw func()
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	if nsgotest.Target() != "macos" {
		env.PixelRatio = 2
	}
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		frame := core.NewSignal(scope, 0)
		redraw = func() { scope.Post(func() { frame.Update(func(n int) int { return n + 1 }) }) }
		return ui.NewSurface(scope, func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { draw(p, r, frame.Get()) })
		}, nil).Node()
	}, nsgotest.Size(1440, 900), nsgotest.Environment(env))
	app.Settle()
	return app, redraw
}

func TestCanvasNoteSkinCache(t *testing.T) {
	cache := &noteSkinTiles{}
	s := resolveNoteSkin("paper", "")
	key := noteSkinTileKey{id: s.ID, color: "butter", intensity: 1, scale: 2}
	app, redraw := noteSkinPaintFixture(t, func(p *ui.Painter, _ ui.Rect, frame int) {
		for i := 0; i < 4; i++ {
			key.seed = uint32(i + frame*4)
			source := cache.tile(p, key, s)
			if source.Offscreen != nil {
				side := float32(source.Size.Width)
				p.ImageSourceRegion(source, ui.Rect{W: side, H: side}, ui.Rect{X: float32(i) * side, W: side, H: side})
			}
		}
	})
	key.seed = 0
	entry := cache.items[key].Value.(*noteSkinTile)
	if info := app.Offscreen(entry.image); info == nil || info.RenderCount != 1 {
		t.Fatalf("initial tile was not recorded once: %+v", info)
	}
	const tileBytes = 4 * 128 * 128
	for range noteSkinCacheBytes/tileBytes/4 + 1 {
		redraw()
		app.Settle()
	}
	if !entry.image.Released() || !entry.owner.Disposed() || cache.bytes > noteSkinCacheBytes {
		t.Fatal("the oldest tile or its owner survived eviction")
	}
}

func drawNoteSkinCards(a *desktop, p *ui.Painter, r ui.Rect, nodes []Node, mode string, frame int, editing bool) {
	zoom, offset := skinCardTransform(mode, frame)
	// Alternating a full canvas fill forces a fresh replay even in fixed mode.
	p.Fill(r, ui.Color{R: 32 + uint8(frame%2), G: 32, B: 32, A: 255}, 0)
	for i, card := range nodes {
		cardRect := ui.Rect{X: offset + float32(i%20)*248*zoom, Y: offset + float32(i/20)*208*zoom, W: 240 * zoom, H: 200 * zoom}
		a.editor.paintCanvasNote(p, card, cardRect, r, 240, 6*zoom, zoom, editing, a)
	}
}

func TestNativeCanvasNoteSkinReplay(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for retained AppKit playback")
	}
	nodes := makeCanvasNoteFixture(20, 300, 240, 200).Graph.Nodes
	onlySurface := os.Getenv("CANVEPP_K2_SURFACE_ONLY") == "1"
	for _, mode := range []string{"fixed", "pan", "zoom"} {
		t.Run(mode, func(t *testing.T) {
			a := &desktop{editor: new(Editor), skinPreferences: skinPreferences{Note: "fluid", Strength: skinStrong}}
			app, redraw := noteSkinPaintFixture(t, func(p *ui.Painter, r ui.Rect, frame int) {
				drawNoteSkinCards(a, p, r, nodes, mode, frame, onlySurface)
			})
			app.Advance(500 * time.Millisecond)
			app.Capture()
			if a.notes.skinTiles.lru.Len() != noteSkinSeedBuckets*len(noteColors) {
				t.Fatalf("unexpected cache working set size %d", a.notes.skinTiles.lru.Len())
			}
			for i := range 40 {
				app.Mark(fmt.Sprintf("k2-replay %s %d", mode, i))
				redraw()
				app.Settle()
			}
			app.Mark("k2-replay end " + mode)
			img := app.Capture()
			zoom, offset := skinCardTransform(mode, 40)
			ratio := float32(img.Bounds().Dx()) / 1440
			colors := make(map[color.NRGBA]bool)
			for y := int((offset + 28) * ratio); y < int((offset+200*zoom-8)*ratio); y++ {
				for x := int((offset + 10) * ratio); x < int((offset+240*zoom-8)*ratio); x++ {
					pixel := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
					if pixel.R > 200 && pixel.G > 180 && pixel.B < 220 {
						colors[pixel] = true
					}
				}
			}
			if len(colors) < 2 {
				t.Fatalf("retained shader texture rendered %d yellow shades", len(colors))
			}
		})
	}
}

func BenchmarkCanvasNoteSkinPaint300(b *testing.B) {
	nodes := makeCanvasNoteFixture(20, 300, 240, 200).Graph.Nodes
	for _, mode := range []string{"fixed", "pan", "zoom"} {
		b.Run(mode, func(b *testing.B) {
			a := &desktop{editor: new(Editor), skinPreferences: skinPreferences{Note: "fluid", Strength: skinStrong}}
			var samples []time.Duration
			app, redraw := noteSkinPaintFixture(b, func(p *ui.Painter, r ui.Rect, frame int) {
				began := time.Now()
				drawNoteSkinCards(a, p, r, nodes, mode, frame, false)
				samples = append(samples, time.Since(began))
			})
			samples = samples[:0]
			b.ReportAllocs()
			for b.Loop() {
				redraw()
				app.Settle()
			}
			slices.Sort(samples)
			rank := (95*len(samples)+99)/100 - 1
			if rank >= 0 {
				b.ReportMetric(float64(samples[rank])/1e6, "paintCPU_p95_ms")
			}
		})
	}
}

func TestNativeCanvasNoteSkinTiles(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos to check seams")
	}
	const origin = 24
	a := &desktop{editor: new(Editor), skinPreferences: skinPreferences{Note: "paper", Strength: skinStrong}}
	card := newNoteNode("tile-test", Point{}, "butter")
	card.Config.Text = "正文只占第一行"
	var scale float32
	app, redraw := noteSkinPaintFixture(t, func(p *ui.Painter, viewport ui.Rect, frame int) {
		scale = p.Scale()
		zoom := float32(1)
		if frame == 2 {
			zoom = .05
		}
		rect := ui.Rect{X: origin, Y: origin, W: 320 * zoom, H: 288 * zoom}
		a.editor.paintCanvasNote(p, card, rect, viewport, 320, 4*zoom, zoom, frame == 1, a)
	})
	app.Advance(500 * time.Millisecond)
	img := app.Capture()
	ratio := float32(img.Bounds().Dx()) / 1440
	join := int((origin + float32(math.Ceil(noteSkinTileSide*float64(scale)))/scale) * ratio)
	offset := int(origin * ratio)
	first := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	closeColor := func(a, b color.NRGBA) bool {
		return absByteDiff(a.R, b.R) <= 5 && absByteDiff(a.G, b.G) <= 5 && absByteDiff(a.B, b.B) <= 5
	}
	for at := offset + 32; at < offset+96; at++ {
		if !closeColor(first(join-1, at), first(join, at)) || !closeColor(first(at, join-1), first(at, join)) {
			t.Fatalf("mirrored stitch has a discontinuity at captured point %d", at)
		}
	}
	redraw()
	app.Settle()
	editing := app.Capture()
	for y := offset + 48; y < offset+125; y += 3 {
		for x := offset + 8; x < offset+135; x += 3 {
			if img.At(x, y) != editing.At(x, y) {
				t.Fatalf("editing changed the note skin at %d,%d", x, y)
			}
		}
	}
	redraw()
	app.Settle()
	lod := app.Capture()
	center := color.NRGBAModel.Convert(lod.At(offset+5, offset+5)).(color.NRGBA)
	base, _ := notePalette("butter", false)
	fill := ui.Hex(base)
	if center != (color.NRGBA{R: fill.R, G: fill.G, B: fill.B, A: 255}) {
		t.Fatalf("low zoom drew %v instead of solid %v", center, fill)
	}
}

func absByteDiff(a, b uint8) uint8 {
	return max(a, b) - min(a, b)
}
