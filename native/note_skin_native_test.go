package main

import (
	"fmt"
	"image/color"
	"math"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const noteShaderSelector = "id:canvepp-shader-fill"

func TestNoteSkinHosts(t *testing.T) {
	for _, size := range [][4]float32{{1000, 680, 240, 200}, {1440, 900, 475, 300}} {
		for _, theme := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size[0], size[1], theme)
			t.Run(name, func(t *testing.T) {
				screenshot := func(app *nsgotest.App, suffix string) {
					if nsgotest.Target() == "macos" {
						app.Screenshot(name + "-" + suffix)
					}
				}
				newFixture := func() *canvasNoteEditFixture {
					f := newCanvasNoteEditFixture(t, "# 茶会\n- [ ] 核对来访人数\n- [x] 准备茶叶")
					f.a.appearance = theme
					f.a.skinPreferences = skinPreferences{Note: "paper", Strength: skinStrong}
					return f
				}
				t.Run("canvas", func(t *testing.T) {
					f := newFixture()
					app := desktopFixture(t, f.a.view, size[0], size[1], true)
					card := f.e.Project.Graph.Nodes[0]
					at := noteResizeFixturePoint(f.e, card.ID, .5, .5)
					app.PressAt(canvasSelector, at)
					screenshot(app, "canvas")
					app.Key("shift+enter")
					app.Advance(20 * time.Millisecond)
					app.Key("down")
					app.Find("label:跟随默认")
					assertNoteSkinGrid(t, app)
					screenshot(app, "canvas-appearance")
					app.Key("end")
					app.Key("enter")
					if got := mustNote(t, f.store, card.NoteID).SkinOverride; got != "caustics" || len(f.e.undo) != 1 {
						t.Fatalf("canvas picker persisted %q with %d undo entries", got, len(f.e.undo))
					}
				})
				t.Run("desktop", func(t *testing.T) {
					f := newFixture()
					w := attachTestNoteWindow(t, f)
					app := desktopFixture(t, func(c *ui.Context) { f.a.noteWindowView(c, w) }, size[2], size[3], true)
					assertNoteHostToolbar(t, app, false)
					app.Find(noteShaderSelector)
					screenshot(app, "desktop")
					app.Press("role:combobox 便签颜色")
					assertNoteSkinGrid(t, app)
					screenshot(app, "desktop-appearance")
					app.Key("end")
					app.Key("enter")
					if got := mustNote(t, f.store, w.record.NoteID).SkinOverride; got != "caustics" || len(w.history.undo) != 1 {
						t.Fatalf("desktop picker persisted %q with %d undo entries", got, len(w.history.undo))
					}
				})
				t.Run("library", func(t *testing.T) {
					f := newFixture()
					f.a.openWorkspace(allNotes)
					app := desktopFixture(t, f.a.view, size[0], size[1], true)
					assertNoteHostToolbar(t, app, true)
					app.Find(noteShaderSelector)
					screenshot(app, "library")
					app.Press("label:便签颜色")
					app.WaitFor("label:跟随默认", time.Second)
					assertNoteSkinGrid(t, app)
					screenshot(app, "library-appearance")
					app.Advance(20 * time.Millisecond)
					app.Key("down")
					app.Key("right")
					app.Key("down")
					if !app.Find("label:极光").Focused {
						t.Fatal("keyboard did not preserve the skin column in the second row")
					}
					app.Key("up")
					if !app.Find("label:扁平").Focused {
						t.Fatal("keyboard did not focus the flat skin")
					}
					app.Key("enter")
					note := mustNote(t, f.store, f.e.Project.Graph.Nodes[0].NoteID)
					if note.SkinOverride != flatNoteSkin || len(f.a.notes.libraryHistory.undo) != 1 || len(app.Query(noteShaderSelector)) != 0 {
						t.Fatalf("library picker did not commit flat: %q", note.SkinOverride)
					}
				})
			})
		}
	}
}

func assertNoteSkinGrid(t *testing.T, app *nsgotest.App) {
	t.Helper()
	labels := []string{"跟随默认", "扁平", "纸张", "细颗粒", "点阵", "柔光", "极光", "流体", "光点", "焦散"}
	first := app.Find("label:" + labels[0]).WindowFrame()
	for i, label := range labels {
		frame := app.Find("label:" + label).WindowFrame()
		x, y := first.Origin.X+core.Points(i%5*41), first.Origin.Y+core.Points(i/5*32)
		if frame.Origin.X != x || frame.Origin.Y != y || frame.Size.Width != 38 || frame.Size.Height != 28 {
			t.Errorf("%s skin frame %v, want origin (%v, %v) and size 38 × 28", label, frame, x, y)
		}
	}
}

func TestNoteSkinHostMotion(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	w := attachTestNoteWindow(t, f)
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, PixelRatio: 2}
	var surface *ui.Surface
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, func(c *ui.Context) { f.a.noteWindowView(c, w) }, nil)
		return surface.Node()
	}, nsgotest.Size(240, 200), nsgotest.Environment(env))
	check := func(id skin.ID, motion bool, lanes int) {
		t.Helper()
		if err := f.a.saveSkinPreferences(skinPreferences{Note: id, Motion: motion, Strength: skinStrong}); err != nil {
			t.Fatal(err)
		}
		surface.Invalidate()
		app.Settle()
		if got := len(app.Find(noteShaderSelector).Shader.Nodes); got != lanes {
			t.Fatalf("%s motion=%v reduced=%v got %d clock lanes, want %d", id, motion, env.ReduceMotion, got, lanes)
		}
	}
	check("paper", true, 0)
	check("aurora", true, 1)
	env.ReduceMotion = true
	app.SetEnvironment(env)
	app.Settle()
	if got := len(app.Find(noteShaderSelector).Shader.Nodes); got != 0 {
		t.Fatalf("system reduced motion left %d clock lanes", got)
	}
	env.ReduceMotion = false
	app.SetEnvironment(env)
	check("aurora", false, 0)
}

func TestNativeNoteSkinContrast(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for note shader samples")
	}
	choices := skin.All()[1:]
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			app := desktopFixture(t, func(c *ui.Context) {
				ui.Column(c).Fill().Padding(12).Gap(6).Children(func() {
					for _, swatch := range noteColors {
						ui.Row(c).Gap(6).Children(func() {
							for _, s := range choices {
								params := noteSkinParams(swatch.Name, theme == "dark", 1, float32(noteSkinSeed(swatch.Name)%4096))
								ui.Shader(c, s.Program, params.Uniforms(), false).
									Label(swatch.Name+"-"+string(s.ID)).Size(116, 86).Background(params.Base)
							}
						})
					}
				})
			}, 1000, 680, true)
			img := app.Capture()
			sx, sy := float64(img.Bounds().Dx())/1000, float64(img.Bounds().Dy())/680
			worstBody, worstIcon := math.Inf(1), math.Inf(1)
			for _, swatch := range noteColors {
				params := noteSkinParams(swatch.Name, theme == "dark", 1, 0)
				ink := params.Ink
				luma := func(r, g, b uint8) float64 {
					return skinLuminance(float64(r)/255, float64(g)/255, float64(b)/255)
				}
				for _, s := range choices {
					name := swatch.Name + "-" + string(s.ID)
					b := app.Find("label:" + name).Bounds()
					bodyRatio, iconRatio := math.Inf(1), math.Inf(1)
					colors := map[color.NRGBA]bool{}
					for y := int(float64(b.Origin.Y+3) * sy); y < int(float64(b.Origin.Y+b.Size.Height-3)*sy); y++ {
						for x := int(float64(b.Origin.X+3) * sx); x < int(float64(b.Origin.X+b.Size.Width-3)*sx); x++ {
							px := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
							colors[px] = true
							base := ui.Color{R: px.R, G: px.G, B: px.B, A: 255}
							background := luma(base.R, base.G, base.B)
							bodyRatio = min(bodyRatio, skinContrast(luma(ink.R, ink.G, ink.B), background))
							for _, overlay := range [...]float32{0, .08, .14, .18} {
								surface := base.Mix(ink, overlay)
								iconRatio = min(iconRatio, skinContrast(luma(ink.R, ink.G, ink.B), luma(surface.R, surface.G, surface.B)))
							}
							disabled := base.Mix(ink, .65)
							iconRatio = min(iconRatio, skinContrast(luma(disabled.R, disabled.G, disabled.B), background))
						}
					}
					app.Mark(fmt.Sprintf("k2 contrast %s %s body %.2f icon %.2f", theme, name, bodyRatio, iconRatio))
					worstBody, worstIcon = min(worstBody, bodyRatio), min(worstIcon, iconRatio)
					if len(colors) < 2 || bodyRatio < 4.5 || iconRatio < 3 {
						t.Errorf("%s has %d colors, body %.2f:1, icon %.2f:1", name, len(colors), bodyRatio, iconRatio)
					}
				}
			}
			app.Mark(fmt.Sprintf("k2 contrast %s minima body %.2f icon %.2f", theme, worstBody, worstIcon))
			app.Screenshot("contrast-" + theme)
		})
	}
}
