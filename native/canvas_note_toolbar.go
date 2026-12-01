package main

import ui "canvepp/native/internal/nsview"

const canvasNoteToolbarButtons = 5

var (
	noteDesktopGlyph       = glyph(`<path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect width="10" height="7" x="12" y="13" rx="2"/>`)
	noteDesktopActiveGlyph = glyph(`<path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect width="10" height="7" x="12" y="13" rx="2" fill="currentColor"/>`)
)

func init() {
	icons["note-pin"], icons["note-unpin"] = noteDesktopGlyph, noteDesktopActiveGlyph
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
		edit := iconButton(c, "edit", "编辑便签", func() {
			if node := e.Node(n.ID); node != nil {
				a.beginCanvasNote(*node, false, nil)
			}
		})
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
			edit,
			picker,
			a.canvasNotePinButton(c, e, n.ID),
			disable(layoutLockButton(c, locked, label, func() { e.toggleNodeLock(n.ID) }), e.Project.LayoutLocked),
			iconButton(c, "trash", "删除便签", func() {
				e.selectNodes(false, n.ID)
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
	t := c.Theme()
	note := Note{ID: n.noteIdentity(), Color: noteSwatch(a.editor.resolvedNote(*n).NoteColor).Name}
	if a.editor.store != nil {
		saved, _ := a.editor.store.Note(note.ID)
		note.SkinOverride = saved.SkinOverride
	}
	return a.noteAppearancePicker(c, note, noteToolSurface{Background: t.Surface, Ink: t.Text, chrome: true}, false,
		func(color string) { a.changeCanvasNoteColor(n, color) },
		func(override string) { a.changeCanvasNoteSkin(n, override) })
}

func (a *desktop) changeCanvasNoteSkin(n *Node, override string) {
	canvas, card := a.editor, *n
	if !card.isNote() || card.NoteID == "" || !canvas.visible(card) {
		return
	}
	a.claimNoteEdit(card.NoteID, nil, func(err error) {
		if err == nil {
			note, loadErr := a.store.Note(card.NoteID)
			err = loadErr
			if err == nil && canvas.Node(card.ID) != nil && note.SkinOverride != override {
				content := note.Content()
				content.SkinOverride = override
				_, err = a.updateGlobalNote(note.ID, note.Revision, content, nil, func(delta NoteDelta) {
					delta.CardID = card.ID
					canvas.recordNoteDelta(delta, nil)
				})
			}
		}
		if err != nil {
			a.message("便签皮肤未保存：" + err.Error())
		}
	})
}

func (a *desktop) changeCanvasNoteColor(n *Node, color string) {
	canvas, node := a.editor, *n
	if !node.isNote() || !canvas.visible(node) {
		return
	}
	a.claimNoteEdit(node.noteIdentity(), nil, func(err error) {
		if err != nil {
			a.message(err.Error())
			return
		}
		current := canvas.Node(node.ID)
		if current == nil || !canvas.visible(*current) {
			return
		}
		updated := canvas.resolvedNote(*current)
		if updated.NoteColor != color {
			updated.NoteColor = color
			if err := canvas.Edit(updated); err != nil {
				a.message(err.Error())
				return
			}
			a.rememberNoteWindowColor(color)
		}
	})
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
