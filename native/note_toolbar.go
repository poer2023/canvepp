package main

import (
	"net/url"
	"slices"
	"strings"
	"unicode"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	noteToolSize         = 30
	noteToolHeight       = 38
	noteToolArrowWidth   = 20
	noteToolChromePad    = 4
	noteToolDividerWidth = 5
)

const (
	noteBlockGroup uint8 = iota + 1
	noteInlineGroup
	noteInsertGroup
	noteAppearanceGroup
	noteImageGroup
)

type noteEditorTools struct {
	scope       *core.Scope
	editor      ui.Element
	focus       ui.Element
	first       ui.Handle
	images      noteImageView
	file        noteFileHover
	provisional bool
	previewing  bool
	popup       noteToolPanel
	popupOpen   bool
	busy        bool
	err         string
	linkEdit    func(string)
	linkValue   string
	linkError   string
	title       *string
}

type noteTool struct {
	label    string
	icon     *ui.SVG
	selected bool
	action   func()
	menu     func(*ui.Menu)
	panel    noteToolPanel
	group    uint8
	joinPrev bool
}

var noteBlockChoices = [...]struct {
	label string
	kind  notedoc.BlockKind
	level int
}{
	{"正文", notedoc.Paragraph, 0},
	{"标题 1", notedoc.Heading, 1},
	{"标题 2", notedoc.Heading, 2},
	{"标题 3", notedoc.Heading, 3},
}

var noteHighlightLabels = [...]string{"清除底色", "黄色", "玫瑰", "薄荷", "天蓝", "薰衣草", "灰色"}

var (
	// Lucide type and heading levels.
	noteHeadingIcons = [...]*ui.SVG{
		glyph(`<path d="M12 4v16"/><path d="M4 7V5a1 1 0 0 1 1-1h14a1 1 0 0 1 1 1v2"/><path d="M9 20h6"/>`),
		glyph(`<path d="M4 12h8M4 18V6M12 18V6m5 6 3-2v8"/>`),
		glyph(`<path d="M4 12h8M4 18V6M12 18V6M21 18h-4c0-4 4-3 4-6 0-1.5-2-2.5-4-1"/>`),
		glyph(`<path d="M4 12h8M4 18V6M12 18V6M17.5 10.5c1.7-1 3.5 0 3.5 1.5a2 2 0 0 1-2 2M17 17.5c2 1.5 4 .3 4-1.5a2 2 0 0 0-2-2"/>`),
	}
	noteBulletIcon    = glyph(`<path d="M9 6h12M9 12h12M9 18h12"/><circle cx="4" cy="6" r="1"/><circle cx="4" cy="12" r="1"/><circle cx="4" cy="18" r="1"/>`)
	noteOrderedIcon   = glyph(`<path d="M10 6h11m-11 6h11m-11 6h11M3 5l2-1v5m-2 3h3l-3 4h3"/>`)
	noteTaskIcon      = glyph(`<path d="M21 11v9H4V4h12m-8 8 4 4 9-10"/>`)
	noteBoldIcon      = glyph(`<path d="M6 12h8a4 4 0 0 1 0 8H6zm0-8h7a4 4 0 0 1 0 8H6z"/>`)
	noteItalicIcon    = glyph(`<path d="M19 4h-9m4 0-4 16m-5 0h9"/>`)
	noteStrikeIcon    = glyph(`<path d="M3 12h18M8 8C7 3 17 2 18 7M6 17c2 5 12 4 12-1 0-2-2-4-6-4"/>`)
	noteCodeIcon      = glyph(`<path d="m8 6-6 6 6 6m8-12 6 6-6 6m-3-14-2 16"/>`)
	noteHighlightIcon = glyph(`<path d="m9 11 8-8 4 4-8 8H9zm0 0-5 4 3 3 6-3"/>`)
	noteLinkIcon      = glyph(`<path d="M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-2 2m3 6a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l2-2"/>`)
	noteImageIcon     = glyph(`<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="m21 15-5-5L5 21"/>`)
	noteFileIcon      = glyph(`<path d="M13 2H5v20h14V8zm0 0v6h6M9 15h6m-3-3v6"/>`)
	noteAlignIcon     = glyph(`<path d="M3 4v16m18-16v16M7 8h10v8H7z"/>`)
)

func (a *desktop) noteToolCommands(edit *noteEditSession, color func(string)) []noteTool {
	e := edit.input
	kind, level, marks, highlight, link := e.Format()
	if kind != notedoc.Heading {
		level = 0
	}
	block := func(label string, icon *ui.SVG, target notedoc.BlockKind) noteTool {
		return noteTool{label: label, icon: icon, group: noteBlockGroup, selected: kind == target, action: func() {
			if kind == target {
				target = notedoc.Paragraph
			}
			e.Edit(func(s notedoc.State) notedoc.State { return s.SetBlockKind(target, 0) })
		}}
	}
	mark := func(label string, icon *ui.SVG, flag notedoc.Marks) noteTool {
		return noteTool{label: label, icon: icon, group: noteInlineGroup, selected: marks&flag != 0, action: func() {
			e.Edit(func(s notedoc.State) notedoc.State { return s.ToggleMark(flag) })
		}}
	}
	tools := []noteTool{
		{label: "块类型", icon: noteHeadingIcons[level], panel: noteBlockPanel, group: noteBlockGroup},
		block("无序列表", noteBulletIcon, notedoc.Bullet),
		block("有序列表", noteOrderedIcon, notedoc.Ordered),
		block("任务列表", noteTaskIcon, notedoc.Task),
		mark("粗体", noteBoldIcon, notedoc.Bold),
		mark("斜体", noteItalicIcon, notedoc.Italic),
		mark("删除线", noteStrikeIcon, notedoc.Strike),
		mark("行内代码", noteCodeIcon, notedoc.Code),
		{label: "文字底色", icon: noteHighlightIcon, group: noteInlineGroup, selected: highlight != notedoc.NoHighlight, action: func() {
			last := a.lastNoteHighlight()
			if highlight == last {
				last = notedoc.NoHighlight
			}
			e.SetHighlight(last)
		}},
		{label: "选择文字底色", icon: icons["chevron-down"], panel: noteHighlightPanel, group: noteInlineGroup, joinPrev: true},
		{label: "网址链接", icon: noteLinkIcon, group: noteInsertGroup, selected: link != "" && notedoc.FileRefID(link) == "", action: e.RequestLink},
		{label: "插入图片", icon: noteImageIcon, group: noteInsertGroup, action: func() { a.chooseNoteAttachment(edit, noteAttachmentImage) }},
		{label: "插入文件链接", icon: noteFileIcon, group: noteInsertGroup, action: func() { a.chooseNoteAttachment(edit, noteAttachmentFile) }},
	}
	if color != nil {
		tools = append(tools, noteTool{label: "便签颜色", panel: noteColorPanel, group: noteAppearanceGroup})
	}
	if image, ok := e.SelectedImage(); ok {
		tools = append(tools, noteTool{label: "图片对齐", icon: noteAlignIcon, group: noteImageGroup, menu: func(m *ui.Menu) {
			for i, align := range [...]notedoc.ImageAlign{notedoc.AlignLeft, notedoc.AlignCenter, notedoc.AlignRight, notedoc.AlignFull} {
				if m.Item([...]string{"左对齐", "居中", "右对齐", "铺满"}[i]).Radio(image.Align == align).Chosen() {
					e.AlignImage(align)
				}
			}
		}}, noteTool{label: "删除图片", icon: icons["trash"], group: noteImageGroup, action: e.DeleteImage})
	}
	return tools
}

func (tool noteTool) width() float32 {
	if tool.panel == noteHighlightPanel {
		return noteToolArrowWidth
	}
	return noteToolSize
}

func layoutNoteToolbar(commands []noteTool, maxWidth, padding float32) (visible, overflow []noteTool, totalWidth float32) {
	fullWidth, visibleWidth := 2*padding, 2*padding
	count := 0
	for i, command := range commands {
		fullWidth += command.width()
		if i > 0 && commands[i-1].group != command.group {
			fullWidth += noteToolDividerWidth
		}
		end := i + 1
		if end < len(commands) && commands[end].joinPrev {
			continue
		}
		if fullWidth+noteToolSize <= maxWidth {
			count, visibleWidth = end, fullWidth
		}
	}
	if fullWidth <= maxWidth || len(commands) == 0 {
		return commands, nil, fullWidth
	}
	return commands[:count], commands[count:], visibleWidth + noteToolSize
}

type noteToolSurface struct {
	Background, Ink ui.Color
	chrome          bool
}

type noteToolPanel uint8

const (
	noteOverflowPanel noteToolPanel = iota + 1
	noteBlockPanel
	noteHighlightPanel
	noteColorPanel
)

func (a *desktop) lastNoteHighlight() notedoc.Highlight {
	if a.notes.highlight == notedoc.NoHighlight {
		return notedoc.HighlightYellow
	}
	return a.notes.highlight
}

// NoteToolbar renders the shared editor commands. A nil color callback omits
// note color, and a zero surface uses the workspace chrome.
func (a *desktop) NoteToolbar(c *ui.Context, edit *noteEditSession, width float32, color func(string), surface noteToolSurface) ui.Element {
	bar, _ := a.noteToolbar(c, edit, width, color, surface)
	return bar
}

func (a *desktop) noteToolbar(c *ui.Context, edit *noteEditSession, width float32, color func(string), surface noteToolSurface) (ui.Element, float32) {
	commands := a.noteToolCommands(edit, color)
	surface.chrome = surface == (noteToolSurface{})
	padding := float32(0)
	if surface.chrome {
		padding = noteToolChromePad
	}
	visible, overflow, w := layoutNoteToolbar(commands, width, padding)
	bar := ui.Row(c.Key("note-tools")).Label("便签编辑工具栏").
		Size(w, noteToolHeight).Padding(4, padding).AlignItems(ui.Center).Shrink(0)
	if surface.chrome {
		a.chromeSurface(c, bar, 6)
		surface.Background, surface.Ink = c.Theme().Surface, c.Theme().Text
	}
	background, ink := surface.Background, surface.Ink
	palette := noteview.DefaultStyle(c.Theme()).Colors.Highlights
	tools := &edit.tools
	overflowPopup := tools.popup == noteOverflowPanel || tools.popup != 0 &&
		slices.ContainsFunc(overflow, func(tool noteTool) bool { return tools.popup == tool.panel })
	panelOpen := func(panel noteToolPanel) bool {
		return tools.popupOpen && panel != 0 && (tools.popup == panel || panel == noteOverflowPanel && overflowPopup)
	}
	// 只读宿主（passive）也可点按，由 useNoteEditor 先接管编辑会话再执行。
	available := func() bool {
		return !a.closing && !a.closed && !edit.discarded && !edit.ending && !tools.busy && !tools.previewing
	}
	execute := func(fn func()) {
		if !available() {
			return
		}
		tools.popupOpen = false
		a.useNoteEditor(edit, func() {
			fn()
			if !tools.busy && tools.linkEdit == nil {
				edit.input.Focus()
			}
		})
	}
	toggle := func(panel noteToolPanel) {
		if !available() {
			return
		}
		a.useNoteEditor(edit, func() {
			tools.popupOpen = !panelOpen(panel)
			tools.popup = panel
			if !tools.popupOpen {
				edit.input.Focus()
			}
		})
	}

	button := func(tool noteTool) ui.Element {
		b := ui.ButtonBase(c.Key(tool.label)).Label(tool.label).Size(tool.width(), noteToolSize).
			Center().Padding(0).Radius(6).Border(0, ui.Transparent).
			Selected(tool.selected).OnBlur(func() { edit.input.CheckBlur(c) })
		disable(b, !available())
		open := panelOpen(tool.panel)
		b.Expanded(open)
		noteToolFeedback(b, surface, tool.selected || open)
		tip := tool.label
		switch tool.panel {
		case noteBlockPanel:
			tip += "（" + noteBlockShortcut() + "0/1/2/3）"
		case noteColorPanel:
			fill, _ := notePalette(edit.node.NoteColor, c.Theme().Dark)
			b.Draw(func(p *ui.Painter, r ui.Rect) { paintNoteSwatch(p, r, ui.Hex(fill), surface, false) })
		}
		if tool.icon != nil {
			b.Children(func() {
				ui.Icon(c, tool.icon).Size(16, 16)
			})
		}
		if tool.label == "文字底色" {
			last := a.lastNoteHighlight()
			tip += " · " + noteHighlightLabels[last]
			b.Draw(func(p *ui.Painter, r ui.Rect) {
				indicator := ui.Rect{X: r.X + (r.W-14)/2, Y: r.Y + r.H - 6, W: 14, H: 3}
				p.Fill(indicator, palette[last], 1)
				p.Stroke(indicator, ink.Alpha(.45), 1, 1)
			})
		}
		commandHint(c, b, tip)
		switch {
		case tool.panel != 0:
			b.OnClick(func() { toggle(tool.panel) })
		case tool.menu != nil:
			b.Menu(func(m *ui.Menu) {
				if m.HasChoice() {
					execute(func() { tool.menu(m) })
				} else {
					tool.menu(m)
				}
			})
		default:
			b.OnClick(func() { execute(tool.action) })
		}
		return b
	}

	var anchor ui.Element
	bar.Children(func() {
		for i, tool := range visible {
			if i > 0 && visible[i-1].group != tool.group {
				ui.Box(c.Key(tool.group)).Size(noteToolDividerWidth, noteToolSize).Center().Children(func() {
					ui.Box(c).Size(1, 16).Background(ink.Alpha(.18))
				})
			}
			b := button(tool)
			if i == 0 {
				b.Bind(&tools.first)
			}
			if tools.popup != 0 && tools.popup == tool.panel {
				anchor = b
			}
		}
		if len(overflow) > 0 {
			b := button(noteTool{label: "更多编辑工具", icon: icons["more"], panel: noteOverflowPanel})
			if len(visible) == 0 {
				b.Bind(&tools.first)
			}
			if overflowPopup {
				anchor = b
			}
		}
	})
	if !anchor.Valid() {
		tools.popupOpen = false
		return bar, w
	}
	ui.PopoverWithCancel(c, anchor, &tools.popupOpen, edit.input.Focus, func(panel ui.Element) {
		border := ink
		if surface.chrome {
			border = background.Mix(ink, .24)
		}
		panel.Background(background).Border(1, border).Radius(6).Padding(4).Margin(4, 0, 0, 0)
		switch tools.popup {
		case noteOverflowPanel:
			panel.Label("更多编辑工具").Width(188).Gap(1)
			for start := 0; start < len(overflow); {
				end := min(start+6, len(overflow))
				if end < len(overflow) && overflow[end].joinPrev {
					end--
				}
				ui.Row(c.Key(start)).Height(30).Children(func() {
					for i, command := range overflow[start:end] {
						b := button(command)
						if start == 0 && i == 0 {
							b.AutoFocus()
						}
					}
				})
				start = end
			}
		case noteBlockPanel:
			kind, level, _, _, _ := edit.input.Format()
			selected := -1
			for i, choice := range noteBlockChoices {
				if choice.kind == kind && choice.level == level {
					selected = i
				}
			}
			panel.Label("块类型").Width(184).Gap(1)
			style := noteview.DefaultStyle(c.Theme())
			noteToolChoices(c, 4, selected, false, surface, func(i int, b ui.Element) {
				choice := noteBlockChoices[i]
				size, weight := style.Body.Size, 400
				if choice.level > 0 {
					size, weight = style.HeadingSizes[choice.level-1], 700
				}
				b.Label(choice.label).Height(34).FillWidth().Padding(0, 8).AlignItems(ui.Center).
					Children(func() {
						ui.Text(c, choice.label).Grow(1).FontSize(size).FontWeight(weight).TextColor(ink)
						if i == selected {
							ui.Icon(c, icons["check"]).Size(14, 14)
						}
					})
			}, func(i int) {
				choice := noteBlockChoices[i]
				execute(func() {
					edit.input.Edit(func(s notedoc.State) notedoc.State { return s.SetBlockKind(choice.kind, choice.level) })
				})
			})
		case noteHighlightPanel:
			_, _, _, selected, _ := edit.input.Format()
			panel.Label("选择文字底色")
			noteSwatchPanel(c, surface, noteHighlightLabels[:], palette[:], int(selected), func(i int) {
				execute(func() {
					highlight := notedoc.Highlight(i)
					edit.input.SetHighlight(highlight)
					if highlight != notedoc.NoHighlight {
						a.notes.highlight = highlight
					}
				})
			})
		case noteColorPanel:
			panel.Label("便签颜色")
			a.noteEditorAppearance(c, panel, surface, edit, func(choice noteAppearanceChoice) {
				execute(func() {
					if choice.skin {
						a.setNoteSessionSkin(edit, choice.id)
					} else {
						color(choice.id)
					}
				})
			})
		}
	})
	return bar, w
}

// NoteEditor renders a session with the shared attachment provider and drop
// handling. Mount NoteEditorOverlays in the same parent as this editor.
func (a *desktop) NoteEditor(c *ui.Context, edit *noteEditSession, width, height float32, style noteview.Style) ui.Element {
	a.prepareNoteImages(c)
	edit.tools.scope = c.DesktopScope()
	edit.tools.focus = c.ParentElement()
	scale := style.Scale
	if scale <= 0 {
		scale = 1
	}
	style = a.noteImageStyle(&edit.tools.images, style, edit.node.noteIdentity(), width/scale, scale, c.PixelRatio(), edit.input.Images())
	view := edit.input.View(c, max(1, width), max(1, height), style).Label("便签编辑区")
	edit.tools.editor = view
	edit.input.SetFocusScope(edit.tools.focus, func() bool {
		return edit.tools.busy || edit.tools.linkEdit != nil || edit.tools.file.busy || edit.tools.previewing || edit.tools.popupOpen
	})
	if paths := view.DroppedFiles(); len(paths) > 0 {
		scope := edit.tools.scope
		files := append([]string(nil), paths...)
		scope.Post(func() { a.insertNoteAttachments(edit, noteAttachmentAuto, files, nil, nil) })
	}
	if view.FileDragOver() {
		view.Border(1, style.Colors.Caret)
	}
	return view
}

func (a *desktop) configureNoteTools(edit *noteEditSession, opts *noteview.EditorOptions) {
	if opts.OnEditLink == nil {
		opts.InsertLinkText = true
		opts.OnEditLink = func(current string, apply func(string)) {
			if !a.noteSessionLive(edit) || edit.tools.busy {
				return
			}
			if notedoc.FileRefID(current) != "" {
				current = ""
			}
			edit.tools.linkEdit, edit.tools.linkValue, edit.tools.linkError = apply, current, ""
			a.invalidateNoteTools(edit)
		}
	}
	if opts.OnOpenLink == nil {
		opts.OnOpenLink = func(link string) {
			if _, _, reference := noteview.ParseReferenceDestination(link); reference {
				if window := a.noteWindows.open[edit.node.noteIdentity()]; window != nil && window.edit == edit {
					if err := a.placePendingNoteWindow(window); err != nil {
						a.noteToolError(edit, "链接未打开", err)
						return
					}
					a.commitNoteSession(edit)
				}
			}
			a.openNoteLink(edit.tools.scope, edit.node.noteIdentity(), link, func(err error) { a.noteToolError(edit, "链接未打开", err) })
		}
	}
	opts.OnEscape = func() bool {
		if edit.tools.previewing && a.notePreview != nil {
			a.closeNoteImagePreview()
			return true
		}
		return false
	}
	opts.OnOpenImage = func(attrs notedoc.ImageAttrs) {
		a.openNoteImage(edit.tools.scope, edit.node.noteIdentity(), attrs, edit)
	}
	opts.ImageMenu = func(m *ui.Menu, attrs notedoc.ImageAttrs) {
		a.noteImageMenu(m, edit.tools.scope, edit.node.noteIdentity(), attrs, edit)
	}
	opts.LastHighlight = func() notedoc.Highlight { return a.notes.highlight }
	opts.OnPasteImage = func(b []byte) { a.insertNoteAttachments(edit, noteAttachmentImage, nil, b, nil) }
}

func validNoteURL(value string) bool {
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Hostname() != ""
	case "mailto":
		return u.Opaque != ""
	}
	return false
}

func (a *desktop) noteLinkInput(c *ui.Context, edit *noteEditSession, width, height float32, area ui.Rect) {
	w := min(340, width-12)
	close := func() {
		edit.tools.linkEdit, edit.tools.linkValue, edit.tools.linkError = nil, "", ""
		edit.input.Focus()
	}
	c.OnShortcut(0, ui.KeyEscape, close)
	submit := func() {
		value := strings.TrimSpace(edit.tools.linkValue)
		if value != "" && !validNoteURL(value) {
			edit.tools.linkError = "请输入 http、https 或 mailto 地址"
			return
		}
		if apply := edit.tools.linkEdit; a.noteSessionLive(edit) && apply != nil {
			apply(value)
		}
		close()
	}
	x := max(6, min(width-w-6, area.X))
	y := max(6, min(height-74, area.Y+4))
	ui.Box(c.Key("dismiss-note-link")).Absolute().Fill().OnClick(close)
	a.chromeSurface(c, ui.Column(c.Key("note-link")), 6).Absolute().Top(y).Left(x).Width(w).
		Padding(6).Gap(3).Label("网址链接").Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.TextInput(c.Key("url"), &edit.tools.linkValue).Label("网址").Placeholder("https://").
				Grow(1).MinWidth(0).Height(28).Padding(4, 6).FontSize(13).AutoFocus().OnSubmit(submit).
				OnTextKey(func(key ui.TextKey) bool { close(); return true }, "escape")
			iconButton(c, "check", "应用网址", submit)
			iconButton(c, "close", "取消编辑网址", close)
		})
		if edit.tools.linkError != "" {
			ui.Text(c, edit.tools.linkError).Role(ui.RoleStatus).FontSize(11).TextColor(c.Theme().Danger)
		}
	})
}

func (a *desktop) invalidateNoteTools(edit *noteEditSession) {
	if w := a.noteWindows.open[edit.node.noteIdentity()]; w != nil && w.edit == edit {
		a.invalidateNoteWindow(w.record.NoteID)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	if edit.tools.editor.Valid() {
		edit.tools.editor.Invalidate()
	}
}

func (a *desktop) noteToolError(edit *noteEditSession, context string, err error) {
	if err != nil {
		edit.tools.err = context + "：" + err.Error()
		a.invalidateNoteTools(edit)
	}
}
