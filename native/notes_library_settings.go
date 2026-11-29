package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
)

const notePreferencesKey = "note_preferences"

type notePreferences struct {
	Width    int `json:"width"`
	Height   int `json:"height"`
	BodySize int `json:"bodySize"`
}

var defaultNotePreferences = notePreferences{defaultNoteWidth, defaultNoteHeight, noteview.DefaultBodySize}

// The desktop opens one library per process. Snapshot the preferences used by
// note constructors without making new card creation or paint query SQLite.
var activeNotePreferences atomic.Pointer[notePreferences]

func currentNoteSize() Point {
	prefs := activeNotePreferences.Load()
	if prefs == nil {
		prefs = &defaultNotePreferences
	}
	return Point{float64(prefs.Width), float64(prefs.Height)}
}

func (s *Store) loadNotePreferences() notePreferences {
	prefs := defaultNotePreferences
	var value string
	if s.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", notePreferencesKey).Scan(&value) != nil ||
		json.Unmarshal([]byte(value), &prefs) != nil || prefs.validate() != nil {
		return defaultNotePreferences
	}
	return prefs
}

func (p notePreferences) validate() error {
	if p.Width < noteWindowMinWidth || p.Width > canvasNoteMaxWidth {
		return fmt.Errorf("宽度须为 %d–%d pt", noteWindowMinWidth, canvasNoteMaxWidth)
	}
	if p.Height < noteWindowMinHeight || p.Height > canvasNoteMaxHeight {
		return fmt.Errorf("高度须为 %d–%d pt", noteWindowMinHeight, canvasNoteMaxHeight)
	}
	if p.BodySize < 10 || p.BodySize > 26 {
		return fmt.Errorf("正文字号须为 10–26 pt")
	}
	return nil
}

func (a *desktop) applyNotePreferences(prefs notePreferences) {
	a.notePreferences = prefs
	activeNotePreferences.Store(&prefs)
	noteview.SetBodySize(prefs.BodySize)
}

func (a *desktop) saveNotePreferences(prefs notePreferences) error {
	if err := prefs.validate(); err != nil {
		return err
	}
	if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", notePreferencesKey, string(encode(prefs))); err != nil {
		return err
	}
	a.applyNotePreferences(prefs)
	for id := range a.noteWindows.open {
		a.invalidateNoteWindow(id)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	return nil
}

func (a *desktop) stickyNoteSettings(c *ui.Context) {
	settingsGroup(c, "便签", func() {
		for _, field := range []struct {
			title, icon string
			value       func(*notePreferences) *int
		}{
			{"默认宽度", "sticky-note", func(p *notePreferences) *int { return &p.Width }},
			{"默认高度", "sticky-note", func(p *notePreferences) *int { return &p.Height }},
			{"正文字号", "type", func(p *notePreferences) *int { return &p.BodySize }},
		} {
			settingsRow(c, field.title, field.icon, func() {
				draft := ui.Local(ui.Box(c.Key(field.title)), "draft", func() string {
					return strconv.Itoa(*field.value(&a.notePreferences))
				})
				save := func() {
					value, err := strconv.Atoi(strings.TrimSpace(*draft))
					prefs := a.notePreferences
					if err == nil {
						*field.value(&prefs) = value
					} else {
						err = fmt.Errorf("%s须为整数", field.title)
					}
					if err == nil && prefs != a.notePreferences {
						err = a.saveNotePreferences(prefs)
					}
					if err != nil {
						a.notePreferenceError = err.Error()
					} else {
						a.notePreferenceError = ""
						*draft = strconv.Itoa(value)
					}
				}
				ui.TextInput(c.Key(field.title+"-input"), draft).Label(field.title).Size(72, 30).
					FontSize(12).TextColor(c.Theme().Text).Background(c.Theme().Background).Border(1, c.Theme().Border).OnSubmit(save).OnBlur(save)
				ui.Text(c, "pt").FontSize(11).TextColor(c.Theme().TextMuted)
			})
		}
		settingsRow(c, "启动时恢复桌面便签", "note-pin", func() {
			enabled := !a.noteWindows.skipRestore
			if flatSwitch(c, &enabled, "启动时恢复桌面便签").Changed() {
				a.setRestoreNoteWindows(enabled)
			}
		})
		if a.notePreferenceError != "" {
			settingsMessage(c, a.notePreferenceError, settingsWarning)
		}
	})
}
