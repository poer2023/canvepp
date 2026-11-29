package main

import (
	"encoding/json"

	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
)

const skinPreferencesKey = "skin_preferences"

type skinStrength int

const (
	skinSubtle skinStrength = iota
	skinMedium
	skinStrong
)

func (s skinStrength) intensity() float32 {
	switch s {
	case skinSubtle:
		return .4
	case skinStrong:
		return 1
	default:
		return .72
	}
}

type skinPreferences struct {
	Workspace skin.ID      `json:"workspace"`
	Note      skin.ID      `json:"note"`
	Motion    bool         `json:"motion"`
	Strength  skinStrength `json:"strength"`
}

var defaultSkinPreferences = skinPreferences{Motion: true, Strength: skinMedium}

func (p skinPreferences) normalized() skinPreferences {
	if _, ok := skin.Lookup(p.Workspace); !ok {
		p.Workspace = ""
	}
	if _, ok := skin.Lookup(p.Note); !ok {
		p.Note = ""
	}
	if p.Strength < skinSubtle || p.Strength > skinStrong {
		p.Strength = defaultSkinPreferences.Strength
	}
	return p
}

func (s *Store) loadSkinPreferences() skinPreferences {
	prefs := defaultSkinPreferences
	var value string
	if s.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", skinPreferencesKey).Scan(&value) != nil ||
		json.Unmarshal([]byte(value), &prefs) != nil {
		return defaultSkinPreferences
	}
	return prefs.normalized()
}

func (a *desktop) saveSkinPreferences(prefs skinPreferences) error {
	prefs = prefs.normalized()
	if a.store != nil {
		if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", skinPreferencesKey, string(encode(prefs))); err != nil {
			return err
		}
	}
	a.skinPreferences = prefs
	for id := range a.noteWindows.open {
		a.invalidateNoteWindow(id)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	return nil
}

// DefaultNoteSkin reads the library default without querying SQLite during
// layout or paint. A per-note override is resolved by the note host.
func (a *desktop) DefaultNoteSkin() skin.ID { return a.skinPreferences.Note }

func (a *desktop) SkinIntensity() float32  { return a.skinPreferences.Strength.intensity() }
func (a *desktop) SkinMotionEnabled() bool { return a.skinPreferences.Motion }

func (a *desktop) applyWorkspaceSkin(c *ui.Context, e ui.Element) {
	if !e.Valid() {
		return
	}
	s, _ := skin.Lookup(a.skinPreferences.Workspace)
	if s.Program == nil {
		e.ShaderBackground(nil, nil, false)
		return
	}
	t := c.Theme()
	params := skin.Params{Base: t.Background, Ink: t.Text, Dark: t.Dark, Intensity: a.SkinIntensity()}
	e.ShaderBackground(s.Program, params.Uniforms(), s.Animated && a.SkinMotionEnabled())
}

func (a *desktop) skinSettings(c *ui.Context) {
	prefs := a.skinPreferences
	settingsRow(c, "工作面皮肤", "layers", func() {
		a.skinSelector(c, "工作面皮肤", &prefs.Workspace, false)
	})
	settingsRow(c, "便签默认皮肤", "sticky-note", func() {
		a.skinSelector(c, "便签默认皮肤", &prefs.Note, true)
	})
	settingsRow(c, "动态皮肤", "", func() {
		sw := flatSwitch(c, &prefs.Motion, "动态皮肤")
		registerHint(c, sw, "关闭后使用静帧。系统减少动态效果开启时也使用静帧", false, true)
	})
	settingsRow(c, "皮肤强度", "", func() {
		settingsSelect(c, "皮肤强度", &prefs.Strength, []settingsOption[skinStrength]{
			{skinSubtle, "轻微", "sliders"}, {skinMedium, "适中", "sliders"}, {skinStrong, "明显", "sliders"},
		}, "适中")
	})
	if prefs != a.skinPreferences {
		if err := a.saveSkinPreferences(prefs); err != nil {
			a.skinPreferenceError = err.Error()
		} else {
			a.skinPreferenceError = ""
		}
		c.Invalidate()
	}
	if a.skinPreferenceError != "" {
		settingsMessage(c, a.skinPreferenceError, settingsWarning)
	}
}

func (a *desktop) skinSelector(c *ui.Context, label string, id *skin.ID, note bool) {
	t := c.Theme()
	base, ink := t.Background, t.Text
	if note {
		background, text := notePalette("butter", t.Dark)
		base, ink = ui.Hex(background), ui.Hex(text)
	}
	params := skin.Params{Base: base, Ink: ink, Dark: t.Dark, Intensity: a.SkinIntensity()}
	preview := func(s skin.Skin) {
		uniforms := params.Uniforms()
		switch s.ID {
		case "fluid", "caustics", "lights":
			// Macro patterns need a larger sample to show their structure
			// in the small swatch.
			uniforms["PatternScale"] = 4
		}
		ui.Shader(c, s.Program, uniforms, false).Size(48, 22).Shrink(0).
			Radius(4).Clip().Background(base).Border(1, t.Border)
		ui.Text(c, s.Name).Grow(1).SingleLine().FontSize(12)
	}
	selectSkin := ui.SelectBase(c.Key(label), id)
	current, _ := skin.Lookup(*id)
	trigger := selectSkin.Trigger.Label(label).Value(current.Name).Size(144, 32).
		Padding(0, 8).Gap(7).Radius(6).Border(1, t.Border)
	feedback(c, trigger, t.Background, t.Text).Children(func() {
		preview(current)
		uiIcon(c, "chevron-down", 12).TextColor(t.TextMuted)
	})
	selectSkin.Popup(func(panel ui.Element) {
		panel.Background(t.Background).Radius(6).Border(1, t.Border).Padding(4).Gap(1).Width(166)
		for _, s := range skin.All() {
			selected := s.ID == *id
			item := selectSkin.Item(s.ID).Label(s.Name).Selected(selected).
				FillWidth().Height(30).Padding(0, 5).Gap(7).Radius(4).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			background := t.Background
			if item.Highlighted() || selected {
				background = t.SurfaceHover
			}
			item.Background(background).TextColor(t.Text).Children(func() {
				preview(s)
				if selected {
					uiIcon(c, "check", 12)
				}
			})
		}
	})
}
