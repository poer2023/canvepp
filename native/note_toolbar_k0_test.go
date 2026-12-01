package main

import (
	"fmt"
	"math"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNoteHostToolbarSharesSurface(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, size := range []struct{ w, h, noteW, noteH float32 }{{1000, 680, 240, 200}, {1440, 900, 475, 300}} {
			name := fmt.Sprintf("%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				const body = "# 茶会\n- [ ] 核对来访人数\n- [x] 准备茶叶"
				t.Run("desktop", func(t *testing.T) {
					f := newCanvasNoteEditFixture(t, body)
					f.a.appearance = theme
					w := attachTestNoteWindow(t, f)
					window := desktopFixture(t, func(c *ui.Context) { f.a.noteWindowView(c, w) }, size.noteW, size.noteH, true)
					assertNoteHostToolbar(t, window, false)
					assertNoteToolPanel(t, window, w.color, theme, "macos-"+name+"-desktop-tools", size.noteW == 240)
				})
				t.Run("library", func(t *testing.T) {
					f := newCanvasNoteEditFixture(t, body)
					f.a.appearance = theme
					f.a.openWorkspace(allNotes)
					page := desktopFixture(t, f.a.view, size.w, size.h, true)
					assertNoteHostToolbar(t, page, true)
					assertNoteToolPanel(t, page, f.a.notes.library.note.Color, theme, "macos-"+name+"-library-tools", false)
				})
			})
		}
	}
}

func assertNoteToolPanel(t *testing.T, app *nsgotest.App, color, theme, screenshot string, narrow bool) {
	t.Helper()
	native := nsgotest.Target() == "macos"
	if native {
		app.Screenshot(screenshot)
	}
	commands := []string{"块类型", "无序列表", "有序列表", "任务列表", "粗体", "斜体",
		"删除线", "行内代码", "文字底色", "选择文字底色", "网址链接", "插入图片", "插入文件链接"}
	wantWidth := core.Points(390)
	if narrow {
		wantWidth = 215
	}
	if got := app.Find("label:便签编辑工具栏").Bounds().Size.Width; got != wantWidth {
		t.Errorf("toolbar width = %v, want %v", got, wantWidth)
	}
	if narrow {
		for _, label := range commands[:6] {
			app.Find("label:" + label)
		}
		for _, label := range commands[6:] {
			app.WaitForGone("label:"+label, time.Second)
		}
		app.Press("label:更多编辑工具")
		for _, label := range commands[6:] {
			app.Find("label:" + label)
		}
		if len(app.Query("label:粗体")) != 1 || len(app.Query("label:斜体")) != 1 {
			t.Fatal("overflow repeated inline commands")
		}
		if native {
			app.Screenshot(screenshot + "-overflow")
		}
		app.Key("escape")
	} else {
		app.WaitForGone("label:更多编辑工具", time.Second)
		for _, label := range commands {
			app.Find("label:" + label)
		}
	}
	app.Press("label:块类型")
	app.WaitFor("label:标题 1", time.Second)
	wantBg, wantInk := notePalette(color, theme == "dark")
	popup := app.Find("label:标题 1").Parent
	for popup != nil && popup.Style.BorderWidth == 0 {
		popup = popup.Parent
	}
	if popup == nil || popup.Style.BorderWidth != 1 ||
		popup.Style.Background != toolTestColor(ui.Hex(wantBg)) || popup.Style.BorderColor != toolTestColor(ui.Hex(wantInk)) {
		t.Fatal("the block picker must use the note fill and a one-point ink border")
	}
	if native {
		app.Screenshot(screenshot + "-block")
	}
	app.Key("escape")
	app.WaitForGone("label:标题 1", time.Second)
}

func TestNoteToolIconContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, swatch := range noteColors {
			t.Run(fmt.Sprintf("%s/dark=%t", swatch.Name, dark), func(t *testing.T) {
				background, ink := notePalette(swatch.Name, dark)
				surface := noteToolSurface{Background: ui.Hex(background), Ink: ui.Hex(ink)}
				bg, fg := toolTestColor(surface.Background), toolTestColor(surface.Ink)
				app := desktopFixture(t, func(c *ui.Context) {
					ui.Row(c).Background(surface.Background).Children(func() {
						noteToolButton(c, noteBoldIcon, "plain", surface, false, false)
						noteToolButton(c, noteBoldIcon, "hover", surface, false, false)
						noteToolButton(c, noteBoldIcon, "selected", surface, true, false)
						noteToolButton(c, noteBoldIcon, "disabled", surface, false, true)
						ui.Box(c).Label("current color").Size(30, 30).Draw(func(p *ui.Painter, r ui.Rect) {
							paintNoteSwatch(p, r, surface.Background, surface, false)
						})
					})
				}, 260, 100, true)
				app.Hover("label:hover")
				chip := app.Find("label:current color")
				foundOutline := false
				for _, child := range chip.Children {
					for _, op := range child.Ops {
						foundOutline = foundOutline || op.Color == fg
					}
				}
				if !foundOutline {
					t.Error("the current color swatch needs an ink outline on its matching note fill")
				}
				for _, state := range []struct {
					name    string
					overlay core.Color
				}{
					{"plain", 0},
					{"hover", fg.Faded(.08)},
					{"selected", fg.Faded(.14)},
					{"disabled", 0},
				} {
					button := app.Find("label:" + state.name)
					if button.Style.Background != state.overlay {
						t.Errorf("%s overlay got %08x, want %08x", state.name, button.Style.Background, state.overlay)
					}
					disabled := state.name == "disabled"
					if button.Props.Disabled != disabled || (button.Style.Opacity < 1) != disabled {
						t.Errorf("%s unexpected disabled state or opacity: %t, %.2f", state.name, button.Props.Disabled, button.Style.Opacity)
					}
					var ink core.Color
					for _, child := range button.Children {
						for _, op := range child.Ops {
							if op.Color != 0 {
								ink = op.Color
							}
						}
					}
					if ink != fg {
						t.Fatalf("%s icon uses %08x, want note ink %08x", state.name, ink, fg)
					}
					base := state.overlay.Over(bg)
					a, b := noteToolLuminance(ink.Faded(button.Style.Opacity).Over(base)), noteToolLuminance(base)
					if ratio := (max(a, b) + .05) / (min(a, b) + .05); ratio < 3 {
						t.Errorf("%s icon contrast %.2f < 3", state.name, ratio)
					}
				}
			})
		}
	}
}

func toolTestColor(c ui.Color) core.Color {
	return core.RGBA(uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B), float32(c.A)/255)
}

func noteToolLuminance(c core.Color) float64 {
	linear := func(channel float64) float64 {
		if channel <= .04045 {
			return channel / 12.92
		}
		return math.Pow((channel+.055)/1.055, 2.4)
	}
	r, g, b, _ := c.Components()
	return .2126*linear(r) + .7152*linear(g) + .0722*linear(b)
}

func assertNoteHostToolbar(t *testing.T, app *nsgotest.App, library bool) {
	t.Helper()
	bar := app.Find("label:便签编辑工具栏")
	body := app.Find("label:便签编辑区")
	if bar.Style.Background != 0 || bar.Style.BorderWidth != 0 {
		t.Errorf("toolbar draws a separate surface: fill %08x, border %v", bar.Style.Background, bar.Style.BorderWidth)
	}
	barFrame, bodyFrame := bar.WindowFrame(), body.WindowFrame()
	if barFrame.Origin.X != bodyFrame.Origin.X || barFrame.Origin.Y+barFrame.Size.Height > bodyFrame.Origin.Y {
		t.Errorf("toolbar and body do not align: toolbar %v, body %v", barFrame, bodyFrame)
	}
	if !library {
		return
	}
	title := app.Find("label:便签标题").WindowFrame()
	card := body.Parent
	for card != nil && card.Style.Background == 0 {
		card = card.Parent
	}
	if card == nil {
		t.Fatal("the note body has no colored card")
	}
	cardFrame := card.WindowFrame()
	if barFrame.Origin.Y-cardFrame.Origin.Y != canvasNotePadding ||
		barFrame.Origin.X-cardFrame.Origin.X != canvasNotePadding ||
		title.Origin.Y+title.Size.Height > cardFrame.Origin.Y {
		t.Errorf("toolbar is not inset inside the note card below the title: title %v, card %v, toolbar %v", title, cardFrame, barFrame)
	}
}
