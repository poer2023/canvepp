package main

import ui "canvepp/native/internal/nsview"

const canvasNoteToolbarButtons = 4

func init() {
	icons["note-pin"], icons["note-unpin"] = noteWindowPinGlyph, noteWindowUnpinGlyph
}

// Labels are in noteColors order.
var canvasNoteColorLabels = [...]string{"奶油黄", "玫瑰粉", "薄荷绿", "天空蓝", "薰衣草紫", "浅沙色", "石墨灰"}

func (a *desktop) selectedNoteToolbarNode() *Node {
	if len(a.editor.Selection) == 1 {
		for id := range a.editor.Selection {
			if n := a.editor.Node(id); n != nil && n.isNote() && a.editor.visible(*n) && !a.isEditingCanvasNote(a.editor, id) {
				return n
			}
		}
	}
	return nil
}

func (a *desktop) focusSelectedNoteToolbar() bool {
	n := a.selectedNoteToolbarNode()
	if n == nil || a.gesture != "" || a.panelDragging || a.nodeToolbar(*n).W == 0 {
		return false
	}
	a.hover, a.notes.toolbarFocus = n.ID, n.ID
	return true
}

func (a *desktop) noteHoverToolbar(c *ui.Context, canvas ui.Element, n *Node, r ui.Rect) {
	e := a.editor
	bar := a.chromeSurface(c, ui.Row(c.Key("note-toolbar:"+n.ID)), 8).
		Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Padding(5).Gap(4).Label("便签工具栏")
	seekFocus := a.notes.toolbarFocus == n.ID
	if seekFocus {
		a.notes.toolbarFocus = ""
	}
	overTools := bar.Hovered() || seekFocus
	bar.Children(func() {
		picker, open := a.canvasNoteColorMenu(c, n)
		if seekFocus {
			var handle ui.Handle
			picker.Bind(&handle)
			handle.Focus()
		}
		locked := e.positionLocked(n)
		label := lockAction("便签位置", locked)
		if e.Project.LayoutLocked {
			label = "画布布局已锁定"
		}
		buttons := [...]ui.Element{
			picker,
			a.canvasNotePinButton(c, e, n.ID),
			disable(layoutLockButton(c, locked, label, func() { e.toggleNodeLock(n.ID) }), e.Project.LayoutLocked),
			iconButton(c, "trash", "删除便签", func() {
				clear(e.Selection)
				e.Selection[n.ID] = true
				a.moveSelectionToTrash()
				a.canvas.Focus()
			}),
		}
		overTools = overTools || open
		for _, button := range buttons {
			overTools = overTools || button.Hovered() || button.FocusVisible()
		}
	})
	a.dismissNodeToolbar(c, canvas, bar, n, r, overTools)
}

func (a *desktop) canvasNoteColorMenu(c *ui.Context, n *Node) (ui.Element, bool) {
	const label = "便签颜色"
	t := c.Theme()
	before := noteSwatch(a.editor.resolvedNote(*n).NoteColor).Name
	selected := before
	sel := ui.SelectBase(c.Key(label), &selected)
	if selected != before {
		a.changeCanvasNoteColor(n, selected)
	}
	trigger := sel.Trigger.Label(label).Size(30, 30).Center().Radius(6)
	feedback(c, trigger, ui.Transparent, t.Text).Children(func() {
		fill, _ := notePalette(selected, t.Dark)
		ui.Box(c).Size(16, 16).Radius(8).Background(ui.Hex(fill)).Border(1, t.TextMuted)
	})
	open := false
	sel.Popup(func(panel ui.Element) {
		open = true
		a.chromeSurface(c, panel, 7).Label(label+"菜单").Width(126).Padding(4).Margin(4, 0, 0)
		for i, color := range noteColors {
			chosen := color.Name == selected
			name := canvasNoteColorLabels[i]
			item := sel.Item(color.Name).Role(ui.RoleMenuItemRadio).Label(name).Selected(chosen).
				FillWidth().Height(28).Padding(0, 8).Gap(7).Radius(5).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if item.Highlighted() {
				item.Background(t.SurfaceHover)
			}
			item.TextColor(menuText(c, chosen)).Children(func() {
				fill, _ := notePalette(color.Name, t.Dark)
				ui.Box(c).Size(14, 14).Shrink(0).Radius(7).Background(ui.Hex(fill)).Border(1, t.TextMuted)
				ui.Text(c, name).Grow(1).SingleLine().FontSize(12)
				if chosen {
					uiIcon(c, "check", 13)
				}
			})
		}
	})
	if !open {
		commandHint(c, trigger, label)
	}
	return trigger, open
}

func (a *desktop) changeCanvasNoteColor(n *Node, color string) {
	if !n.isNote() || !a.editor.visible(*n) || a.noteEditBusy(n.noteIdentity()) {
		return
	}
	current := a.editor.resolvedNote(*n)
	if current.NoteColor == color {
		return
	}
	updated := current
	updated.NoteColor = color
	if err := a.editor.Edit(updated); err != nil {
		a.message(err.Error())
		return
	}
	a.notes.color = color
	if a.store != nil {
		if _, err := a.store.DB.Exec(`INSERT INTO native_meta VALUES(?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, canvasNoteColorKey, color); err != nil {
			a.message("便签颜色偏好未保存：" + err.Error())
		}
	}
}

func (a *desktop) canvasNotePinButton(c *ui.Context, e *Editor, id string) ui.Element {
	noteID := id
	if n := e.Node(id); n != nil {
		noteID = n.noteIdentity()
	}
	if a.IsNoteWindowOpen(noteID) {
		return choiceIcon(c, "note-unpin", "取消钉到桌面", true, func() { a.CloseNoteWindow(noteID) })
	}
	return iconButton(c, "note-pin", "钉到桌面", func() {
		if err := a.OpenNoteWindow(e, id); err != nil {
			a.message(err.Error())
		}
	})
}
