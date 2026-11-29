package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"time"

	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	nsdesktop "github.com/nsgo-dev/nsgo/desktop"
)

const noteHotkeyMeta = "quick_note_hotkey"

type noteHotkeyConfig struct {
	Enabled bool   `json:"enabled"`
	Key     string `json:"key"`
}

type noteHotkey struct {
	config    noteHotkeyConfig
	owner     *core.Scope
	state     core.HotKeyState
	recording bool
	err       string
	notice    *core.Window
}

func defaultNoteHotkey() noteHotkeyConfig {
	key := "ctrl+alt+n"
	if runtime.GOOS == "darwin" {
		key = "alt+meta+n"
	}
	return noteHotkeyConfig{Enabled: true, Key: key}
}

func (s *Store) loadNoteHotkey() (noteHotkeyConfig, error) {
	config := defaultNoteHotkey()
	var raw string
	if err := s.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", noteHotkeyMeta).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return config, nil
		}
		return config, err
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return defaultNoteHotkey(), err
	}
	if !validNoteHotkey(config.Key) {
		config.Key = defaultNoteHotkey().Key
	}
	return config, nil
}

func (s *Store) saveNoteHotkey(config noteHotkeyConfig) error {
	if !validNoteHotkey(config.Key) {
		return errors.New("快捷键需要至少一个修饰键")
	}
	_, err := s.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", noteHotkeyMeta, string(encode(config)))
	return err
}

func validNoteHotkey(key string) bool {
	parts := strings.Split(key, "+")
	main := parts[len(parts)-1]
	if len(parts) < 2 || main == "" {
		return false
	}
	switch main {
	case "ctrl", "alt", "shift", "meta":
		return false
	}
	seen := make(map[string]bool, 4)
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "ctrl", "alt", "shift", "meta":
			if seen[part] {
				return false
			}
			seen[part] = true
		default:
			return false
		}
	}
	return true
}

func (a *desktop) startNoteHotkey() {
	config, err := a.store.loadNoteHotkey()
	a.noteHotkey.config = config
	if err != nil {
		a.noteHotkey.err = "读取快速记录设置失败：" + err.Error()
	}
	a.refreshNoteHotkey(nsdesk.ApplicationScope())
}

func (h *noteHotkey) unregister() {
	if h.owner != nil {
		h.owner.Dispose()
		h.owner = nil
	}
}

func (a *desktop) refreshNoteHotkey(scope *core.Scope) {
	h := &a.noteHotkey
	h.unregister()
	if scope == nil || a.closed || !h.config.Enabled || h.recording {
		return
	}
	h.state = core.HotKeyPending
	scope.Run(func() {
		h.owner = scope.Child()
		h.owner.Run(func() {
			handle := registerNoteHotkey(h.owner, h.config.Key, func() { scope.Run(a.quickNote) })
			h.owner.Effect(func() {
				h.state = handle.State()
				if a.settingsWin != nil {
					a.settingsWin.Invalidate()
				}
			})
		})
	})
}

func (a *desktop) saveNoteHotkey(config noteHotkeyConfig) {
	h := &a.noteHotkey
	recording := h.recording
	h.recording, h.err = false, ""
	if err := a.store.saveNoteHotkey(config); err != nil {
		h.err = "保存快速记录设置失败：" + err.Error()
	} else {
		reregister := config.Enabled != h.config.Enabled || config.Key != h.config.Key
		h.config = config
		recording = recording || reregister
	}
	if recording {
		a.refreshNoteHotkey(nsdesk.ApplicationScope())
	}
}

func (a *desktop) recordNoteHotkey(active bool) {
	if a.noteHotkey.recording == active {
		return
	}
	a.noteHotkey.recording, a.noteHotkey.err = active, ""
	a.refreshNoteHotkey(nsdesk.ApplicationScope())
}

func (a *desktop) quickNote() {
	if a.closing || a.closed || a.noteHotkey.recording {
		return
	}
	if _, err := a.openQuickNote(); err != nil {
		a.showQuickNoteNotice(err.Error())
	}
}

func (a *desktop) openQuickNote() (string, error) {
	if err := a.checkNoteWindowCapacity(); err != nil {
		return "", err
	}
	node := newNoteNode("", Point{}, a.notes.color)
	if err := a.mountNoteWindow(nil, node, true, true); err != nil {
		return "", err
	}
	return node.ID, nil
}

func (a *desktop) showQuickNoteNotice(message string) {
	scope := nsdesk.ApplicationScope()
	if scope == nil {
		return
	}
	// A non-activating panel also works when system notifications are disabled
	// and requires no notification permission.
	h := &a.noteHotkey
	if h.notice != nil {
		h.notice.Close()
	}
	panel := nsdesktop.OpenPanel(scope, nsdesktop.PanelOptions{
		Width: 328, Height: 78, Transparent: true, NoActivate: true,
	}, func(c *core.Scope) core.Node {
		return ui.NewSurface(c, func(c *ui.Context) {
			theme := workspaceTheme(c, a.appearance)
			c.SetTheme(theme)
			ui.Box(c).Fill().Center().Padding(12).Radius(8).
				Background(theme.Background).Border(1, theme.Border).Children(func() {
				ui.Text(c, message).Role(ui.RoleStatus).FontSize(13).TextColor(theme.Text).MaxLines(3)
			})
		}, nil).Node()
	})
	h.notice = panel
	panel.Show()
	scope.AfterFunc(4*time.Second, func() {
		if h.notice == panel {
			panel.Close()
			h.notice = nil
		}
	})
}
