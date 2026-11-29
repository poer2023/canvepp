package main

import (
	"runtime"
	"strings"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	noteWindowHeaderHeight = 36
	noteWindowStatusHeight = 30
)

var (
	noteWindowPinGlyph   = glyph(`<path d="m16 3 5 5-4 1-3 4v4l-2 2-7-7 2-2h4l4-3 1-4zM9 15l-6 6"/>`)
	noteWindowUnpinGlyph = glyph(`<path d="m16 3 5 5-4 1-2 3m-3 7-7-7 2-2h3m-1 5-6 6M3 3l18 18"/>`)
	noteDesktopGlyph     = glyph(`<path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect width="10" height="7" x="12" y="13" rx="2"/>`)
	noteWindowColorGlyph = glyph(`<circle cx="12" cy="12" r="7"/>`)
)

func noteToolButton(c *ui.Context, icon *ui.SVG, label string, surface noteToolSurface, selected, disabled bool) ui.Element {
	button := ui.ButtonBase(c.Key(label)).Label(label).Selected(selected).Size(30, 30).
		Center().Padding(0).Radius(6).Border(0, ui.Transparent)
	ink := surface.Ink
	if surface == (noteToolSurface{}) {
		base := ui.Transparent
		if selected {
			base = c.Theme().SurfacePressed
		}
		feedback(c, button, base, c.Theme().Text)
	} else {
		base := ui.Transparent
		switch {
		case disabled:
			ink = surface.Background.Mix(ink, .48)
		case button.Pressed():
			base = surface.Background.Mix(ink, .26)
		case selected:
			base = surface.Background.Mix(ink, .19)
		case button.Hovered() || button.FocusVisible():
			base = surface.Background.Mix(ink, .12)
		}
		button.Background(base).TextColor(ink).Cursor(ui.CursorPointer)
	}
	disable(button, disabled).Children(func() { ui.Icon(c, icon).Size(16, 16) })
	return commandHint(c, button, label)
}

func (a *desktop) noteBodyTakeover(c *ui.Context, edit *noteEditSession, area ui.Rect) {
	focus := func() { a.useNoteEditor(edit, edit.input.Focus) }
	if edit.tools.editor.FocusWithin() {
		c.DesktopScope().Post(func() {
			if edit.passive && edit.tools.editor.FocusWithin() {
				edit.input.Blur()
				focus()
			}
		})
	}
	button := ui.ButtonBase(c.Key("edit-note-body")).Label("编辑便签正文").Absolute().Size(area.W, area.H).
		Left(area.X).Top(area.Y).Border(0, ui.Transparent).Background(ui.Transparent).Cursor(ui.CursorPointer)
	link := ui.Local(button, "pressed-link", func() string { return "" })
	button.HandleInput(func(event ui.InputEvent) bool {
		if event.Kind == ui.InputPointerDown && event.Button == 0 {
			*link = edit.input.LinkAt(event.X, event.Y)
		} else if event.Kind == ui.InputKeyDown {
			*link = ""
		}
		return false
	}).OnClick(func() {
		if *link != "" {
			dest := *link
			*link = ""
			a.openNoteLink(edit.tools.scope, edit.node.noteIdentity(), dest, func(err error) { a.message(err.Error()) })
		} else {
			focus()
		}
	})
}

func (a *desktop) noteWindowHistoryMenu(m *ui.Menu, w *floatingNote) {
	if m.Item("撤销").Disabled(len(w.history.undo) == 0).Chosen() {
		a.useNoteEditor(w.edit, func() { a.changeNoteSessionHistory(w.edit, false) })
	}
	if m.Item("重做").Disabled(len(w.history.redo) == 0).Chosen() {
		a.useNoteEditor(w.edit, func() { a.changeNoteSessionHistory(w.edit, true) })
	}
}

func (a *desktop) noteWindowView(c *ui.Context, w *floatingNote) {
	defer beginHints(c)()
	theme := workspaceTheme(c, a.appearance)
	c.SetTheme(theme)
	background, style := canvasNoteStyle(theme, w.color)
	ink := style.Colors.Text
	width, height := c.Size()
	edit := w.edit
	if edit.passive {
		a.syncPassiveNote(edit, edit.note)
	}
	errorText, status := w.errorText(), "已保存"
	owner := a.noteEditOwner(w.record.NoteID)
	retry := errorText != "" || owner != nil && owner.err != nil
	if errorText == "" && retry {
		errorText = owner.err.Error()
	}
	switch {
	case retry:
		status = "保存失败"
	case edit.historyError != nil:
		errorText, status = edit.historyError.Error(), "便签状态"
	case owner != nil && owner.saving():
		status = "保存中"
	case edit.placing:
		status = "未保存"
	}
	header := noteToolSurface{Background: background, Ink: ink}
	editorHeight := max(1, height-noteWindowHeaderHeight-noteToolHeight-noteWindowStatusHeight-2*canvasNotePadding)
	ui.Column(c).Fill().Radius(8).Clip().Background(background).
		Border(1, background.Mix(ink, .26)).Children(func() {
		ui.Row(c).FillWidth().Height(noteWindowHeaderHeight).Shrink(0).Padding(0, 4).AlignItems(ui.Center).
			DragWindow().Cursor(ui.CursorGrab).Children(func() {
			ui.Box(c.Key("drag")).Width(14).Shrink(0).FillHeight().DragWindow().Cursor(ui.CursorGrab).
				Label("拖动便签窗口").ContextMenu(func(m *ui.Menu) { a.noteWindowHistoryMenu(m, w) })
			a.noteWindowTitle(c, w, ink)
			noteToolButton(c, noteWindowColorGlyph, "便签颜色", header, false, edit.ending).Bind(&w.colorButton).Menu(func(m *ui.Menu) {
				a.noteWindowColorMenu(m, w)
			})
			pin, label := noteWindowPinGlyph, "置顶"
			if w.record.Pinned {
				pin, label = noteWindowUnpinGlyph, "取消置顶"
			}
			noteToolButton(c, pin, label, header, w.record.Pinned, false).OnClick(func() { a.toggleNoteWindowPin(w) })
			e, _ := a.noteWindowCard(w.record.NoteID, edit.canvas, edit.node.ID)
			noteToolButton(c, icons["canvas"], "回到画布", header, false, e == nil).OnClick(func() { a.revealNoteWindowCanvas(w) })
			noteToolButton(c, icons["close"], "关闭便签窗口", header, false, false).Bind(&w.closeButton).OnClick(func() { a.CloseNoteWindow(w.record.NoteID) })
		})
		ui.Column(c.Key("body")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			a.NoteToolbar(c, edit, width-8, func(color string) { a.applyNoteWindowColor(w, color) },
				tintedNoteToolSurface(background, ink)).Margin(0, 4, 0, 4)
			area := ui.Rect{X: canvasNotePadding, Y: noteToolHeight + canvasNotePadding, W: width - 2*canvasNotePadding, H: editorHeight}
			a.NoteEditor(c.Key("editor"), edit, area.W, area.H, style).
				Margin(canvasNotePadding, canvasNotePadding, canvasNotePadding, canvasNotePadding)
			if edit.passive {
				a.noteBodyTakeover(c, edit, area)
			} else {
				a.NoteEditorOverlays(c, edit, width, editorHeight+noteToolHeight+2*canvasNotePadding, area)
			}
		})
		ui.Row(c.Key("note-window-status")).Role(ui.RoleStatus).Label(status).FillWidth().Height(noteWindowStatusHeight).
			Shrink(0).Padding(0, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			label := status
			if errorText != "" {
				label += " · " + errorText
			}
			flatTip(c, ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(ink), label)
			if retry {
				noteToolButton(c, icons["refresh"], "重试保存便签", header, false, false).OnClick(func() {
					if edit.passive && w.errorText() == "" && owner != nil {
						a.afterNoteSessionCommit(owner, func(error) { a.refreshNotePreview(owner) })
					} else {
						a.retryNoteWindow(w)
					}
				})
			} else {
				ui.Textf(c, "%d 字", w.characterCount()).FontSize(11).TextColor(ink)
			}
		})
		if runtime.GOOS == "windows" {
			a.noteWindowResizeGrip(c, w, width, height, ink)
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
			a.useNoteEditor(w.edit, func() { a.applyNoteWindowColor(w, swatch.Name) })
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
	a.notes.color = color
	if a.store != nil {
		if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", canvasNoteColorKey, color); err != nil {
			a.message("便签颜色偏好未保存：" + err.Error())
		}
	}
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
		name := a.noteWithLiveBody(edit.note).DisplayName()
		title := ui.Row(c.Key("title")).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Center).
			Focusable().Label("便签标题").Description(name).Cursor(ui.CursorGrab)
		if w.titleDrag.active {
			title.Cursor(ui.CursorGrabbing)
		}
		begin := func() {
			a.useNoteEditor(edit, func() {
				value := edit.note.Title
				edit.tools.title = &value
			})
		}
		scope := c.DesktopScope()
		title.HandleInput(func(event ui.InputEvent) bool {
			return w.titleDrag.handle(event, begin, func(dx, dy float32) {
				frame := scope.Env().WindowFrame()
				scope.SetWindowFrame(core.WindowFrame{X: frame.X + core.Points(dx), Y: frame.Y + core.Points(dy), Move: true})
			})
		}).ContextMenu(func(m *ui.Menu) { a.noteWindowHistoryMenu(m, w) }).OnKeyDown(func(event core.KeyEvent) bool {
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
	submit := func(focusBody bool) {
		if edit.ending || edit.tools.title != value {
			return
		}
		if edit.placing {
			title := strings.TrimSpace(*value)
			if title != "" && !a.placeFloatingNote(w, "", title) {
				return
			}
		}
		a.afterNoteSessionCommit(edit, func(err error) {
			if err == nil && edit.tools.title == value && strings.TrimSpace(*value) == edit.note.Title {
				edit.tools.title = nil
				if focusBody {
					edit.input.Focus()
				}
			}
			a.refreshNotePreview(edit)
		})
	}
	field := ui.TextInput(c.Key("title-input"), value).Label("编辑便签标题").Placeholder("便签标题").
		Grow(1).MinWidth(0).Height(27).Padding(3, 5).FontSize(12).TextColor(ink).AutoFocus().
		OnChange(func() { a.scheduleNoteAutosave(edit) }).OnBlur(func() { submit(false) }).OnSubmit(func() { submit(true) }).
		OnTextKey(func(key ui.TextKey) bool {
			submit(true)
			return true
		}, "escape", "mod+enter")
	disable(field, edit.ending || w.closing)
}

type noteTitleDrag struct {
	at              ui.Point
	active, pressed bool
}

func (drag *noteTitleDrag) handle(event ui.InputEvent, rename func(), move func(dx, dy float32)) bool {
	switch event.Kind {
	case ui.InputPointerDown:
		if event.Button != 0 {
			return false
		}
		*drag = noteTitleDrag{at: ui.Point{X: event.PageX, Y: event.PageY}, pressed: event.Clicks != 2}
		if event.Clicks == 2 {
			rename()
		}
	case ui.InputPointerMove:
		if !drag.pressed {
			return false
		}
		dx, dy := event.PageX-drag.at.X, event.PageY-drag.at.Y
		if !drag.active && dx*dx+dy*dy < 9 {
			return false
		}
		drag.active = true
		move(dx, dy)
	case ui.InputPointerUp:
		*drag = noteTitleDrag{}
	default:
		return false
	}
	return true
}
