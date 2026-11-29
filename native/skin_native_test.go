package main

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNativeWorkspaceSkinScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	for _, size := range [][2]float32{{1000, 680}, {1440, 900}} {
		for _, appearance := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size[0], size[1], appearance)
			t.Run(name, func(t *testing.T) {
				a := testDesktop()
				a.store, a.appearance = openSkinTestStore(t), appearance
				a.skinPreferences = skinPreferences{Workspace: "aurora", Note: "paper", Strength: skinStrong}
				app := desktopFixture(t, a.view, size[0], size[1], true)
				app.Find("id:canvepp-shader-fill")
				app.Screenshot(name + "-canvas")
				if size[0] == 1440 {
					for _, note := range []NoteContent{
						{Title: "纸张样本", Body: "工作面皮肤下的便签正文", Color: "butter"},
						{Title: "简短清单", Body: "- [ ] 查看皮肤", Color: "mint"},
					} {
						if _, err := a.store.CreateNote(note); err != nil {
							t.Fatal(err)
						}
					}
					for _, page := range []struct{ label, file string }{
						{allCanvases, "canvases"}, {allPictures, "pictures"}, {allNotes, "notes"},
					} {
						app.Press("label:" + page.label)
						app.Find("id:canvepp-shader-fill")
						app.Screenshot(name + "-" + page.file)
					}
				}

				settings := desktopFixture(t, a.settingsView, size[0], size[1], true)
				settings.Press("label:工作面皮肤")
				settings.Find("label:焦散")
				settings.Screenshot(name + "-settings")
				settings.Key("down")
				settings.Key("enter")
				if a.skinPreferences.Workspace != "fluid" || a.store.loadSkinPreferences().Workspace != "fluid" {
					t.Fatalf("native keyboard selection did not persist: %+v", a.skinPreferences)
				}
				if size[0] == 1000 {
					settings.Screenshot(name + "-appearance")
				}
			})
		}
	}
}

func skinLuminance(r, g, b float64) float64 {
	linear := func(v float64) float64 {
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	return .2126*linear(r) + .7152*linear(g) + .0722*linear(b)
}

func skinContrast(a, b float64) float64 {
	return (max(a, b) + .05) / (min(a, b) + .05)
}

func TestNativeSkinContrast(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for Metal samples")
	}
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			choices := skin.All()[1:]
			var theme *ui.Theme
			app := desktopFixture(t, func(c *ui.Context) {
				theme = workspaceTheme(c, appearance)
				c.SetTheme(theme)
				params := skin.Params{Base: theme.Background, Ink: theme.Text, Dark: theme.Dark, Intensity: 1}
				c.Root().Background(theme.Surface)
				ui.Column(c).Fill().Padding(20).Gap(12).Children(func() {
					for _, row := range [][]skin.Skin{choices[:4], choices[4:]} {
						ui.Row(c).Gap(12).Children(func() {
							for _, s := range row {
								ui.Column(c).Size(230, 250).Gap(6).Children(func() {
									ui.Shader(c, s.Program, params.Uniforms(), false).Label(string(s.ID)).
										FillWidth().Height(224).Radius(8).Clip().Background(theme.Background)
									ui.Text(c, s.Name).TextColor(theme.Text)
								})
							}
						})
					}
				})
			}, 1000, 680, true)
			img := app.Capture()
			scaleX, scaleY := float64(img.Bounds().Dx())/1000, float64(img.Bounds().Dy())/680
			body := skinLuminance(float64(theme.Text.R)/255, float64(theme.Text.G)/255, float64(theme.Text.B)/255)
			secondary := skinLuminance(float64(theme.TextMuted.R)/255, float64(theme.TextMuted.G)/255, float64(theme.TextMuted.B)/255)
			for _, s := range choices {
				bounds := app.Find("label:" + string(s.ID)).Bounds()
				minL, maxL := 1.0, 0.0
				for y := int(float64(bounds.Origin.Y+8) * scaleY); y < int(float64(bounds.Origin.Y+bounds.Size.Height-8)*scaleY); y++ {
					for x := int(float64(bounds.Origin.X+8) * scaleX); x < int(float64(bounds.Origin.X+bounds.Size.Width-8)*scaleX); x++ {
						p := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
						l := skinLuminance(float64(p.R)/255, float64(p.G)/255, float64(p.B)/255)
						minL, maxL = min(minL, l), max(maxL, l)
					}
				}
				bodyRatio := min(skinContrast(body, minL), skinContrast(body, maxL))
				secondaryRatio := min(skinContrast(secondary, minL), skinContrast(secondary, maxL))
				app.Mark(fmt.Sprintf("%s %s luma %.5f–%.5f, body %.2f:1, secondary/icon %.2f:1", appearance, s.ID, minL, maxL, bodyRatio, secondaryRatio))
				if maxL-minL < .005 {
					t.Errorf("%s: capture has no skin detail", s.ID)
				}
				if bodyRatio < 4.5 || secondaryRatio < 3 {
					t.Errorf("%s: insufficient contrast", s.ID)
				}
			}
			app.Screenshot("macos-1000x680-" + appearance + "-samples")
		})
	}
}

func TestNativeSkinIdleGoRendering(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for platform timing")
	}
	for _, id := range []skin.ID{"paper", "aurora"} {
		t.Run(string(id), func(t *testing.T) {
			a := testDesktop()
			a.skinPreferences = skinPreferences{Workspace: id, Motion: true, Strength: skinStrong}
			var renders int
			app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
				return ui.NewSurface(scope, func(c *ui.Context) {
					renders++
					a.view(c)
				}, nil).Node()
			}, nsgotest.Size(1000, 680), nsgotest.Measure())
			app.Advance(350 * time.Millisecond)
			first := app.Capture()
			beforeRenders, beforePaints := renders, a.paintCount
			app.Mark("k1-idle begin " + string(id))
			app.Advance(2 * time.Second)
			app.Mark("k1-idle end " + string(id))
			if renders != beforeRenders || a.paintCount != beforePaints {
				t.Fatalf("idle %s rebuilt the Go workspace or canvas: views=%d paints=%d", id, renders-beforeRenders, a.paintCount-beforePaints)
			}
			second := app.Capture()
			changed := 0
			for y := first.Bounds().Dy() / 4; y < first.Bounds().Dy()*3/4; y += 8 {
				for x := first.Bounds().Dx() / 2; x < first.Bounds().Dx()*9/10; x += 8 {
					if first.At(x, y) != second.At(x, y) {
						changed++
					}
				}
			}
			app.Mark(fmt.Sprintf("%s over 2s: %d Go view renders, %d Go canvas paints, %d sampled pixels changed", id, renders-beforeRenders, a.paintCount-beforePaints, changed))
			if id == "paper" && changed != 0 || id == "aurora" && changed < 50 {
				t.Fatalf("%s: unexpected change in the visible shader pixels: %d", id, changed)
			}
		})
	}
}

const skinCardCount = 300

func skinCardPaints(phase float64) []core.ShaderPaint {
	shader, _ := skin.Lookup("fluid")
	params := skin.Params{Base: ui.Hex("#fff2a8"), Ink: ui.Hex("#202020"), Intensity: 1}
	paints := make([]core.ShaderPaint, skinCardCount)
	for i := range paints {
		params.Seed = float32(i)
		uniforms := params.Uniforms()
		uniforms["Time"] = phase
		paints[i] = shader.Program.Paint(uniforms)
	}
	return paints
}

func paintSkinCards(p *ui.Painter, paints []core.ShaderPaint, zoom, offset float32) {
	p.ReserveOps(8 * len(paints))
	for i, paint := range paints {
		r := ui.Rect{X: offset + float32(i%20)*248*zoom, Y: offset + float32(i/20)*208*zoom, W: 240 * zoom, H: 200 * zoom}
		p.Clip(r, 6*zoom, func() { p.Shader(r, paint) })
	}
}

func skinCardTransform(mode string, frame int) (zoom, offset float32) {
	switch mode {
	case "zoom":
		return .2 + float32(frame%31)*.002, 0
	case "pan":
		return .25, float32(frame % 37)
	default:
		return .25, 0
	}
}

func BenchmarkPainterShader300(b *testing.B) {
	for _, mode := range []string{"fixed", "zoom", "pan"} {
		b.Run(mode, func(b *testing.B) {
			paints := skinCardPaints(0)
			var redraw func()
			var frame int
			samples := make([]time.Duration, 0, 8192)
			app := nsgotest.Start(b, func(scope *core.Scope) core.Node {
				revision := core.NewSignal(scope, 0)
				redraw = func() { revision.Update(func(n int) int { return n + 1 }) }
				return ui.NewSurface(scope, func(c *ui.Context) {
					ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
						frame = revision.Get()
						zoom, offset := skinCardTransform(mode, frame)
						start := time.Now()
						paintSkinCards(p, paints, zoom, offset)
						elapsed := time.Since(start)
						if len(samples) < cap(samples) {
							samples = append(samples, elapsed)
						} else {
							samples[frame%len(samples)] = elapsed
						}
					})
				}, nil).Node()
			}, nsgotest.Size(1440, 900))
			app.Settle()
			samples = samples[:0]
			b.ReportAllocs()
			for b.Loop() {
				redraw()
				app.Settle()
			}
			if frame != b.N || len(samples) == 0 {
				b.Fatalf("wanted %d frames, got %d, %d samples", b.N, frame, len(samples))
			}
			slices.Sort(samples)
			rank := (95*len(samples)+99)/100 - 1
			b.ReportMetric(float64(samples[rank])/float64(time.Millisecond), "paintCPU_p95_ms")
		})
	}
}

// Run with an AppKit canvas replay trace to measure native shader cost separately
// from Go command recording and from screenshot encoding.
func TestNativePainterSkinRaster(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for Metal replay")
	}
	paints := [2][]core.ShaderPaint{skinCardPaints(0), skinCardPaints(40)}
	for _, mode := range []string{"fixed", "zoom", "pan"} {
		t.Run(mode, func(t *testing.T) {
			var redraw func()
			app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
				revision := core.NewSignal(scope, 0)
				redraw = func() { scope.Post(func() { revision.Update(func(n int) int { return n + 1 }) }) }
				return ui.NewSurface(scope, func(c *ui.Context) {
					ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
						frame := revision.Get()
						zoom, offset := skinCardTransform(mode, frame)
						paintSkinCards(p, paints[frame%len(paints)], zoom, offset)
					})
				}, nil).Node()
			}, nsgotest.Size(1440, 900))
			app.Advance(500 * time.Millisecond)
			app.Mark("k1-raster begin " + mode)
			for range 30 {
				redraw()
				app.Settle()
			}
			app.Mark("k1-raster end " + mode)
			img := app.Capture()
			changed := color.NRGBAModel.Convert(img.At(img.Bounds().Dx()/5, img.Bounds().Dy()/5)).(color.NRGBA)
			blank := color.NRGBAModel.Convert(img.At(img.Bounds().Dx()-4, img.Bounds().Dy()-4)).(color.NRGBA)
			if changed == blank {
				t.Fatalf("Painter shader produced no visible color: %v", changed)
			}
		})
	}
}
