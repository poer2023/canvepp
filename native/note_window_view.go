package main

import (
	"runtime"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	noteWindowHeaderHeight = 36
	noteWindowErrorHeight  = 30
)

var (
	noteWindowPinGlyph   = glyph(`<path d="m16 3 5 5-4 1-3 4v4l-2 2-7-7 2-2h4l4-3 1-4zM9 15l-6 6"/>`)
	noteWindowUnpinGlyph = glyph(`<path d="m16 3 5 5-4 1-2 3m-3 7-7-7 2-2h3m-1 5-6 6M3 3l18 18"/>`)
	noteWindowColorGlyph = glyph(`<circle cx="12" cy="12" r="7"/>`)
)

func noteWindowButton(c *ui.Context, icon *ui.SVG, label string, color ui.Color) ui.Element {
	button := ui.ButtonBase(c.Key(label)).Label(label).Size(30, 30).
		Center().Padding(0).Radius(6).Border(0, ui.Transparent)
	feedback(c, button, ui.Transparent, color).Children(func() {
		ui.Icon(c, icon).Size(16, 16)
	})
	return commandHint(c, button, label)
}

func (a *desktop) noteWindowView(c *ui.Context, w *floatingNote) {
	defer beginHints(c)()
	theme := workspaceTheme(c, a.appearance)
	c.SetTheme(theme)
	background, style := canvasNoteStyle(theme, w.color)
	ink := style.Colors.Text
	width, height := c.Size()
	errorText := w.errorText()
	editorHeight := height - noteWindowHeaderHeight - 2*canvasNotePadding
	if errorText != "" {
		editorHeight -= noteWindowErrorHeight
	}
	ui.Column(c).Fill().Radius(8).Clip().Background(background).
		Border(1, background.Mix(ink, .26)).Children(func() {
		ui.Row(c).FillWidth().Height(noteWindowHeaderHeight).Shrink(0).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("drag")).Grow(1).FillHeight().DragWindow().Cursor(ui.CursorGrab).Label("拖动便签窗口")
			noteWindowButton(c, noteWindowColorGlyph, "便签颜色", ink).Bind(&w.colorButton).Menu(func(m *ui.Menu) {
				a.noteWindowColorMenu(m, w)
			})
			pin, label := noteWindowPinGlyph, "置顶"
			if w.record.Pinned {
				pin, label = noteWindowUnpinGlyph, "取消置顶"
			}
			noteWindowButton(c, pin, label, ink).OnClick(func() { a.toggleNoteWindowPin(w) })
			noteWindowButton(c, icons["canvas"], "回到画布", ink).OnClick(func() { a.revealNoteWindowCanvas(w) })
			noteWindowButton(c, icons["close"], "关闭便签窗口", ink).Bind(&w.closeButton).OnClick(func() { a.CloseNoteWindow(w.record.NodeID) })
		})
		w.edit.input.View(c.Key("editor"), width-2*canvasNotePadding, max(1, editorHeight), style).
			Margin(canvasNotePadding, canvasNotePadding, canvasNotePadding, canvasNotePadding)
		if runtime.GOOS == "windows" {
			a.noteWindowResizeGrip(c, w, width, height, ink)
		}
		if errorText != "" {
			ui.Row(c.Key("save-error")).Role(ui.RoleStatus).Label("便签未保存").FillWidth().Height(noteWindowErrorHeight).
				Padding(0, 6).Gap(4).AlignItems(ui.Center).Children(func() {
				flatTip(c, ui.Text(c, errorText).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(ink), errorText)
				noteWindowButton(c, icons["refresh"], "重试保存便签", ink).OnClick(func() { a.retryNoteWindow(w) })
			})
		}
	})
}

// NSGo's transparent Windows popup has no system sizing border.
func (a *desktop) noteWindowResizeGrip(c *ui.Context, w *floatingNote, width, height float32, ink ui.Color) {
	const grip = 14
	ui.Box(c.Key("resize")).Absolute().Bottom(0).Right(0).Size(grip, grip).
		Cursor(ui.CursorNwseResize).Label("调整便签窗口大小").HandleInput(func(event ui.InputEvent) bool {
		if a.closing || w.closing {
			return false
		}
		switch event.Kind {
		case ui.InputPointerDown:
			w.resizeAt = &Point{float64(grip - event.X), float64(grip - event.Y)}
		case ui.InputPointerMove:
			if w.resizeAt != nil {
				w.win.SetFrame(core.WindowFrame{
					Width:  core.Points(max(noteWindowMinWidth, float64(width-grip+event.X)+w.resizeAt.X)),
					Height: core.Points(max(noteWindowMinHeight, float64(height-grip+event.Y)+w.resizeAt.Y)),
				})
			}
		case ui.InputPointerUp:
			w.resizeAt = nil
		}
		return true
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W, r.Y+r.H
		for _, span := range [...]float32{6, 10} {
			p.StrokePolyline([][2]float32{{x - span, y - 3}, {x - 3, y - span}}, 1, ink)
		}
	})
}

func (w *floatingNote) errorText() string {
	switch {
	case w.edit.err != nil:
		return "便签未保存：" + w.edit.err.Error()
	case w.frameError != nil:
		return "窗口状态未保存：" + w.frameError.Error()
	case w.edit.canvas.saveError != "":
		return "画布未保存：" + w.edit.canvas.saveError
	}
	return ""
}

func (a *desktop) retryNoteWindow(w *floatingNote) {
	if a.placePendingNoteWindow(w) != nil {
		return
	}
	a.saveNoteWindowFrame(w)
	a.afterNoteSessionCommit(w.edit, func(err error) {
		if err == nil && w.edit.canvas.saveError != "" {
			a.saves.Put(w.edit.canvas)
		}
		a.invalidateNoteWindow(w.record.NodeID)
	})
}

func (a *desktop) toggleNoteWindowPin(w *floatingNote) {
	if a.closing {
		return
	}
	w.record.Pinned = !w.record.Pinned
	w.win.SetFloating(w.record.Pinned)
	w.frameDirty = true
	a.saveNoteWindowFrame(w)
}

func (a *desktop) noteWindowColorMenu(m *ui.Menu, w *floatingNote) {
	labels := [...]string{"奶黄", "玫瑰", "薄荷", "天蓝", "薰衣草", "沙色", "石墨"}
	for i, swatch := range noteColors {
		if m.Item(labels[i]).Checked(w.color == swatch.Name).Chosen() {
			if a.closing {
				return
			}
			if w.edit.placing {
				w.color, w.edit.node.NoteColor = swatch.Name, swatch.Name
				a.rememberNoteWindowColor(swatch.Name)
			} else if n := w.edit.canvas.Node(w.record.NodeID); n != nil {
				a.setNoteWindowColor(*n, w.edit.canvas, swatch.Name)
			}
		}
	}
}

func (a *desktop) setNoteWindowColor(node Node, canvas *Editor, color string) {
	node.NoteColor = color
	if err := canvas.Edit(node); err != nil {
		a.message(err.Error())
		return
	}
	a.rememberNoteWindowColor(color)
}

func (a *desktop) rememberNoteWindowColor(color string) {
	if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", canvasNoteColorKey, color); err != nil {
		a.message("便签颜色偏好未保存：" + err.Error())
		return
	}
	a.notes.color = color
}

func (a *desktop) revealNoteWindowCanvas(w *floatingNote) {
	if a.closing || a.win == nil {
		return
	}
	e, id := w.edit.canvas, w.record.NodeID
	if e.Project.DeletedAt != "" || e.Node(id) == nil {
		return
	}
	a.chooseSession(e)
	clear(e.Selection)
	e.Selection[id] = true
	a.focusNodeID = id
	a.win.Show()
	a.win.Focus()
	a.canvas.Focus()
	a.win.Invalidate()
}

func (a *desktop) noteWindowContextMenu(m *ui.Menu, e *Editor, id string) {
	if a.IsNoteWindowOpen(id) {
		if m.Item("取消钉到桌面").Chosen() {
			a.CloseNoteWindow(id)
		}
	} else if m.Item("钉到桌面").Chosen() {
		if err := a.OpenNoteWindow(e, id); err != nil {
			a.message(err.Error())
		}
	}
}

func (a *desktop) setRestoreNoteWindows(enabled bool) {
	if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", noteWindowRestoreKey, enabled); err != nil {
		a.message(err.Error())
		return
	}
	a.noteWindows.skipRestore = !enabled
}
