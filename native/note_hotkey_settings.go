package main

import (
	"runtime"
	"strings"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *desktop) quickNoteSettings(c *ui.Context) {
	h := &a.noteHotkey
	settingsRow(c, "快速记录快捷键", "keyboard", func() {
		state, tone := h.status()
		settingsStatus(c, state, tone)
		key := fittingLabel(c, noteHotkeyLabel(h.config.Key), 12, 400).MaxWidth(146).Padding(3, 7)
		toolSurface(c, key, 4).TextColor(c.Theme().Text)
		label := "修改"
		if h.recording {
			label = "按下组合键"
		}
		button := ui.Button(c.Key("record-quick-note"), label).Label("修改快速记录快捷键").
			Height(30).Padding(0, 10).FontSize(12).Shrink(0)
		feedback(c, toolSurface(c, button, 6), c.Theme().Surface, c.Theme().Text).
			OnClick(func() { a.recordNoteHotkey(!h.recording) }).
			OnKeyDown(func(event core.KeyEvent) bool {
				if !h.recording {
					return false
				}
				switch {
				case event.Key == "escape" && event.Modifiers == (core.Modifiers{}),
					event.Key == "tab" && !event.Modifiers.Platform && !event.Modifiers.Control && !event.Modifiers.Alt:
					a.recordNoteHotkey(false)
					return event.Key == "escape"
				case !event.Repeat:
					key := event.Shortcut()
					if validNoteHotkey(key) {
						config := h.config
						config.Key = key
						a.saveNoteHotkey(config)
					}
				}
				return true
			}).
			OnBlur(func() { a.recordNoteHotkey(false) })
		registerHint(c, button, "录制时请同时按住至少一个修饰键", false, true)
		config := h.config
		sw := flatSwitch(c.Key("quick-note-enabled"), &config.Enabled, "启用快速记录快捷键")
		if registerHint(c, sw, "在其他应用中打开一张桌面便签", false, true).Changed() {
			a.saveNoteHotkey(config)
		}
	})
	settingsRow(c, "快速记录目标画布", "canvas", func() {
		options := []settingsOption[string]{{"", "跟随上次打开的画布", "history"}}
		for _, id := range a.order {
			e := a.editors[id]
			if e != nil && e.Project.DeletedAt == "" {
				options = append(options, settingsOption[string]{id, e.Project.Name, "canvas"})
			}
		}
		config := h.config
		selectTarget := settingsSelect(c, "快速记录目标画布", &config.Project, options, "画布已删除，自动跟随")
		if selectTarget.Width(182).Changed() {
			a.saveNoteHotkey(config)
		}
	})
	settingsMessage(c, h.err, settingsError)
}

func (h *noteHotkey) status() (string, settingsTone) {
	switch {
	case !h.config.Enabled:
		return "已关闭", settingsNeutral
	case h.recording:
		return "录制中", settingsNeutral
	}
	switch h.state {
	case core.HotKeyRegistered:
		return "已启用", settingsReady
	case core.HotKeyTaken:
		return "被占用", settingsWarning
	case core.HotKeyUnsupported:
		return "无法注册", settingsWarning
	}
	return "正在注册", settingsNeutral
}

func noteHotkeyLabel(key string) string {
	if key == "" {
		return "—"
	}
	parts := strings.Split(key, "+")
	modifiers, main := parts[:len(parts)-1], parts[len(parts)-1]
	modifiersText := make([]string, 0, len(parts))
	platform := "Win"
	if runtime.GOOS == "darwin" {
		platform = "Cmd"
	}
	for _, m := range [][2]string{{"meta", platform}, {"ctrl", "Ctrl"}, {"alt", "Alt"}, {"shift", "Shift"}} {
		for _, key := range modifiers {
			if key == m[0] {
				modifiersText = append(modifiersText, m[1])
				break
			}
		}
	}
	return strings.Join(append(modifiersText, strings.ToUpper(main)), " + ")
}
