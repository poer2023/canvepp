package main

import (
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

type canvasTextSearchEntry struct {
	raw, plain, title string
	note              bool
	prefixes          readingPrefixes
}

type canvasTextSearch struct {
	revision      int
	notesRevision uint64
	entries       map[string]*canvasTextSearchEntry
	query         libraryQuery
	match         string
}

func (e *Editor) matchCanvas(query libraryQuery) (nodeID string, matched bool) {
	if e.Project.DeletedAt != "" {
		return "", false
	}
	if len(query) == 0 {
		return "", true
	}
	cache := &e.textSearch
	if cache.entries == nil || cache.revision != e.Project.Revision || cache.notesRevision != e.notesRevision() {
		entries := make(map[string]*canvasTextSearchEntry)
		for _, n := range e.Project.Graph.Nodes {
			if !n.holdsText() || !e.visible(n) {
				continue
			}
			n = e.resolvedNote(n)
			entry, ok := cache.entries[n.ID]
			if !ok || entry.raw != n.Config.Text || entry.title != n.Name || entry.note != n.isNote() {
				plain := n.Config.Text
				if n.isNote() {
					plain = n.Name + "\n" + notedoc.Parse(plain).PlainText()
				}
				entry = &canvasTextSearchEntry{raw: n.Config.Text, title: n.Name, plain: normalizeSearchText(plain), note: n.isNote()}
			}
			entries[n.ID] = entry
		}
		*cache = canvasTextSearch{revision: e.Project.Revision, notesRevision: e.notesRevision(), entries: entries}
	}
	if !slices.Equal(query, cache.query) {
		cache.query, cache.match = query, ""
		for _, n := range e.Project.Graph.Nodes {
			if entry, ok := cache.entries[n.ID]; ok && query.matchesNormalized(entry.plain, &entry.prefixes) {
				cache.match = n.ID
				break
			}
		}
	}
	return cache.match, cache.match != "" || query.matches(e.Project.Name)
}

func (a *desktop) openCanvasSearchResult(e *Editor, nodeID string) {
	if e.Project.DeletedAt != "" {
		return
	}
	a.chooseSession(e)
	if n := e.Node(nodeID); n != nil && n.holdsText() {
		a.selectLocatedCanvasNode(e, nodeID)
	}
}

func canvasSearchTarget(e *Editor, nodeID string) (icon, label string) {
	if n := e.Node(nodeID); n != nil {
		if n.isNote() {
			return "sticky-note", "定位便签"
		}
		if n.isText() {
			return "text-lines", "定位文字"
		}
	}
	return "", "打开画布"
}

func (a *desktop) useNoteAsPrompt(e *Editor, n *Node) {
	if n == nil || !n.isNote() || a.editor != e || len(e.Selection) != 1 || !e.Selection[n.ID] {
		return
	}
	body := notedoc.Parse(a.canvasNoteForPaint(e, *n).Config.Text).PlainText()
	a.syncDraft()
	a.syncImageDrawer()
	a.prompt, a.notePromptID = body, n.ID
	a.openCreation()
	a.panel.Open = true
}

func (a *desktop) notePromptNode() *Node {
	e := a.editor
	if a.notePromptID != "" && e != nil && e == a.draftEditor && len(e.Selection) == 1 && e.Selection[a.notePromptID] {
		if n := e.Node(a.notePromptID); n != nil && n.isNote() {
			return n
		}
	}
	return nil
}

const assistantTextBudget = 6000

type assistantCanvasText struct {
	Kind     string `json:"kind"`
	Markdown string `json:"markdown"`
	Selected bool   `json:"selected,omitempty"`
}

func assistantNodeText(n Node, selected bool) assistantCanvasText {
	if n.isNote() {
		return assistantCanvasText{Kind: "note", Markdown: notedoc.Parse(n.Config.Text).ExportMarkdown(), Selected: selected}
	}
	return assistantCanvasText{Kind: "text", Markdown: notedoc.FromPlainText(n.Config.Text).ExportMarkdown(), Selected: selected}
}

func collectAssistantCanvasText(e *Editor, selectedNotesOnly bool) []assistantCanvasText {
	var items []assistantCanvasText
	// Notes lead the selected group so a preset always retains its source
	// even if a legacy canvas has more selections than the text budget.
	for _, wantNote := range []bool{true, false} {
		if selectedNotesOnly && !wantNote {
			break
		}
		for _, n := range e.Project.Graph.Nodes {
			if n.holdsText() && n.isNote() == wantNote && e.Selection[n.ID] && e.visible(n) {
				if item := assistantNodeText(e.resolvedNote(n), true); strings.TrimSpace(item.Markdown) != "" {
					items = append(items, item)
				}
			}
		}
	}
	remaining := assistantTextBudget
	// Share the budget among selected nodes when their combined text is too
	// large. Short bodies can use less and leave the balance for longer ones.
	lengths := make([]int, len(items))
	for i, item := range items {
		lengths[i] = utf8.RuneCountInString(item.Markdown)
	}
	slices.Sort(lengths)
	share, extra := remaining, 0
	for i, length := range lengths {
		share = remaining / (len(lengths) - i)
		if length > share {
			extra = remaining % (len(lengths) - i)
			break
		}
		remaining -= length
	}
	remaining = assistantTextBudget
	for i := range items {
		if remaining == 0 {
			items = items[:i]
			break
		}
		limit := max(1, share)
		if extra > 0 && utf8.RuneCountInString(items[i].Markdown) > limit {
			limit++
			extra--
		}
		items[i].Markdown = clipAssistantText(items[i].Markdown, min(remaining, limit))
		remaining -= utf8.RuneCountInString(items[i].Markdown)
	}
	if selectedNotesOnly {
		return items
	}
	for _, n := range e.Project.Graph.Nodes {
		if remaining == 0 {
			break
		}
		if n.holdsText() && !e.Selection[n.ID] && e.visible(n) {
			item := assistantNodeText(e.resolvedNote(n), false)
			if strings.TrimSpace(item.Markdown) != "" {
				item.Markdown = clipAssistantText(item.Markdown, remaining)
				items = append(items, item)
				remaining -= utf8.RuneCountInString(item.Markdown)
			}
		}
	}
	return items
}

func clipAssistantText(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	last, count := 0, 0
	for i := range text {
		if count == limit {
			return text[:last] + "…"
		}
		last = i
		count++
	}
	return text
}

type assistantTextContext struct {
	target        *Editor
	revision      int
	notesRevision uint64
	selection     map[string]bool
	items         []assistantCanvasText
	noteCount     int
	selectedNotes int
}

func (s *assistantTextContext) matches(e *Editor) bool {
	return s.target == e && (e == nil || s.revision == e.Project.Revision && s.notesRevision == e.notesRevision() && maps.Equal(s.selection, e.Selection))
}

func (b *assistantBar) canvasText(e *Editor) *assistantTextContext {
	s := &b.textContext
	if !s.matches(e) {
		*s = assistantTextContext{target: e}
		if e != nil {
			s.revision, s.notesRevision, s.selection = e.Project.Revision, e.notesRevision(), maps.Clone(e.Selection)
			s.items = collectAssistantCanvasText(e, false)
			for _, item := range s.items {
				if item.Kind == "note" && item.Markdown != "" {
					s.noteCount++
					if item.Selected {
						s.selectedNotes++
					}
				}
			}
		}
	}
	return s
}

func (a *desktop) refreshAssistantTextContext() {
	if b := a.assistant; b != nil && b.visible && !b.busy && b.win != nil && !b.textContext.matches(a.assistantCanvas(b.projectID)) {
		b.win.Invalidate()
	}
}

type assistantNotePreset struct{ title, prompt string }

var assistantNotePresets = [...]assistantNotePreset{
	{"需求整理", "整理项目目标、受众、交付物、规格与限制，列出待确认的问题。"},
	{"进度判断", "概括当前阶段、已完成和待完成的工作，指出阻塞点。仅在有依据时估计完成度。"},
	{"下一步动作", "按优先级列出接下来可执行的动作，写明依赖和验收结果。"},
	{"风险扫描", "列出主要交付风险和阻塞点，说明影响、判断依据及缓解动作。"},
	{"交付清单", "生成交付前可逐一核对的清单，涵盖文件、规格、质量检查和交付确认。"},
}

func (a *desktop) assistantNoteMenu(c *ui.Context, b *assistantBar, target *Editor) {
	available := target != nil && len(selectedNoteIDs(target)) > 0
	t := c.Theme()
	iconControl(c, "log", "便签整理", "便签整理 · 根据选中便签提问并将回复存为便签", ui.Transparent, t.Text, !available || b.busy || b.attaching).
		Margin(0, 0, assistantPadY, 0).Menu(func(m *ui.Menu) {
		for _, preset := range assistantNotePresets {
			if m.Item(preset.title).Chosen() {
				a.submitAssistant(&preset, a.publish)
			}
		}
	})
}

func selectedNoteIDs(e *Editor) []string {
	var ids []string
	for id, selected := range e.Selection {
		if n := e.Node(id); selected && n != nil && n.isNote() {
			ids = append(ids, id)
		}
	}
	return ids
}

const noteLinkGap = 24

// nearbyNotePoint places a new note by existing nodes without changing the
// selection. It returns false when all the anchors are absent.
func nearbyNotePoint(e *Editor, ids []string) (Point, bool) {
	right, top := math.Inf(-1), math.Inf(1)
	for _, id := range ids {
		if n := e.Node(id); n != nil {
			r := nodeRect(*n, e.Assets)
			right, top = max(right, r.X+r.W), min(top, r.Y)
		}
	}
	return Point{right + noteLinkGap, top}, !math.IsInf(right, -1)
}

type assistantNoteDestination struct {
	ids      []string
	fallback Point
}

func (a *desktop) saveLatestAssistantReply() {
	b := a.assistant
	if b == nil || b.busy || b.chat.Reply == "" {
		return
	}
	e := a.assistantCanvas(b.projectID)
	if e == nil {
		b.error = "请重新选择画布"
		return
	}
	b.error = ""
	var ids []string
	for id, selected := range e.Selection {
		if selected {
			ids = append(ids, id)
		}
	}
	center := e.World(Point{a.canvasW / 2, a.canvasH / 2})
	size := currentNoteSize()
	center.X -= size.X / 2
	center.Y -= size.Y / 2
	a.saveAssistantReplyNote(b, e, b.chat.Reply, assistantNoteDestination{ids, center})
}

func (a *desktop) saveAssistantReplyNote(b *assistantBar, e *Editor, reply string, destination assistantNoteDestination) {
	b.noteNotice = ""
	if e == nil || e.Project.DeletedAt != "" || a.assistantCanvas(e.Project.ID) != e {
		b.error = "无法存为便签：目标画布已不可用"
		return
	}
	at, ok := nearbyNotePoint(e, destination.ids)
	if !ok {
		at = destination.fallback
	}
	n := newNoteNode(e.Project.ID, at, a.notes.color)
	body, clipped := assistantReplyNoteBody(reply)
	n.Config.Text = body
	if err := e.addNamed([]Node{n}, nil, "助手回复存为便签", false); err != nil {
		b.error = "无法存为便签：" + err.Error()
		return
	}
	b.noteNotice = "已存为便签"
	if clipped {
		b.noteNotice = "已存为便签，正文已截断至 64 KiB 以内"
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func assistantReplyNoteBody(reply string) (string, bool) {
	// Markdown escaping can make the stored form larger than the input.
	end := min(len(reply), maxNoteBodyBytes)
	for end < len(reply) && !utf8.RuneStart(reply[end]) {
		end--
	}
	body := notedoc.FromPlainText(reply[:end]).Markdown()
	if len(body) <= maxNoteBodyBytes {
		return body, end < len(reply)
	}
	low, high := 0, end
	for low < high {
		mid := low + (high-low+1)/2
		at := mid
		for at < len(reply) && !utf8.RuneStart(reply[at]) {
			at--
		}
		if candidate := notedoc.FromPlainText(reply[:at]).Markdown(); len(candidate) <= maxNoteBodyBytes {
			low, body = mid, candidate
		} else {
			high = mid - 1
		}
	}
	return body, true
}
