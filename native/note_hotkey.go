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
	Project string `json:"project,omitempty"`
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
	canvas, err := a.quickNoteCanvas()
	if err != nil {
		return "", err
	}
	if len(canvas.Project.Graph.Nodes) >= canvasNodeLimit {
		return "", errNoteCanvasFull
	}
	width, height := a.canvasW, a.canvasH
	if width <= 0 || height <= 0 {
		frame := a.win.Frame()
		width = max(160, float64(frame.Width)-float64(a.sidebarWidth())-6)
		height = max(160, float64(frame.Height)-12)
	}
	center := canvas.World(Point{width / 2, height / 2})
	var pending []Rect
	for _, w := range a.noteWindows.open {
		if w.edit.canvas == canvas && w.edit.placing {
			pending = append(pending, nodeRect(w.edit.node, canvas.Assets))
		}
	}
	if edit := a.notes.active; edit != nil && edit.canvas == canvas && edit.placing {
		pending = append(pending, nodeRect(edit.node, canvas.Assets))
	}
	return a.NewNoteWindow(canvas, quickNotePosition(canvas, center, pending))
}

func (a *desktop) quickNoteCanvas() (*Editor, error) {
	if e := a.editors[a.noteHotkey.config.Project]; e != nil && e.Project.DeletedAt == "" {
		return e, nil
	}
	if e := a.editor; e != nil && e == a.editors[e.Project.ID] && e.Project.DeletedAt == "" {
		return e, nil
	}
	var active string
	if err := a.store.DB.QueryRow("SELECT value FROM native_meta WHERE key='active_project'").Scan(&active); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if e := a.editors[active]; e != nil && e.Project.DeletedAt == "" {
		return e, nil
	}
	var recent *Editor
	var recentAt time.Time
	for _, e := range a.editors {
		p := &e.Project
		if p.DeletedAt != "" {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, p.UpdatedAt)
		if recent == nil || at.After(recentAt) || at.Equal(recentAt) && p.ID < recent.Project.ID {
			recent, recentAt = e, at
		}
	}
	if recent != nil {
		return recent, nil
	}
	now := timestamp()
	p := Project{ID: uuid(), Name: "快速记录", SchemaVersion: 1, CreatedAt: now, UpdatedAt: now,
		Graph: Graph{Nodes: []Node{}, Edges: []Edge{}}}
	if err := a.store.Save(p, nil); err != nil {
		return nil, err
	}
	e := newEditor(p, nil, nil)
	e.OnChange = func() { a.changed(e) }
	a.editors[p.ID] = e
	a.order = append(a.order, p.ID)
	a.canvasIndex.ids = nil
	return e, nil
}

func quickNotePosition(canvas *Editor, center Point, pending []Rect) Point {
	origin := Point{center.X - defaultNoteWidth/2, center.Y - defaultNoteHeight/2}
	occupied := make([]Rect, 0, len(canvas.Project.Graph.Nodes)+len(pending))
	for _, n := range canvas.Project.Graph.Nodes {
		occupied = append(occupied, nodeRect(n, canvas.Assets))
	}
	occupied = append(occupied, pending...)
	vacant := func(x, y int) (Point, bool) {
		p := Point{origin.X + 260*float64(x), origin.Y + 220*float64(y)}
		for _, q := range occupied {
			if p.X < q.X+q.W && p.X+defaultNoteWidth > q.X &&
				p.Y < q.Y+q.H && p.Y+defaultNoteHeight > q.Y {
				return p, false
			}
		}
		return p, true
	}
	if p, ok := vacant(0, 0); ok {
		return p
	}
	// Walk each ring clockwise from the cell to the right of the center.
	for r := 1; ; r++ {
		for y := 1 - r; y <= r; y++ {
			if p, ok := vacant(r, y); ok {
				return p
			}
		}
		for x := r - 1; x >= -r; x-- {
			if p, ok := vacant(x, r); ok {
				return p
			}
		}
		for y := r - 1; y >= -r; y-- {
			if p, ok := vacant(-r, y); ok {
				return p
			}
		}
		for x := 1 - r; x <= r; x++ {
			if p, ok := vacant(x, -r); ok {
				return p
			}
		}
	}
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
