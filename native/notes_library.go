package main

import (
	"slices"
	"strings"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
)

var noteLibraryModeLabels = [...]string{"列表", "日历", "关系图"}

var noteLibrarySortLabels = []string{"最近更新", "创建时间", "标题"}
var noteLibraryFilterLabels = []string{"全部", "未放到画布", "已钉到桌面", "回收站"}

func (a *desktop) notesLibraryPage(c *ui.Context) {
	l := &a.notesLibrary
	a.loadNoteLibraryMode()
	a.refreshNotesLibrary()
	ui.Column(c.Key(allNotes)).Fill().Radius(10).Clip().Background(c.Theme().Background).Label(allNotes).Children(func() {
		pageHeader(c, allNotes, "返回当前画布", func() { a.openWorkspace("画布") }, func() {
			w, _ := c.Size()
			searchWidth := min(float32(164), max(float32(76), w-a.sidebarWidth()-360))
			if quietSearch(c, &l.query, &l.search, "搜索全部便签", "搜索便签", searchWidth) {
				l.list[l.filter].ScrollTo(0, ui.Start)
			}
			if sortMenu(c, "全部便签排序", &l.sort, noteLibrarySortLabels) {
				l.list[l.filter].ScrollTo(0, ui.Start)
			}
			disable(iconButton(c, "plus", "新建便签", a.createLibraryNote), l.switching)
			disable(iconButton(c, "board", "便签视图", nil, "视图："+noteLibraryModeLabels[l.mode]), l.switching).Menu(func(m *ui.Menu) {
				for i, title := range noteLibraryModeLabels {
					mode := noteLibraryMode(i)
					if m.Item(title).Radio(l.mode == mode).Chosen() {
						a.changeNoteLibraryMode(mode)
					}
				}
				m.Separator()
				if m.Item("导出便签为 Markdown…").Disabled(l.export.busy || l.switching).Chosen() {
					a.exportLibraryNotes()
				}
			})
		})
		if l.export.busy {
			a.noteLibraryStatus(c, "正在导出便签…", "")
		} else if l.export.failed {
			a.noteLibraryStatus(c, "导出失败", l.export.message)
		}
		if l.loadErr != nil {
			ui.Column(c).Fill().Center().Gap(8).Children(func() {
				a.noteLibraryStatus(c, "无法读取便签", l.loadErr.Error())
				iconButton(c, "refresh", "重试读取便签", func() { l.cache.init = false })
			})
			return
		}
		switch l.mode {
		case noteLibraryCalendar:
			a.noteLibraryAlternateView(c, a.noteLibraryCalendarView)
		case noteLibraryGraph:
			a.noteLibraryAlternateView(c, a.noteLibraryGraphView)
		default:
			a.noteLibraryListView(c)
		}
	})
}

func (a *desktop) noteLibraryListView(c *ui.Context) {
	l := &a.notesLibrary
	if l.selected == "" && len(l.entries) > 0 && !l.switching {
		l.selected = l.entries[0].ID
	}
	w, _ := c.Size()
	width := min(float32(310), max(float32(198), (w-a.sidebarWidth()-contentInset)*.35))
	a.noteLibraryPanes(c, width, func() { a.noteLibraryRows(c) })
}

func (a *desktop) noteLibraryAlternateView(c *ui.Context, view func(*ui.Context)) {
	w, _ := c.Size()
	available := w - a.sidebarWidth() - contentInset - 2*pageInset
	width := min(max(320, available*.60), max(320, available-232))
	a.noteLibraryPanes(c, width, func() {
		l := &a.notesLibrary
		if l.filter == int(noteLibraryTrash) {
			a.noteLibraryViewEmpty(c, "trash", "请切换到列表查看便签回收站")
		} else if len(l.entries) == 0 && (strings.TrimSpace(l.query) != "" || l.filter != int(noteLibraryAll)) {
			a.noteLibraryViewEmpty(c, "search-empty", "没有符合条件的便签")
		} else {
			view(c)
		}
	})
}

func (a *desktop) noteLibraryViewEmpty(c *ui.Context, icon, message string) {
	ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Children(func() {
		emptyIcon(c, icon)
		ui.Text(c, message).FontSize(12).TextColor(c.Theme().TextMuted)
	})
}

func (a *desktop) noteLibraryPanes(c *ui.Context, width float32, content func()) {
	l := &a.notesLibrary
	ui.Row(c).Grow(1).MinHeight(0).FillWidth().Padding(6, pageInset, 14).Children(func() {
		ui.Column(c.Key("notes-list-pane")).Width(width).Shrink(0).FillHeight().Clip().Padding(0, 8, 0, 0).Gap(5).Children(func() {
			a.noteLibraryFilterButton(c)
			content()
		})
		ui.Box(c).Width(1).Shrink(0).FillHeight().Background(c.Theme().Border)
		ui.Column(c.Key("notes-edit-pane")).Grow(1).MinWidth(0).FillHeight().Clip().
			Padding(0, 0, 0, 16).Children(func() {
			if i := slices.IndexFunc(l.items, func(item NoteListEntry) bool { return item.ID == l.selected }); i >= 0 {
				a.noteLibraryDetail(c, l.items[i])
			}
		})
	})
}

func (a *desktop) noteLibraryFilterButton(c *ui.Context) {
	l := &a.notesLibrary
	label := noteLibraryFilterLabels[l.filter]
	btn := ui.ButtonBase(c.Key("notes-filter")).Label("筛选便签："+label).Height(30).Padding(0, 8).Gap(6).
		Radius(5).AlignSelf(ui.Start).AlignItems(ui.Center)
	feedback(c, commandHint(c, btn, "筛选便签："+label), ui.Transparent, c.Theme().TextMuted).
		Children(func() {
			ui.Text(c, label).FontSize(12).SingleLine()
			uiIcon(c, "chevron-down", 12)
		}).Menu(func(m *ui.Menu) {
		for i, option := range noteLibraryFilterLabels {
			if m.Item(option).Radio(i == l.filter).Chosen() && i != l.filter {
				a.leaveNotesLibrary(func() {
					l.filter, l.selected, l.focusRow = i, "", ""
				})
			}
		}
	})
}

func (a *desktop) noteLibraryRows(c *ui.Context) {
	l := &a.notesLibrary
	if len(l.entries) == 0 {
		scene, label := "sticky-note", "暂无便签"
		if strings.TrimSpace(l.query) != "" || l.filter != int(noteLibraryAll) && l.filter != int(noteLibraryTrash) {
			scene, label = "search-empty", "没有符合条件的便签"
		} else if l.filter == int(noteLibraryTrash) {
			scene, label = "trash", "便签回收站为空"
		}
		ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Children(func() {
			emptyIcon(c, scene)
			ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted)
			if label == "暂无便签" {
				iconButton(c, "plus", "新建第一张便签", a.createLibraryNote)
			}
		})
		return
	}
	list := &l.list[l.filter]
	items := l.entries
	list.Key = func(i int) any { return items[i].ID }
	list.Label = func(i int) string { return items[i].DisplayName() }
	list.KeepOffset, list.EstimatedRowHeight = true, 54
	thinScroll(ui.List(c.Key(l.filter), list, len(items), func(i int) {
		a.noteLibraryRow(c, list, items[i], i)
	}), nil).Label("便签列表").Grow(1).MinHeight(0).FillWidth()
}

func (a *desktop) noteLibraryRow(c *ui.Context, list *ui.ListState, item NoteListEntry, index int) {
	l := &a.notesLibrary
	title, count := item.DisplayName(), noteLibraryCanvasCount(item)
	t := c.Theme()
	selected := item.ID == l.selected
	row := ui.ButtonBase(c.Key(item.ID)).Label(title).Description(count).Selected(selected).FillWidth().
		Height(53).Radius(5).Padding(4, 7).Gap(8).Justify(ui.Start).AlignItems(ui.Center)
	bg := ui.Transparent
	if selected {
		bg = t.SurfaceHover
	}
	help := title
	if item.Pinned {
		help += " · 已钉到桌面"
	}
	feedback(c, commandHint(c, row, help), bg, t.Text).Children(func() {
		a.noteLibrarySwatch(c, item.Color, 8)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FillWidth().SingleLine().FontSize(13).FontWeight(500)
			ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, noteLibraryDate(item.UpdatedAt)).SingleLine().FontSize(10).FontFeatures("tnum").TextColor(t.TextMuted)
				ui.Text(c, count).Grow(1).MinWidth(0).SingleLine().FontSize(10).TextColor(t.TextMuted)
			})
		})
		if item.Pinned {
			uiIcon(c, "note-pin", 13).TextColor(t.TextMuted)
		}
	}).OnClick(func() { a.selectLibraryNote(item.ID, false) }).
		HandleInput(func(ev ui.InputEvent) bool { return a.noteLibraryRowKey(ev, list, item, index) }).
		ContextMenu(func(m *ui.Menu) { a.noteLibraryMenu(c, m, item) })
	if l.focusRow == item.ID {
		l.focusRow = ""
		if row.Bounds().W > 0 {
			handle := ui.Local(row, "focus", func() ui.Handle { return ui.Handle{} })
			row.Bind(handle)
			handle.FocusAfterUpdate()
		} else {
			row.AutoFocus()
		}
	}
}

func (a *desktop) noteLibraryRowKey(ev ui.InputEvent, list *ui.ListState, item NoteListEntry, index int) bool {
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	if ev.Key == ui.KeyZ && (ev.Mods == ui.Cmd || ev.Mods == ui.Cmd|ui.Shift) {
		a.leaveNotesLibrary(func() {
			a.GlobalNoteHistory(ev.Mods&ui.Shift != 0)
		})
		return true
	}
	if ev.Mods != 0 {
		return false
	}
	l := &a.notesLibrary
	switch ev.Key {
	case ui.KeyUp, ui.KeyDown:
		step := 1
		if ev.Key == ui.KeyUp {
			step = -1
		}
		if next := index + step; next >= 0 && next < len(l.entries) {
			id := l.entries[next].ID
			a.leaveNotesLibrary(func() {
				l.selected, l.focusRow, l.purgeID, l.titleID = id, id, "", ""
				l.purgeOpen = false
				if next := l.rowIndex(id); next >= 0 {
					list.ScrollTo(next, ui.Center)
				}
			})
		}
	case ui.KeyEnter:
		if !ev.Repeat {
			a.selectLibraryNote(item.ID, true)
		}
	case ui.KeyDelete, ui.KeyBackspace:
		if !ev.Repeat && item.DeletedAt == "" {
			a.trashLibraryNote(item)
		}
	default:
		return false
	}
	return true
}

func (a *desktop) noteLibraryDetail(c *ui.Context, item NoteListEntry) {
	l := &a.notesLibrary
	edit := a.startLibraryNote(item)
	if edit != nil && edit.passive {
		a.syncPassiveNote(edit, item.Note)
	}
	text, title := item.Body, item.Title
	if edit != nil {
		text, title = edit.body, edit.note.Title
	}
	if l.titleID != item.ID || !l.saving && l.title == l.savedTitle && title != l.savedTitle {
		l.titleID, l.title, l.savedTitle = item.ID, title, title
	}
	if text != l.countBody {
		l.countBody = text
		plain := notedoc.Parse(text).PlainText()
		l.characters = utf8.RuneCountInString(plain)
		l.placeholder, _, _ = strings.Cut(plain, "\n")
	}
	t := c.Theme()
	ui.Row(c.Key("note-detail-title")).FillWidth().Height(36).AlignItems(ui.Center).Gap(5).Children(func() {
		if edit != nil && !edit.passive {
			placeholder := l.placeholder
			if strings.TrimSpace(placeholder) == "" {
				placeholder = "未命名便签"
			}
			field := ui.TextInput(c.Key(item.ID), &l.title).Bind(&l.titleField).Label("便签标题").
				Placeholder(placeholder).Grow(1).MinWidth(0).FontSize(16).FontWeight(500).Padding(6, 5).
				Background(t.Background).TextColor(t.Text).Border(0, ui.Transparent).OnBlur(func() {
				if a.notes.library == edit {
					a.saveLibraryNote()
				}
			}).
				OnSubmit(func() {
					a.saveLibraryNote()
					l.focusRow = item.ID
				}).OnTextKey(func(key ui.TextKey) bool {
				if key.Key != ui.KeyEscape && !(key.Key == ui.KeyEnter && key.Mods == ui.Cmd) {
					return false
				}
				a.saveLibraryNote()
				l.focusRow = item.ID
				return true
			}, "escape", "mod+enter")
			disable(field, l.switching)
			if l.titleFocus {
				l.titleFocus = false
				field.AutoFocus()
			}
		} else if edit != nil {
			button := ui.ButtonBase(c.Key("preview-title")).Label("编辑便签标题").Grow(1).MinWidth(0).
				Height(30).Padding(0, 5).Justify(ui.Start).Radius(5)
			commandHint(c, feedback(c, button, ui.Transparent, t.Text), "编辑便签标题").Children(func() {
				fittingLabel(c, a.noteWithLiveBody(item.Note).DisplayName(), 16, 500).Grow(1)
			}).OnClick(func() { a.useNoteEditor(edit, func() { l.titleFocus = true }) })
		} else {
			fittingLabel(c, item.DisplayName(), 16, 500).TextColor(t.Text).Grow(1)
		}
		if item.DeletedAt == "" {
			a.noteLibraryActiveTools(c, item)
		} else {
			a.noteLibraryTrashTools(c, item)
		}
	})
	a.noteLibraryBody(c, item, edit)
	a.noteLibraryFooter(c, item, edit)
	a.noteLibraryCanvasLinks(c, item)
}

func (a *desktop) noteLibrarySwatch(c *ui.Context, color string, size float32) {
	fill, _ := notePalette(color, c.Theme().Dark)
	ui.Box(c).Size(size, size).Shrink(0).Radius(size/2).Background(ui.Hex(fill)).Border(1, c.Theme().TextMuted)
}

func (a *desktop) noteLibraryEditorToolbar(c *ui.Context, item NoteListEntry, edit *noteEditSession, surface noteToolSurface) {
	l := &a.notesLibrary
	row := ui.Row(c.Key("note-edit-tools")).Absolute().Top(canvasNotePadding).
		Left(canvasNotePadding).Right(canvasNotePadding).Height(noteToolHeight).AlignItems(ui.Center)
	l.toolsWidth = row.Bounds().W
	row.Children(func() {
		if edit != nil && !l.switching && l.toolsWidth > 0 {
			a.NoteToolbar(c, edit, l.toolsWidth, func(color string) { a.changeLibraryNoteColor(item.ID, color) }, surface)
			return
		}
		button := ui.ButtonBase(c.Key("note-color")).Label("便签颜色").Size(30, 30).Center().Radius(5)
		disable(button, edit == nil || l.switching)
		noteToolFeedback(button, surface, false)
		commandHint(c, button, "便签颜色").
			Draw(func(p *ui.Painter, r ui.Rect) { paintNoteSwatch(p, r, surface.Background, surface, false) }).
			Menu(func(m *ui.Menu) {
				for i, swatch := range noteColors {
					if m.Item(canvasNoteColorLabels[i]).Radio(item.Color == swatch.Name).Chosen() {
						a.changeLibraryNoteColor(item.ID, swatch.Name)
					}
				}
			})
	})
	c.InvalidateAfterLayout(func() bool { return row.Bounds().W != l.toolsWidth })
}

func (a *desktop) noteLibraryBody(c *ui.Context, item NoteListEntry, edit *noteEditSession) {
	l := &a.notesLibrary
	view := l.readOnly
	if edit == nil && (view == nil || item.Note != l.readOnlyNote) {
		view = noteview.NewEditor(noteview.EditorOptions{Markdown: item.Body, ReadOnlyReferences: true, OnOpenLink: func(link string) {
			a.openNoteReference(link, func(err error) { a.message(err.Error()) })
		}})
		view.SetLocked(true)
		l.readOnly, l.readOnlyNote = view, item.Note
	}
	background, style := canvasNoteStyle(c.Theme(), item.Color)
	box := ui.Box(c.Key("note-body-size")).Grow(1).MinHeight(0).FillWidth().Clip().Radius(6).Background(background)
	a.applyNoteSkin(c, box, item.Note, item.Color)
	const pad float32 = canvasNotePadding
	size := box.Bounds()
	box.Children(func() {
		if size.W <= 2*pad || size.H <= 2*pad {
			return
		}
		area := ui.Rect{X: pad, Y: pad, W: size.W - 2*pad, H: size.H - 2*pad}
		if item.DeletedAt == "" {
			a.noteLibraryEditorToolbar(c, item, edit, noteToolSurface{Background: background, Ink: style.Colors.Text})
			const toolSpace = noteToolHeight + 4
			area.Y += toolSpace
			area.H = max(1, area.H-toolSpace)
		}
		if edit != nil {
			a.NoteEditor(c.Key(edit), edit, area.W, area.H, style).Absolute().Left(area.X).Top(area.Y)
			if edit.passive {
				a.noteBodyTakeover(c, edit, area)
			} else {
				a.NoteEditorOverlays(c, edit, size.W, size.H, area)
			}
			return
		}
		a.prepareNoteImages(c)
		style = a.noteImageStyle(&l.readOnlyImages, style, item.ID, area.W, 1, c.PixelRatio(), view.Images())
		scope := c.DesktopScope()
		view.SetImageActions(func(attrs notedoc.ImageAttrs) {
			a.openNoteImage(scope, item.ID, attrs, nil)
		}, func(m *ui.Menu, attrs notedoc.ImageAttrs) {
			a.noteImageMenu(m, scope, item.ID, attrs, nil)
		})
		view.View(c.Key(view), area.W, area.H, style).Label("便签预览区").Absolute().Left(area.X).Top(area.Y)
	})
	c.InvalidateAfterLayout(func() bool {
		now := box.Bounds()
		return now.W != size.W || now.H != size.H
	})
}

func (a *desktop) noteLibraryFooter(c *ui.Context, item NoteListEntry, edit *noteEditSession) {
	l := &a.notesLibrary
	status, errText := "已保存", ""
	owner := a.noteEditOwner(item.ID)
	switch {
	case item.DeletedAt != "":
		status = "已移入回收站"
	case l.saveErr != nil:
		status, errText = "保存失败", l.saveErr.Error()
	case owner != nil && owner.err != nil:
		status, errText = "保存失败", owner.err.Error()
	case l.editorErr != nil:
		status, errText = "暂不可编辑", l.editorErr.Error()
	case l.saving || owner != nil && owner.saving():
		status = "保存中"
	}
	ui.Row(c.Key("note-status")).FillWidth().Height(32).AlignItems(ui.Center).Gap(6).Children(func() {
		a.noteLibraryStatus(c, status, errText)
		if errText != "" {
			iconButton(c, "refresh", "重试保存或打开便签", func() {
				if edit != nil && edit.passive {
					a.useNoteEditor(edit, edit.input.Focus)
				} else if edit != nil {
					a.saveLibraryNote()
				} else {
					a.startLibraryNote(item)
				}
			})
		}
		ui.Spacer(c)
		ui.Textf(c, "%d 字", l.characters).FontFeatures("tnum").FontSize(11).TextColor(c.Theme().TextMuted)
	})
}

func (a *desktop) noteLibraryStatus(c *ui.Context, status, reason string) {
	label := status
	color := c.Theme().TextMuted
	if reason != "" {
		label += " · " + reason
		color = c.Theme().Danger
	}
	fittingLabel(c, label, 11, 400).Role(ui.RoleStatus).Label(label).TextColor(color)
}

func (a *desktop) noteLibraryCanvasLinks(c *ui.Context, item NoteListEntry) {
	if len(item.Canvases) == 0 || item.DeletedAt != "" {
		return
	}
	ui.Divider(c).Background(c.Theme().Border)
	ui.Column(c).FillWidth().Gap(2).Padding(6, 0, 0).Children(func() {
		ui.Text(c, "所在画布").FontSize(11).TextColor(c.Theme().TextMuted)
		list := &a.notesLibrary.canvasList
		list.Key = func(i int) any { return item.Canvases[i].ProjectID }
		thinScroll(ui.List(c.Key(item.ID), list, len(item.Canvases), func(i int) {
			ref := item.Canvases[i]
			sidebarNavRow(c, "canvas", ref.Name, "定位画布："+ref.Name, ref.Name, false, false,
				func() { a.revealLibraryNote(item.ID, ref.ProjectID, "") })
		}), nil).FillWidth().Height(float32(min(3, len(item.Canvases)) * 30))
	})
}
