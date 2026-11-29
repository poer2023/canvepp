package noteview

import (
	"strings"
	"sync"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

// InitialSelection controls the caret when an editor is created.
type InitialSelection uint8

const (
	SelectEnd InitialSelection = iota
	SelectStart
	SelectAll
)

// CommitReason identifies an action that ends an editing session.
type CommitReason uint8

const (
	CommitBlur CommitReason = iota + 1
	CommitEscape
	CommitShortcut
)

// EditorOptions configure one note and the callbacks that run on its UI thread.
type EditorOptions struct {
	Markdown         string
	InitialSelection InitialSelection
	// InitialPoint positions the caret on first layout, in unscaled points
	// relative to the top-left of the content area.
	InitialPoint *ui.Point
	// OnChange receives canonical storage Markdown after each document change.
	OnChange func(markdown string)
	// OnCommit runs once per focus session, even if the content did not change.
	OnCommit func(reason CommitReason)
	// KeepEditing keeps the caret focused after the commit shortcut.
	KeepEditing bool
	// OnTab moves focus when Tab cannot indent or outdent the current block.
	OnTab func(backwards bool)
	// OnEditLink asks the host to supply a destination. Applying "" removes
	// the link. Apply on the UI thread while the session and selection match.
	OnEditLink  func(current string, apply func(destination string))
	OnOpenLink  func(destination string)
	OnOpenImage func(notedoc.ImageAttrs)
	// OnEscape consumes Escape while the host is transferring focus to a modal.
	OnEscape  func() bool
	ImageMenu func(*ui.Menu, notedoc.ImageAttrs)
	// ReadOnlyReferences lets a permanently locked preview follow references.
	ReadOnlyReferences bool
	// OnPasteImage enables clipboard images in addition to text.
	OnPasteImage func([]byte)
	// InsertLinkText inserts an address as linked text at an empty caret.
	InsertLinkText bool
	// LastHighlight optionally shares the most recent color between editors.
	LastHighlight func() notedoc.Highlight
}

// Editor owns the working document, undo history and scroll state for one note.
// Use it on the host's UI thread and keep its View key stable across frames.
type Editor struct {
	options        EditorOptions
	state          notedoc.State
	history        notedoc.History
	sink           ui.TextSinkHandle
	focused        bool
	bodyFocused    bool
	locked         bool
	selectionEpoch uint64
	focusGroup     ui.Element
	keepFocus      func() bool
	lastHighlight  notedoc.Highlight
	resize         *editorImageResize
	contextImage   notedoc.ImageAttrs
	layoutResize   int
	redraw         func()
	markdown       string
	plainText      string
	markdownValid  bool
	plainValid     bool
	baseline       notedoc.Doc
	baselineText   string
	baselineValid  bool

	upstream bool
	goalX    float32
	hasGoalX bool
	marked   string
	drag     *editorDrag

	cache      Cache
	ascent     map[measureKey]float32
	layout     *Layout
	layoutDoc  notedoc.Doc
	layoutMark Composition
	style      Style
	zoom       float32
	width      float32
	height     float32
	scrollY    float32
	reveal     bool
}

// NewEditor parses the initial Markdown. The default caret is at the end.
func NewEditor(options EditorOptions) *Editor {
	e := &Editor{state: notedoc.NewState(notedoc.Parse(options.Markdown)), reveal: true, zoom: 1, lastHighlight: notedoc.HighlightYellow}
	options.Markdown = ""
	e.options = options
	e.baseline = e.state.Doc
	switch options.InitialSelection {
	case SelectStart:
	case SelectAll:
		e.SelectAll()
	default:
		e.state = e.state.Move(notedoc.DocumentEnd, false)
	}
	return e
}

// Markdown returns canonical storage Markdown. The result is memoized for the
// current document so drafts, commits and a source preview can share it.
func (e *Editor) Markdown() string {
	if !e.markdownValid {
		e.markdown = e.state.Doc.Markdown()
		e.markdownValid = true
	}
	return e.markdown
}

// Dirty reports whether the document differs from the initial or last
// acknowledged Markdown. Ending a focus session does not acknowledge a write.
func (e *Editor) Dirty() bool {
	if sameEditorDocument(e.baseline, e.state.Doc) {
		return false
	}
	if !e.baselineValid {
		e.baselineText = e.baseline.Markdown()
		e.baselineValid = true
	}
	return e.Markdown() != e.baselineText
}

// MarkCommitted acknowledges the canonical Markdown the host saved. Pass the
// saved snapshot so a later edit stays dirty if a write completed asynchronously.
func (e *Editor) MarkCommitted(markdown string) {
	e.baseline = notedoc.Doc{}
	e.baselineText, e.baselineValid = markdown, true
	if e.Markdown() == markdown {
		e.baseline = e.state.Doc
	}
}

// Focus focuses the current view, or requests focus on its first mount.
func (e *Editor) Focus() {
	if !e.locked {
		e.sink.Focus()
	}
}

// Blur ends the current focus session and releases the native text sink.
func (e *Editor) Blur() {
	e.sink.Blur()
	e.finish(CommitBlur)
}

// SetLocked pauses input while the host is closing or waiting for a save.
func (e *Editor) SetLocked(locked bool) {
	e.locked = locked
	if locked {
		e.resize = nil
		e.sink.Blur()
	}
}

// Reload replaces the editor contents after a change in the owning canvas.
func (e *Editor) Reload(markdown string) {
	e.state = notedoc.NewState(notedoc.Parse(markdown)).Move(notedoc.DocumentEnd, false)
	e.history = notedoc.History{}
	e.marked, e.drag, e.resize = "", nil, nil
	e.upstream, e.hasGoalX, e.reveal = false, false, true
	e.markdownValid, e.plainValid, e.baselineValid = false, false, false
	e.baseline = e.state.Doc
	e.selectionEpoch++
	if e.redraw != nil {
		e.redraw()
	}
}

// Undo and Redo consume the corresponding host editing-menu actions.
func (e *Editor) Undo() { e.changeHistory(false) }
func (e *Editor) Redo() { e.changeHistory(true) }

func (e *Editor) changeHistory(redo bool) {
	if !e.locked && e.marked == "" && e.resize == nil {
		e.undo(redo)
		if e.redraw != nil {
			e.redraw()
		}
	}
}

// SelectAll selects the entire document without modifying its content.
func (e *Editor) SelectAll() {
	e.selectAll()
	if e.redraw != nil {
		e.redraw()
	}
}

func (e *Editor) selectAll() {
	e.hasGoalX = false
	start := e.state.Move(notedoc.DocumentStart, false)
	e.selectState(start.Move(notedoc.DocumentEnd, true), false)
}

func (e *Editor) plain() string {
	if !e.plainValid {
		if blocks := e.state.Doc.Blocks; len(blocks) == 1 {
			e.plainText = blocks[0].PlainText()
		} else {
			e.plainText = e.state.Doc.PlainText()
		}
		e.plainValid = true
	}
	return e.plainText
}

func sameEditorDocument(a, b notedoc.Doc) bool {
	return len(a.Blocks) == len(b.Blocks) && (len(a.Blocks) == 0 || &a.Blocks[0] == &b.Blocks[0])
}

func (e *Editor) setState(next notedoc.State) {
	changed := !sameEditorDocument(e.state.Doc, next.Doc)
	var before string
	if changed && e.options.OnChange != nil {
		before = e.Markdown()
	}
	e.selectionEpoch++
	e.state, e.upstream, e.hasGoalX, e.reveal = next, false, false, true
	if changed {
		e.markdownValid, e.plainValid = false, false
		if fn := e.options.OnChange; fn != nil {
			if after := e.Markdown(); after != before {
				fn(after)
			}
		}
	}
}

func (e *Editor) edit(next notedoc.State, kind notedoc.EditKind, at time.Time) {
	e.history.Record(e.state, next, kind, at)
	e.setState(next)
}

func (e *Editor) selectState(next notedoc.State, upstream bool) {
	e.history.BreakGroup()
	if next.Sel != e.state.Sel {
		e.selectionEpoch++
	}
	e.state, e.upstream, e.reveal = next, upstream, true
}

func (e *Editor) selectCaret(caret Caret, extend bool) {
	anchor := caret.Pos
	if extend {
		anchor = e.state.Sel.Anchor
	}
	e.selectState(e.state.WithSelection(notedoc.Selection{Anchor: anchor, Head: caret.Pos}), caret.Upstream)
}

func (e *Editor) onFocus() {
	e.bodyFocused = true
	if !e.focused {
		e.focused, e.reveal = true, true
		e.history.BreakGroup()
	}
}

func (e *Editor) finish(reason CommitReason) {
	if !e.focused {
		return
	}
	e.history.BreakGroup()
	if reason != CommitShortcut || !e.options.KeepEditing {
		e.selectionEpoch++
		e.focused, e.bodyFocused, e.marked, e.drag, e.resize, e.hasGoalX = false, false, "", nil, nil, false
		if reason != CommitBlur {
			e.sink.Blur()
		}
	}
	if fn := e.options.OnCommit; fn != nil {
		fn(reason)
	}
}

func (e *Editor) compose(text string) {
	if e.marked == text {
		return
	}
	if e.marked == "" {
		e.history.BreakGroup()
	}
	e.marked, e.reveal = text, true
}

func (e *Editor) typeText(text string, fromIME bool, at time.Time) {
	if text == "" {
		return
	}
	e.marked = ""
	kind := notedoc.EditTyping
	if fromIME {
		kind = notedoc.EditComposition
	}
	e.edit(e.state.InsertText(text), kind, at)
}

// Clipboard Markdown can contain external line breaks or HTML around
// overlapping marks. Retain the original fragment for an editor-to-editor paste.
var editorClipboard struct {
	sync.Mutex
	text string
	doc  notedoc.Doc
}

func (e *Editor) copyText() string {
	if e.state.Sel.Collapsed() {
		return ""
	}
	doc := e.state.SelectedDoc()
	text := doc.ExportMarkdown()
	if text != "" {
		editorClipboard.Lock()
		editorClipboard.text, editorClipboard.doc = text, doc
		editorClipboard.Unlock()
	}
	return text
}

func (e *Editor) pasteText(text string, at time.Time) {
	if text == "" {
		return
	}
	editorClipboard.Lock()
	doc := editorClipboard.doc
	matches := editorClipboard.text == text || editorClipboard.text == strings.ReplaceAll(text, "\r\n", "\n")
	editorClipboard.Unlock()
	if !matches {
		doc = notedoc.FromPlainText(text)
	}
	e.edit(e.state.InsertFragment(doc), notedoc.EditOther, at)
}

func (e *Editor) requestLink() {
	fn := e.options.OnEditLink
	if fn == nil || e.locked || e.marked != "" || e.resize != nil {
		return
	}
	e.history.BreakGroup()
	apply := e.AtSelection()
	_, link := e.state.InlineStyle()
	fn(link, func(destination string) {
		apply(func(s notedoc.State) notedoc.State {
			destination = strings.TrimSpace(destination)
			if destination != "" && link == "" && s.Sel.Collapsed() && e.options.InsertLinkText {
				return s.InsertFragment(notedoc.Doc{Blocks: []notedoc.Block{{Runs: []notedoc.Run{{Text: destination, Link: destination}}}}})
			}
			return s.SetLink(destination)
		})
	})
}
