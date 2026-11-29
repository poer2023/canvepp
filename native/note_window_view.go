package main

import (
	"runtime"
	"strings"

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
	status := "便签未保存"
	if errorText == "" && w.edit.historyError != nil {
		errorText, status = w.edit.historyError.Error(), "便签撤销状态"
	}
	editorHeight := height - noteWindowHeaderHeight - noteToolHeight - 2*canvasNotePadding
	if errorText != "" {
		editorHeight -= noteWindowErrorHeight
	}
	ui.Column(c).Fill().Radius(8).Clip().Background(background).
		Border(1, background.Mix(ink, .26)).Children(func() {
		ui.Row(c).FillWidth().Height(noteWindowHeaderHeight).Shrink(0).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("drag")).Width(14).Shrink(0).FillHeight().DragWindow().Cursor(ui.CursorGrab).Label("拖动便签窗口").ContextMenu(func(m *ui.Menu) {
				if m.Item("撤销").Disabled(len(w.history.undo) == 0).Chosen() {
					a.changeNoteSessionHistory(w.edit, false)
				}
				if m.Item("重做").Disabled(len(w.history.redo) == 0).Chosen() {
					a.changeNoteSessionHistory(w.edit, true)
				}
			})
			a.noteWindowTitle(c, w, ink)
			noteWindowButton(c, noteWindowColorGlyph, "便签颜色", ink).Bind(&w.colorButton).Menu(func(m *ui.Menu) {
				a.noteWindowColorMenu(m, w)
			})
			pin, label := noteWindowPinGlyph, "置顶"
			if w.record.Pinned {
				pin, label = noteWindowUnpinGlyph, "取消置顶"
			}
			noteWindowButton(c, pin, label, ink).OnClick(func() { a.toggleNoteWindowPin(w) })
			e, _ := a.noteWindowCard(w.record.NoteID, w.edit.canvas, w.edit.node.ID)
			disable(noteWindowButton(c, icons["canvas"], "回到画布", ink).OnClick(func() { a.revealNoteWindowCanvas(w) }), e == nil)
			noteWindowButton(c, icons["close"], "关闭便签窗口", ink).Bind(&w.closeButton).OnClick(func() { a.CloseNoteWindow(w.record.NoteID) })
		})
		ui.Column(c.Key("body")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			a.NoteToolbar(c, w.edit, width-8, func(color string) { a.applyNoteWindowColor(w, color) }, noteToolSurface{}).Margin(0, 4, 0, 4)
			area := ui.Rect{X: canvasNotePadding, Y: noteToolHeight + canvasNotePadding, W: width - 2*canvasNotePadding, H: editorHeight}
			a.NoteEditor(c.Key("editor"), w.edit, area.W, area.H, style).
				Margin(canvasNotePadding, canvasNotePadding, canvasNotePadding, canvasNotePadding)
			a.NoteEditorOverlays(c, w.edit, width, editorHeight+noteToolHeight+2*canvasNotePadding, area)
		})
		if runtime.GOOS == "windows" {
			a.noteWindowResizeGrip(c, w, width, height, ink)
		}
		if errorText != "" {
			ui.Row(c.Key("save-error")).Role(ui.RoleStatus).Label(status).FillWidth().Height(noteWindowErrorHeight).
				Padding(0, 6).Gap(4).AlignItems(ui.Center).Children(func() {
				flatTip(c, ui.Text(c, errorText).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(ink), errorText)
				if status == "便签未保存" {
					noteWindowButton(c, icons["refresh"], "重试保存便签", ink).OnClick(func() { a.retryNoteWindow(w) })
				}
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
	case w.edit.canvas != nil && w.edit.canvas.saveError != "":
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
		if err == nil && w.edit.canvas != nil && w.edit.canvas.saveError != "" {
			a.saves.Put(w.edit.canvas)
		}
		a.invalidateNoteWindow(w.record.NoteID)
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
	for i, swatch := range noteColors {
		if m.Item(noteColorLabels[i]).Checked(w.color == swatch.Name).Chosen() {
			a.applyNoteWindowColor(w, swatch.Name)
		}
	}
}

func (a *desktop) applyNoteWindowColor(w *floatingNote, color string) {
	if a.closing {
		return
	}
	if w.edit.placing {
		w.color, w.edit.node.NoteColor = color, color
		a.rememberNoteWindowColor(color)
	} else {
		a.setFloatingNoteColor(w, color)
	}
}

func (a *desktop) setFloatingNoteColor(w *floatingNote, color string) {
	edit := w.edit
	content := edit.note.Content()
	content.Color = color
	old, next, err := a.store.changeNote(edit.note.ID, content, edit.note.Revision, nil, nil)
	if err != nil {
		a.message(err.Error())
		return
	}
	if old != next {
		w.history.push(NoteDelta{NoteID: old.ID, Before: old.Content(), After: next.Content()})
		edit.note = next
		a.refreshGlobalNote(next.ID)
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
	e, n := a.noteWindowCard(w.record.NoteID, w.edit.canvas, w.edit.node.ID)
	if e == nil {
		return
	}
	id := n.ID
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
	noteID := id
	if n := e.Node(id); n != nil {
		noteID = n.noteIdentity()
	}
	if a.IsNoteWindowOpen(noteID) {
		if m.Item("取消钉到桌面").Chosen() {
			a.CloseNoteWindow(noteID)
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

func (a *desktop) noteWindowTitle(c *ui.Context, w *floatingNote, ink ui.Color) {
	edit := w.edit
	if edit.tools.title == nil {
		name := edit.note.DisplayName()
		title := ui.Row(c.Key("title")).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Center).
			Focusable().Label("便签标题").Description(name).Cursor(ui.CursorPointer)
		begin := func() {
			if !edit.tools.busy {
				value := edit.note.Title
				edit.tools.title = &value
			}
		}
		title.HandleInput(func(event ui.InputEvent) bool {
			if event.Kind == ui.InputPointerDown && event.Button == 0 && event.Clicks == 2 {
				begin()
				return true
			}
			return false
		}).OnKeyDown(func(event core.KeyEvent) bool {
			if event.Key == "enter" {
				begin()
				return true
			}
			return false
		}).Children(func() {
			ui.Text(c, name).SingleLine().MinWidth(0).FontSize(12).TextColor(ink).IgnoreInput(true)
		})
		commandHint(c, title, "双击重命名便签")
		return
	}
	value := edit.tools.title
	cancel := func() {
		edit.tools.title = nil
		edit.input.Focus()
	}
	c.OnShortcut(0, ui.KeyEscape, cancel)
	submit := func() {
		if edit.tools.titleBusy || edit.tools.title == nil {
			return
		}
		if edit.placing {
			title := strings.TrimSpace(*value)
			if title == "" || a.placeFloatingNote(w, "", title) {
				cancel()
			}
			return
		}
		edit.tools.titleBusy = true
		a.afterNoteSessionCommit(edit, func(err error) {
			edit.tools.titleBusy = false
			if !a.noteSessionLive(edit) || edit.tools.title != value {
				return
			}
			if err == nil {
				content := edit.note.Content()
				content.Title = strings.TrimSpace(*value)
				_, err = a.UpdateGlobalNote(edit.note.ID, edit.note.Revision, content)
			}
			if err == nil {
				cancel()
			} else {
				a.noteToolError(edit, "便签标题未保存", err)
			}
			a.invalidateNoteTools(edit)
		})
	}
	ui.TextInput(c.Key("title-input"), value).Label("编辑便签标题").Placeholder("便签标题").
		Grow(1).MinWidth(0).Height(27).Padding(3, 5).FontSize(12).TextColor(ink).AutoFocus().OnSubmit(submit).
		OnTextKey(func(ui.TextKey) bool { cancel(); return true }, "escape")
}
