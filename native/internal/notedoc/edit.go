package notedoc

import "strings"

// State is a document and its current selection. Edits return a new value and
// share unmodified blocks and text with the original. Treat their slices as
// read-only while using them as editor snapshots.
type State struct {
	Doc Doc
	Sel Selection

	pending typingStyle
}

type typingStyle struct {
	marks     Marks
	link      string
	highlight Highlight
	set       bool
}

// NewState starts at the beginning of a normalized copy of doc. The zero
// State can also be used to start with an empty note.
func NewState(doc Doc) State {
	return State{Doc: doc.Normalize()}
}

func (s State) ready() State {
	if len(s.Doc.Blocks) == 0 {
		s.Doc = Doc{Blocks: []Block{{}}}
	}
	if s.Sel.Collapsed() {
		return s.placeCaret(s.Sel.Head, false)
	}

	start, end := s.Sel.Ordered()
	forward := s.Sel.Anchor == start
	start = s.snap(start, false)
	end = s.snap(end, true)
	if forward {
		s.Sel = Selection{Anchor: start, Head: end}
	} else {
		s.Sel = Selection{Anchor: end, Head: start}
	}
	return s
}

func (s State) snap(pos Pos, forward bool) Pos {
	if pos.Block < 0 {
		return Pos{}
	}
	blocks := s.Doc.Blocks
	if pos.Block >= len(blocks) {
		return Pos{len(blocks) - 1, blocks[len(blocks)-1].positionLen()}
	}
	if blocks[pos.Block].Kind == Image {
		pos.Offset = min(1, max(0, pos.Offset))
		return pos
	}
	start, end := graphemeBounds(blocks[pos.Block].PlainText(), pos.Offset)
	pos.Offset = start
	if forward {
		pos.Offset = end
	}
	return pos
}

func (s State) placeCaret(pos Pos, forward bool) State {
	s.Sel = caret(s.snap(pos, forward))
	return s
}

func (d Doc) replaceBlocks(start, end int, blocks []Block) Doc {
	next := make([]Block, len(d.Blocks)-(end-start)+len(blocks))
	copy(next, d.Blocks[:start])
	copy(next[start:], blocks)
	copy(next[start+len(blocks):], d.Blocks[end:])
	return Doc{Blocks: next}
}

func appendRange(dst []Run, block Block, start, end int) []Run {
	offset := 0
	for _, run := range block.Runs {
		next := offset + len(run.Text)
		if next > start && offset < end {
			run.Text = run.Text[max(start-offset, 0):min(end-offset, len(run.Text))]
			dst = appendRun(dst, run)
		}
		if next >= end {
			break
		}
		offset = next
	}
	return dst
}

func joinRuns(left Block, end int, content []Run, right Block, start int) []Run {
	var runs []Run
	runs = appendRange(runs, left, 0, end)
	for _, run := range content {
		runs = appendRun(runs, run)
	}
	return appendRange(runs, right, start, right.positionLen())
}

// replace splices the fragment into the range and puts the caret directly
// after the inserted text. The fragment's Block slice is owned by the caller
// of replace. Its Run slices are read-only.
func (s State) replace(start, end Pos, fragment []Block, adoptKind bool) State {
	left, right := s.Doc.Blocks[start.Block], s.Doc.Blocks[end.Block]
	if left.Kind == Image || right.Kind == Image || fragment[0].Kind == Image || fragment[len(fragment)-1].Kind == Image {
		return s.replaceImages(start, end, fragment, adoptKind)
	}
	first := left
	if adoptKind && start.Offset == 0 && left.Kind == Paragraph && fragment[0].Kind != Paragraph {
		first = fragment[0]
	}
	last := len(fragment) - 1
	at := Pos{start.Block + last, fragment[last].positionLen()}
	if last == 0 {
		first.Runs = joinRuns(left, start.Offset, fragment[0].Runs, right, end.Offset)
		at.Offset += start.Offset
	} else {
		first.Runs = joinRuns(left, start.Offset, fragment[0].Runs, Block{}, 0)
		fragment[last].Runs = joinRuns(fragment[last], at.Offset, nil, right, end.Offset)
	}
	fragment[0] = first
	s.Doc = s.Doc.replaceBlocks(start.Block, end.Block+1, fragment)
	return s.placeCaret(at, true)
}

// InlineStyle returns the marks and link that would apply to typed text.
// With a selection, the style is taken from its first selected character.
func (s State) InlineStyle() (Marks, string) {
	s = s.ready()
	style := s.inlineStyle()
	return style.marks, style.link
}

// InlineHighlight is the background color that would apply to typed text.
func (s State) InlineHighlight() Highlight {
	return s.ready().inlineStyle().highlight
}

func (s State) inlineStyle() typingStyle {
	if s.Sel.Collapsed() && s.pending.set {
		return s.pending
	}
	block := s.Doc.Blocks[s.Sel.Head.Block]
	offset := s.Sel.Head.Offset
	if !s.Sel.Collapsed() {
		start, _ := s.Sel.Ordered()
		block, offset = s.Doc.Blocks[start.Block], start.Offset+1
	}
	for _, run := range block.Runs {
		if offset <= len(run.Text) {
			return typingStyle{marks: run.Marks, link: run.Link, highlight: run.Highlight, set: true}
		}
		offset -= len(run.Text)
	}
	return typingStyle{set: true}
}

// InsertText replaces the selection with typed text. Line breaks split
// paragraphs. A completed single-line prefix can change the block kind.
func (s State) InsertText(text string) State {
	s = s.ready()
	if text == "" {
		return s
	}
	lines := strings.Split(normalizeNewlines(text), "\n")
	style := s.inlineStyle()
	blocks := make([]Block, len(lines))
	for i, line := range lines {
		if line != "" {
			blocks[i].Runs = []Run{{Text: line, Marks: style.marks, Link: style.link, Highlight: style.highlight}}
		}
	}
	start, end := s.Sel.Ordered()
	s = s.replace(start, end, blocks, false)
	if len(lines) == 1 && strings.HasSuffix(text, " ") {
		s = s.applyTypedPrefix()
	}
	return s
}

func (s State) applyTypedPrefix() State {
	pos := s.Sel.Head
	block := s.Doc.Blocks[pos.Block]
	if pos.Offset < 2 || pos.Offset > 6 || block.Kind != Paragraph && block.Kind != Bullet {
		return s
	}
	prefix := block.PlainText()[:pos.Offset]
	var kind BlockKind
	level := block.Level
	if prefix == "[] " || prefix == "[ ] " && block.Kind == Bullet {
		kind = Task
	} else if block.Kind == Paragraph {
		switch prefix {
		case "- ":
			kind = Bullet
		case "1. ":
			kind = Ordered
		case "- [ ] ":
			kind = Task
		case "# ", "## ", "### ":
			kind, level = Heading, len(prefix)-1
		}
	}
	if kind == Paragraph {
		return s
	}
	next := blockStyle(kind, level, false)
	next.Runs = appendRange(nil, block, pos.Offset, block.positionLen())
	s.Doc = s.Doc.replaceBlocks(pos.Block, pos.Block+1, []Block{next})
	return s.placeCaret(Pos{pos.Block, 0}, false)
}

// DeleteSelection removes the selected text and any selected block breaks.
func (s State) DeleteSelection() State {
	s = s.ready()
	if s.Sel.Collapsed() {
		return s
	}
	start, end := s.Sel.Ordered()
	if start.Block == end.Block && s.Doc.Blocks[start.Block].Kind == Image {
		return s.DeleteImage(start.Block)
	}
	return s.replace(start, end, []Block{{}}, false)
}

// DeleteBackward deletes the preceding grapheme. At the start of a formatted
// block it first converts the block to a paragraph, then joins on the next key.
func (s State) DeleteBackward() State {
	s = s.ready()
	if !s.Sel.Collapsed() {
		return s.DeleteSelection()
	}
	pos := s.Sel.Head
	block := s.Doc.Blocks[pos.Block]
	if block.Kind == Image {
		return s.selectImage(pos.Block)
	}
	if pos.Offset == 0 && block.Kind != Paragraph {
		return s.SetBlockKind(Paragraph, 0)
	}
	start := s.moveHead(pos, GraphemeLeft)
	if s.Doc.Blocks[start.Block].Kind == Image {
		return s.selectImage(start.Block)
	}
	if start == pos {
		return s
	}
	return s.replace(start, pos, []Block{{}}, false)
}

// DeleteForward deletes the following grapheme or joins the following block
// when the caret is at the end of a block.
func (s State) DeleteForward() State {
	s = s.ready()
	if !s.Sel.Collapsed() {
		return s.DeleteSelection()
	}
	start := s.Sel.Head
	if s.Doc.Blocks[start.Block].Kind == Image {
		return s.selectImage(start.Block)
	}
	end := s.moveHead(start, GraphemeRight)
	if s.Doc.Blocks[end.Block].Kind == Image {
		return s.selectImage(end.Block)
	}
	if end == start {
		return s
	}
	return s.replace(start, end, []Block{{}}, false)
}

// MergeWithNext joins the caret's block with the next block, keeping the
// first block's kind and putting the caret at the join.
func (s State) MergeWithNext() State {
	s = s.ready()
	i := s.Sel.Head.Block
	if i+1 == len(s.Doc.Blocks) {
		return s
	}
	if s.Doc.Blocks[i].Kind == Image || s.Doc.Blocks[i+1].Kind == Image {
		return s
	}
	start := Pos{i, s.Doc.Blocks[i].positionLen()}
	return s.replace(start, Pos{i + 1, 0}, []Block{{}}, false)
}

// Enter replaces the selection and splits the current block. A list item
// continues as a new item, unless it is empty. A new task is unchecked.
func (s State) Enter() State {
	s = s.DeleteSelection()
	pos := s.Sel.Head
	block := s.Doc.Blocks[pos.Block]
	size := block.positionLen()
	if block.Kind == Image {
		i := pos.Block + pos.Offset
		s.Doc = s.Doc.replaceBlocks(i, i, []Block{{}})
		return s.WithSelection(caret(Pos{Block: i}))
	}
	if size == 0 && block.Kind.isList() {
		return s.SetBlockKind(Paragraph, 0)
	}
	next := blockStyle(block.Kind, block.Level, false)
	if block.Kind == Heading && pos.Offset == size {
		next = Block{}
	}
	return s.replace(pos, pos, []Block{{}, next}, false)
}

// SelectedDoc returns the selected fragment, preserving block and run styles.
func (s State) SelectedDoc() Doc {
	s = s.ready()
	start, end := s.Sel.Ordered()
	if start == end {
		return Doc{Blocks: []Block{{}}}
	}
	blocks := make([]Block, end.Block-start.Block+1)
	copy(blocks, s.Doc.Blocks[start.Block:end.Block+1])
	if start.Block == end.Block {
		blocks[0].Runs = appendRange(nil, blocks[0], start.Offset, end.Offset)
	} else {
		blocks[0].Runs = appendRange(nil, blocks[0], start.Offset, blocks[0].positionLen())
		last := len(blocks) - 1
		blocks[last].Runs = appendRange(nil, blocks[last], 0, end.Offset)
		if blocks[0].Kind == Image && start.Offset == 1 {
			blocks[0] = Block{}
		}
		if blocks[last].Kind == Image && end.Offset == 0 {
			blocks[last] = Block{}
		}
	}
	return Doc{Blocks: blocks}
}

// InsertFragment replaces the selection with a document fragment. The first
// block adopts the fragment's kind when pasting at the start of a paragraph.
// Other fragment block kinds and inline styles are preserved.
func (s State) InsertFragment(doc Doc) State {
	s = s.ready()
	if len(doc.Blocks) == 0 {
		return s
	}
	start, end := s.Sel.Ordered()
	blocks := doc.Normalize().Blocks
	if start == end && len(blocks) == 1 && blocks[0].Kind == Paragraph && len(blocks[0].Runs) == 0 {
		return s
	}
	s.pending = typingStyle{}
	return s.replace(start, end, blocks, true)
}
