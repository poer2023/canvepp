package main

import (
	"net/url"
	"strings"
	"unicode"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	noteToolSize   = 30
	noteToolHeight = 38
)

type noteEditorTools struct {
	scope       *core.Scope
	editor      ui.Element
	focus       ui.Element
	first       ui.Handle
	images      noteImageView
	file        noteFileHover
	provisional bool
	busy        bool
	err         string
	linkEdit    func(string)
	linkValue   string
	linkError   string
	title       *string
	titleBusy   bool
}

type noteTool struct {
	label    string
	icon     *ui.SVG
	selected bool
	action   func()
	menu     func(*ui.Menu)
}

var noteBlockChoices = [...]struct {
	label string
	kind  notedoc.BlockKind
	level int
}{
	{"正文", notedoc.Paragraph, 0},
	{"标题一", notedoc.Heading, 1},
	{"标题二", notedoc.Heading, 2},
	{"标题三", notedoc.Heading, 3},
}

var noteHighlightLabels = [...]string{"清除底色", "黄色", "玫瑰", "薄荷", "天蓝", "薰衣草", "灰色"}
var noteColorLabels = [...]string{"奶黄", "玫瑰", "薄荷", "天蓝", "薰衣草", "沙色", "石墨"}

var (
	noteBlockIcon     = glyph(`<path d="M3 12V5h9v7M7.5 5v14M5 19h5m5-4 3 3 3-3"/>`)
	noteBulletIcon    = glyph(`<path d="M9 6h12M9 12h12M9 18h12"/><circle cx="4" cy="6" r="1"/><circle cx="4" cy="12" r="1"/><circle cx="4" cy="18" r="1"/>`)
	noteOrderedIcon   = glyph(`<path d="M10 6h11m-11 6h11m-11 6h11M3 5l2-1v5m-2 3h3l-3 4h3"/>`)
	noteTaskIcon      = glyph(`<path d="M21 11v9H4V4h12m-8 8 4 4 9-10"/>`)
	noteBoldIcon      = glyph(`<path d="M6 12h8a4 4 0 0 1 0 8H6zm0-8h7a4 4 0 0 1 0 8H6z"/>`)
	noteItalicIcon    = glyph(`<path d="M19 4h-9m4 0-4 16m-5 0h9"/>`)
	noteStrikeIcon    = glyph(`<path d="M3 12h18M8 8C7 3 17 2 18 7M6 17c2 5 12 4 12-1 0-2-2-4-6-4"/>`)
	noteCodeIcon      = glyph(`<path d="m8 6-6 6 6 6m8-12 6 6-6 6m-3-14-2 16"/>`)
	noteHighlightIcon = glyph(`<path d="m9 11 8-8 4 4-8 8H9zm0 0-5 4 3 3 6-3M3 21h18"/>`)
	noteLinkIcon      = glyph(`<path d="M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-2 2m3 6a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l2-2"/>`)
	noteImageIcon     = glyph(`<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="m21 15-5-5L5 21"/>`)
	noteFileIcon      = glyph(`<path d="M13 2H5v20h14V8zm0 0v6h6M9 15h6m-3-3v6"/>`)
	noteAlignIcon     = glyph(`<path d="M3 4v16m18-16v16M7 8h10v8H7z"/>`)
)

func (a *desktop) noteToolCommands(edit *noteEditSession, color func(string)) []noteTool {
	e := edit.input
	kind, level, marks, highlight, link := e.Format()
	blockMenu := func(m *ui.Menu) {
		for _, choice := range noteBlockChoices {
			if m.Item(choice.label).Radio(kind == choice.kind && level == choice.level).Chosen() {
				e.Edit(func(s notedoc.State) notedoc.State { return s.SetBlockKind(choice.kind, choice.level) })
			}
		}
	}
	block := func(label string, icon *ui.SVG, target notedoc.BlockKind) noteTool {
		return noteTool{label: label, icon: icon, selected: kind == target, action: func() {
			if kind == target {
				target = notedoc.Paragraph
			}
			e.Edit(func(s notedoc.State) notedoc.State { return s.SetBlockKind(target, 0) })
		}}
	}
	mark := func(label string, icon *ui.SVG, flag notedoc.Marks) noteTool {
		return noteTool{label: label, icon: icon, selected: marks&flag != 0, action: func() {
			e.Edit(func(s notedoc.State) notedoc.State { return s.ToggleMark(flag) })
		}}
	}
	tools := []noteTool{
		{label: "块类型", icon: noteBlockIcon, selected: kind == notedoc.Heading, menu: blockMenu},
		block("无序列表", noteBulletIcon, notedoc.Bullet),
		block("有序列表", noteOrderedIcon, notedoc.Ordered),
		block("任务列表", noteTaskIcon, notedoc.Task),
		mark("粗体", noteBoldIcon, notedoc.Bold),
		mark("斜体", noteItalicIcon, notedoc.Italic),
		mark("删除线", noteStrikeIcon, notedoc.Strike),
		mark("行内代码", noteCodeIcon, notedoc.Code),
		{label: "文字底色", icon: noteHighlightIcon, selected: highlight != notedoc.NoHighlight, menu: func(m *ui.Menu) {
			for i, label := range noteHighlightLabels {
				color := notedoc.Highlight(i)
				if m.Item(label).Radio(highlight == color).Chosen() {
					e.SetHighlight(color)
					if color != notedoc.NoHighlight {
						a.notes.highlight = color
					}
				}
			}
		}},
		{label: "网址链接", icon: noteLinkIcon, selected: link != "" && notedoc.FileRefID(link) == "", action: e.RequestLink},
		{label: "插入图片", icon: noteImageIcon, action: func() { a.chooseNoteAttachment(edit, noteAttachmentImage) }},
		{label: "插入文件链接", icon: noteFileIcon, action: func() { a.chooseNoteAttachment(edit, noteAttachmentFile) }},
	}
	if color != nil {
		tools = append(tools, noteTool{label: "便签颜色", icon: noteWindowColorGlyph, menu: func(m *ui.Menu) {
			for i, swatch := range noteColors {
				if m.Item(noteColorLabels[i]).Radio(edit.node.NoteColor == swatch.Name).Chosen() {
					color(swatch.Name)
				}
			}
		}})
	}
	if image, ok := e.SelectedImage(); ok {
		tools = append(tools, noteTool{label: "图片对齐", icon: noteAlignIcon, menu: func(m *ui.Menu) {
			for i, align := range [...]notedoc.ImageAlign{notedoc.AlignLeft, notedoc.AlignCenter, notedoc.AlignRight, notedoc.AlignFull} {
				if m.Item([...]string{"左对齐", "居中", "右对齐", "铺满"}[i]).Radio(image.Align == align).Chosen() {
					e.AlignImage(align)
				}
			}
		}}, noteTool{label: "删除图片", icon: icons["trash"], action: e.DeleteImage})
	}
	return tools
}

func noteToolbarWidth(count int) float32 { return float32(count*noteToolSize + 8) }

// NoteToolbar renders the shared editor commands, collapsing to a native
// menu when width is insufficient. A nil color callback omits note color.
func (a *desktop) NoteToolbar(c *ui.Context, edit *noteEditSession, width float32, color func(string)) ui.Element {
	commands := a.noteToolCommands(edit, color)
	w := noteToolbarWidth(len(commands))
	if w > width {
		w = noteToolbarWidth(1)
	}
	bar := a.chromeSurface(c, ui.Row(c.Key("note-tools")), 6).Label("便签编辑工具栏").
		Size(w, noteToolHeight).Padding(4).AlignItems(ui.Center).Shrink(0)
	available := func() bool { return a.noteSessionLive(edit) && !edit.tools.busy }
	execute := func(fn func()) {
		if !available() {
			return
		}
		fn()
		if !edit.tools.busy && edit.tools.linkEdit == nil {
			edit.input.Focus()
		}
	}
	return bar.Children(func() {
		if w < noteToolbarWidth(len(commands)) {
			disable(noteWindowButton(c, icons["more"], "更多编辑工具", c.Theme().Text), edit.tools.busy).
				Bind(&edit.tools.first).OnBlur(func() { edit.input.CheckBlur(c) }).Menu(func(m *ui.Menu) {
				if m.HasChoice() && !available() {
					return
				}
				for _, tool := range commands {
					if tool.menu != nil {
						m.Submenu(tool.label, func(sub *ui.Menu) { tool.menu(sub) })
					} else if m.Item(tool.label).Checked(tool.selected).Chosen() {
						execute(tool.action)
					}
				}
				// Native menu actions replay the builder, so refocus only
				// after a chosen command, including nested choices.
				if m.HasChoice() && !edit.tools.busy && edit.tools.linkEdit == nil {
					edit.input.Focus()
				}
			})
			return
		}
		for i, tool := range commands {
			b := noteWindowButton(c, tool.icon, tool.label, c.Theme().Text).Selected(tool.selected)
			if tool.selected {
				feedback(c, b, c.Theme().SurfacePressed, c.Theme().Text)
			}
			disable(b, edit.tools.busy).OnBlur(func() { edit.input.CheckBlur(c) })
			if i == 0 {
				b.Bind(&edit.tools.first)
			}
			if tool.menu == nil {
				b.OnClick(func() { execute(tool.action) })
			} else {
				b.Menu(func(m *ui.Menu) {
					if m.HasChoice() && !available() {
						return
					}
					tool.menu(m)
					if m.HasChoice() && !edit.tools.busy {
						edit.input.Focus()
					}
				})
			}
		}
	})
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
	edit.input.SetFocusScope(edit.tools.focus, func() bool { return edit.tools.busy || edit.tools.linkEdit != nil || edit.tools.file.busy })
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
