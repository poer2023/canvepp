package main

import (
	"fmt"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func (a *desktop) createLibraryNote() {
	a.leaveNotesLibrary(func() {
		a.insertLibraryNote(NoteContent{Color: a.notes.color})
	})
}

func (a *desktop) insertLibraryNote(content NoteContent) {
	note, err := a.store.CreateNote(content)
	if err != nil {
		a.message("无法新建便签：" + err.Error())
		return
	}
	l := &a.notesLibrary
	l.filter, l.query, l.selected = int(noteLibraryAll), "", note.ID
	a.refreshNotesLibrary()
	if l.mode == noteLibraryList {
		if index := l.rowIndex(note.ID); index >= 0 {
			l.list[l.filter].ScrollTo(index, ui.Center)
		}
	}
	if edit := a.startLibraryNote(NoteListEntry{Note: note}); edit != nil {
		edit.input.Focus()
	}
}

func (a *desktop) noteLibraryActiveTools(c *ui.Context, item NoteListEntry) {
	icon, label := "note-pin", "钉到桌面"
	if item.Pinned {
		icon, label = "note-unpin", "取消钉到桌面"
	}
	disable(choiceIcon(c, icon, label, item.Pinned, func() { a.toggleLibraryNotePin(item.ID) }), a.notesLibrary.switching)
	disable(iconButton(c, "more", "便签操作", nil).Menu(func(m *ui.Menu) {
		a.noteLibraryMenu(c, m, item)
	}), a.notesLibrary.switching)
}

func (a *desktop) noteLibraryMenu(c *ui.Context, m *ui.Menu, item NoteListEntry) {
	if item.DeletedAt != "" {
		if m.Item("恢复便签").Chosen() {
			a.restoreLibraryNote(item)
		}
		if m.Item("永久删除便签…").Chosen() {
			a.requestLibraryPurge(item.ID)
		}
		return
	}
	pin := "钉到桌面"
	if item.Pinned {
		pin = "取消钉到桌面"
	}
	if m.Item(pin).Chosen() {
		a.toggleLibraryNotePin(item.ID)
	}
	var targets []*Editor
	for _, id := range a.order {
		if e := a.editors[id]; e != nil && e.Project.DeletedAt == "" {
			targets = append(targets, e)
		}
	}
	m.Submenu("放到画布", func(sub *ui.Menu) {
		for _, e := range targets {
			if sub.Item(e.Project.Name).Disabled(len(e.Project.Graph.Nodes) >= e.Project.nodeLimit()).Chosen() {
				a.placeLibraryNote(item.ID, e.Project.ID)
			}
		}
	}).Disabled(len(targets) == 0)
	if m.Item("复制为 Markdown").Chosen() {
		a.leaveNotesLibrary(func() {
			n, err := a.store.Note(item.ID)
			if err != nil {
				a.message(err.Error())
				return
			}
			c.WriteClipboard(notedoc.Parse(n.Body).ExportMarkdown())
			a.message("已复制便签")
		})
	}
	m.Separator()
	if m.Item("移入回收站").Chosen() {
		a.trashLibraryNote(item)
	}
}

func (a *desktop) changeLibraryNoteColor(id, color string) {
	edit := a.notes.library
	if edit == nil || edit.note.ID != id {
		return
	}
	a.CommitGlobalNoteEdit(func(err error) {
		if err == nil && a.notes.library == edit && !edit.ending && edit.note.Color != color {
			content := edit.note.Content()
			content.Color = color
			_, err = a.UpdateGlobalNote(id, edit.note.Revision, content)
			if err == nil {
				a.rememberNoteWindowColor(color)
			}
		}
		if err != nil {
			a.message("无法更改便签颜色：" + err.Error())
		}
	})
}

func (a *desktop) toggleLibraryNotePin(id string) {
	a.leaveNotesLibrary(func() {
		if a.noteWindows.open[id] != nil {
			a.CloseNoteWindow(id)
		} else if err := a.OpenGlobalNoteWindow(id); err != nil {
			a.message("无法钉到桌面：" + err.Error())
		}
	})
}

func (a *desktop) placeLibraryNote(id, projectID string) {
	a.leaveNotesLibrary(func() {
		e := a.editors[projectID]
		if e == nil || e.Project.DeletedAt != "" {
			a.message("目标画布暂不可用")
			return
		}
		v := e.View
		w, h := a.canvasW, a.canvasH
		if w <= 0 || h <= 0 {
			w, h = 760, 600
		}
		zoom := max(v.Zoom, .05)
		center := Point{(w/2 - v.X) / zoom, (h/2 - v.Y) / zoom}
		node, err := a.PlaceNoteOnCanvas(id, projectID, noteLibraryPlacement(e, center, currentNoteSize()))
		if err != nil {
			a.message("无法放到画布：" + err.Error())
			return
		}
		a.pushNoticeAction("已放到「"+e.Project.Name+"」", "canvas", "定位画布便签", func() {
			a.revealLibraryNote(id, projectID, node.ID)
		})
	})
}

func (a *desktop) revealLibraryNote(noteID, projectID, cardID string) {
	a.leaveNotesLibrary(func() {
		e := a.editors[projectID]
		if e == nil || e.Project.DeletedAt != "" {
			a.message("来源画布暂不可用")
			return
		}
		for _, n := range e.Project.Graph.Nodes {
			if n.isNote() && (cardID == "" || n.ID == cardID) && n.noteIdentity() == noteID && e.visible(n) {
				a.chooseSession(e)
				clear(e.Selection)
				e.Selection[n.ID] = true
				a.focusNodeID = n.ID
				a.canvas.Focus()
				return
			}
		}
		a.message("便签卡片已不在这张画布")
	})
}

func (a *desktop) trashLibraryNote(item NoteListEntry) {
	a.leaveNotesLibrary(func() {
		n, err := a.store.Note(item.ID)
		if err == nil {
			err = a.TrashGlobalNote(n.ID, n.Revision)
		}
		if err != nil {
			a.message("无法移入回收站：" + err.Error())
			return
		}
		deleted, err := a.store.Note(n.ID)
		if err != nil {
			a.message("已将「" + n.DisplayName() + "」移入回收站")
		} else {
			a.pushNoticeAction("已将「"+n.DisplayName()+"」移入回收站", "undo", "撤销移入回收站", func() {
				a.restoreLibraryNote(NoteListEntry{Note: deleted})
			})
		}
		if a.notesLibrary.selected == n.ID {
			a.notesLibrary.selected = ""
		}
	})
}

func (a *desktop) restoreLibraryNote(item NoteListEntry) {
	if err := a.RestoreGlobalNote(item.ID, item.Revision); err != nil {
		a.message("无法恢复便签：" + err.Error())
		return
	}
	if l := &a.notesLibrary; l.selected == item.ID && l.filter == int(noteLibraryTrash) {
		l.selected, l.purgeID, l.purgeOpen = "", "", false
	}
	a.message("已恢复「" + item.DisplayName() + "」")
}

func (a *desktop) requestLibraryPurge(id string) {
	a.leaveNotesLibrary(func() {
		l := &a.notesLibrary
		l.selected, l.purgeID, l.purgeOpen = id, id, true
	})
}

func (a *desktop) noteLibraryTrashTools(c *ui.Context, item NoteListEntry) {
	l := &a.notesLibrary
	iconButton(c, "undo", "恢复便签", func() { a.restoreLibraryNote(item) })
	anchor := iconButton(c, "trash", "永久删除便签…", func() { a.requestLibraryPurge(item.ID) })
	if l.purgeID != item.ID {
		return
	}
	ui.PopoverBase(c, anchor, &l.purgeOpen, func(panel ui.Element) {
		toolSurface(c, panel, 8).Margin(3, 0, 0, 0)
		ui.Column(c).Width(278).Padding(12).Gap(8).Children(func() {
			name := item.DisplayName()
			flatTip(c, ui.Text(c, "永久删除「"+name+"」？").FontSize(14).Bold().MaxLines(2).TextColor(c.Theme().Text), name)
			ui.Textf(c, "将删除便签及其在 %d 张画布上的卡片，无法恢复。", len(item.Canvases)).
				FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
				iconButton(c, "close", "取消", func() { l.purgeOpen = false }).AutoFocus()
				settingsButton(c, "永久删除", func() {
					if !l.purgeOpen || l.purgeID != item.ID {
						return
					}
					if err := a.PurgeGlobalNote(item.ID, item.Revision); err != nil {
						a.message(fmt.Sprintf("无法永久删除「%s」：%s", name, err))
						return
					}
					l.selected, l.purgeID, l.purgeOpen = "", "", false
					a.message("已永久删除「" + name + "」")
				}).TextColor(c.Theme().Danger)
			})
		})
	})
}
