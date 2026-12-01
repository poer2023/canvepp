package main

import (
	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
)

type noteAppearanceChoice struct {
	skin bool
	id   string
}

const noteSkinColumns = 5

func (a *desktop) noteAppearancePanel(c *ui.Context, panel ui.Element, surface noteToolSurface, n Note, button func(noteAppearanceChoice, bool) ui.Element) {
	dark := c.Theme().Dark
	panel.Background(surface.Background).Border(1, surface.Ink).Radius(6).Padding(8).Gap(4).Margin(4, 0, 0, 0).Width(220)
	ui.Row(c.Key("colors")).Height(28).Gap(1).Children(func() {
		for i, swatch := range noteColors {
			selected := n.Color == swatch.Name
			fill, _ := notePalette(swatch.Name, dark)
			label := canvasNoteColorLabels[i]
			b := button(noteAppearanceChoice{id: swatch.Name}, selected).Size(28, 28).Label(label)
			commandHint(c, b, label).Draw(func(p *ui.Painter, r ui.Rect) {
				paintNoteSwatch(p, r, ui.Hex(fill), surface, selected)
			})
		}
	})
	ui.Text(c, "皮肤").FontSize(11).TextColor(surface.Ink.Alpha(.72))
	override := n.SkinOverride
	if override != "" && resolveNoteSkin(override, "").Program == nil {
		override = flatNoteSkin
	}
	params := noteSkinParams(n.Color, dark, a.SkinIntensity(), float32(noteSkinSeed(n.ID)%4096))
	skins := append([]skin.Skin{resolveNoteSkin("", a.DefaultNoteSkin())}, skin.All()...)
	for start := 0; start < len(skins); start += noteSkinColumns {
		ui.Row(c.Key(start)).Height(28).Gap(3).Children(func() {
			for i, s := range skins[start:min(start+noteSkinColumns, len(skins))] {
				id, label := string(s.ID), s.Name
				if start+i == 0 {
					id, label = "", "跟随默认"
				} else if id == "" {
					id = flatNoteSkin
				}
				selected := id == override
				b := button(noteAppearanceChoice{skin: true, id: id}, selected).Size(38, 28).Center().Label(label)
				commandHint(c, b, label)
				b.Children(func() {
					frame := ui.Box(c).Center().Size(36, 26).Radius(5)
					if selected || b.FocusVisible() || b.Highlighted() {
						frame.Border(1.5, surface.Ink)
					}
					frame.Children(func() {
						uniforms := params.Uniforms()
						switch s.ID {
						case "fluid", "caustics", "lights":
							uniforms["PatternScale"] = 4
						}
						ui.Shader(c, s.Program, uniforms, false).Size(30, 20).Radius(3).Clip().
							Background(params.Base).Border(1, surface.Ink.Alpha(.38))
					})
				})
			}
		})
	}
}

func (a *desktop) noteAppearancePicker(c *ui.Context, n Note, surface noteToolSurface, disabled bool, color, changeSkin func(string)) (ui.Element, bool) {
	const label = "便签颜色"
	before := noteAppearanceChoice{id: n.Color}
	value := before
	sel := ui.SelectBase(c.Key(label), &value)
	if value != before && !disabled {
		if value.skin {
			changeSkin(value.id)
		} else {
			color(value.id)
		}
	}
	trigger := sel.Trigger.Label(label).Size(30, 30).Center().Radius(6)
	disable(trigger, disabled)
	noteToolFeedback(trigger, surface, false)
	fill, _ := notePalette(n.Color, c.Theme().Dark)
	trigger.Draw(func(p *ui.Painter, r ui.Rect) { paintNoteSwatch(p, r, ui.Hex(fill), surface, false) })
	open := false
	sel.Popup(func(panel ui.Element) {
		open = true
		panel.Label(label + "菜单")
		a.noteAppearancePanel(c, panel, surface, n, func(choice noteAppearanceChoice, selected bool) ui.Element {
			b := sel.Item(choice).Role(ui.RoleMenuItemRadio).Radius(4).Padding(0).Selected(selected)
			noteToolFeedback(b, surface, selected || b.Highlighted())
			return b
		})
	})
	if !open {
		commandHint(c, trigger, label)
	}
	return trigger, open
}

func (a *desktop) noteEditorAppearance(c *ui.Context, panel ui.Element, surface noteToolSurface, edit *noteEditSession, choose func(noteAppearanceChoice)) {
	n := edit.note
	n.ID, n.Color = edit.node.noteIdentity(), edit.node.NoteColor
	buttons := make([]ui.Element, 0, len(noteColors)+10)
	a.noteAppearancePanel(c, panel, surface, n, func(choice noteAppearanceChoice, selected bool) ui.Element {
		i := len(buttons)
		b := ui.ButtonBase(c.Key(choice)).Role(ui.RoleMenuItemRadio).Radius(4).Padding(0).
			Selected(selected).OnClick(func() { choose(choice) })
		noteToolFeedback(b, surface, selected)
		if selected && !choice.skin {
			b.AutoFocus()
		}
		buttons = append(buttons, b)
		b.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
				return false
			}
			switch ev.Key {
			case ui.KeyEnter:
				choose(choice)
			case ui.KeyLeft:
				buttons[(i+len(buttons)-1)%len(buttons)].Focus()
			case ui.KeyRight:
				buttons[(i+1)%len(buttons)].Focus()
			case ui.KeyDown:
				colors := len(noteColors)
				if i < colors {
					buttons[colors+min(i, noteSkinColumns-1)].Focus()
				} else if i+noteSkinColumns < len(buttons) {
					buttons[i+noteSkinColumns].Focus()
				}
			case ui.KeyUp:
				colors := len(noteColors)
				if i >= colors+noteSkinColumns {
					buttons[i-noteSkinColumns].Focus()
				} else if i >= colors {
					buttons[i-colors].Focus()
				}
			default:
				return false
			}
			return true
		})
		return b
	})
}
