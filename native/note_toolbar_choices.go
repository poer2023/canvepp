package main

import (
	"runtime"

	ui "canvepp/native/internal/nsview"
)

func noteBlockShortcut() string {
	if runtime.GOOS == "darwin" {
		return "⌘⌥"
	}
	return "Ctrl+Alt+"
}

func noteToolFeedback(b ui.Element, surface noteToolSurface, selected bool) {
	b.Background(ui.Transparent).TextColor(surface.Ink)
	if b.IsDisabled() {
		if !surface.chrome {
			b.DisabledOpacity(.65)
		}
		return
	}
	b.Cursor(ui.CursorPointer)
	var opacity float32
	switch {
	case b.Pressed():
		opacity = .18
	case selected || b.FocusVisible():
		opacity = .14
	case b.Hovered():
		opacity = .08
		if surface.chrome {
			opacity = .09
		}
	default:
		return
	}
	if surface.chrome {
		b.Background(surface.Background.Mix(surface.Ink, opacity))
	} else {
		b.Background(surface.Ink.Alpha(opacity))
	}
}

func noteToolChoices(c *ui.Context, count, selected int, horizontal bool, surface noteToolSurface, render func(int, ui.Element), choose func(int)) {
	buttons := make([]ui.Element, count)
	for i := range buttons {
		b := ui.ButtonBase(c.Key(i)).Padding(0).Gap(4).Radius(4).Border(0, ui.Transparent).
			Selected(i == selected).OnClick(func() { choose(i) })
		noteToolFeedback(b, surface, !surface.chrome && i == selected)
		buttons[i] = b
		if i == max(0, selected) {
			b.AutoFocus()
		}
		b.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
				return false
			}
			delta := 0
			switch ev.Key {
			case ui.KeyDown:
				delta = 1
			case ui.KeyUp:
				delta = -1
			case ui.KeyRight:
				if horizontal {
					delta = 1
				}
			case ui.KeyLeft:
				if horizontal {
					delta = -1
				}
			case ui.KeyEnter:
				choose(i)
				return true
			}
			if delta == 0 {
				return false
			}
			buttons[(i+count+delta)%count].Focus()
			return true
		})
		render(i, b)
	}
}

func noteSwatchPanel(c *ui.Context, surface noteToolSurface, labels []string, fills []ui.Color, selected int, choose func(int)) {
	ui.Row(c).Height(28).Children(func() {
		noteToolChoices(c, len(labels), selected, true, surface, func(i int, b ui.Element) {
			commandHint(c, b.Label(labels[i]), labels[i]).Size(28, 28).
				Draw(func(p *ui.Painter, r ui.Rect) {
					paintNoteSwatch(p, r, fills[i], surface, i == selected)
				})
		}, choose)
	})
}

func paintNoteSwatch(p *ui.Painter, r ui.Rect, fill ui.Color, surface noteToolSurface, selected bool) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	ink := surface.Ink
	border := ink.Alpha(.38)
	if !surface.chrome && fill == surface.Background {
		border = ink
	}
	p.Fill(ui.Rect{X: x - 8, Y: y - 8, W: 16, H: 16}, fill, 8)
	p.Stroke(ui.Rect{X: x - 7.5, Y: y - 7.5, W: 15, H: 15}, border, 7.5, 1)
	if fill.A == 0 {
		p.Line(x-5, y+5, x+5, y-5, 1, ink)
	}
	if selected {
		p.Stroke(ui.Rect{X: x - 10.5, Y: y - 10.5, W: 21, H: 21}, ink, 10.5, 1)
	}
}
