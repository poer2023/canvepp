package notedoc

import (
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
)

// Collapsed reports whether the selection contains only a caret.
func (s Selection) Collapsed() bool {
	return s.Anchor == s.Head
}

// Ordered returns the start and end of the selection in document order.
func (s Selection) Ordered() (start, end Pos) {
	if s.Anchor.Block > s.Head.Block ||
		s.Anchor.Block == s.Head.Block && s.Anchor.Offset > s.Head.Offset {
		return s.Head, s.Anchor
	}
	return s.Anchor, s.Head
}

// Movement identifies a horizontal or logical caret movement.
type Movement uint8

const (
	GraphemeLeft Movement = iota
	GraphemeRight
	WordStart
	WordEnd
	BlockStart
	BlockEnd
	DocumentStart
	DocumentEnd
)

// WithSelection sets the selection, snaps its endpoints to grapheme
// boundaries, and resets typing to the style at the new caret.
func (s State) WithSelection(sel Selection) State {
	s.Sel = sel
	s.pending = typingStyle{}
	return s.ready()
}

// Move moves the head (or collapses to the near edge for an unextended
// left/right movement when text is selected). Word movements treat individual
// Han characters and symbol graphemes as separate stops.
func (s State) Move(movement Movement, extend bool) State {
	s = s.ready()
	head := s.Sel.Head
	if !extend && !s.Sel.Collapsed() {
		start, end := s.Sel.Ordered()
		if movement == GraphemeLeft {
			return s.WithSelection(caret(start))
		}
		if movement == GraphemeRight {
			return s.WithSelection(caret(end))
		}
	}
	target := s.moveHead(head, movement)
	if extend {
		return s.WithSelection(Selection{Anchor: s.Sel.Anchor, Head: target})
	}
	return s.WithSelection(caret(target))
}

func (s State) moveHead(pos Pos, movement Movement) Pos {
	blocks := s.Doc.Blocks
	switch movement {
	case DocumentStart:
		return Pos{}
	case DocumentEnd:
		return Pos{len(blocks) - 1, blocks[len(blocks)-1].positionLen()}
	case BlockStart:
		return Pos{pos.Block, 0}
	case BlockEnd:
		return Pos{pos.Block, blocks[pos.Block].positionLen()}
	}

	block := blocks[pos.Block]
	switch movement {
	case GraphemeLeft:
		if pos.Offset > 0 {
			if block.Kind == Image {
				return Pos{Block: pos.Block}
			}
			start, _ := graphemeBounds(block.PlainText(), pos.Offset-1)
			return Pos{pos.Block, start}
		}
		if pos.Block > 0 {
			return Pos{pos.Block - 1, blocks[pos.Block-1].positionLen()}
		}
	case GraphemeRight:
		if pos.Offset < block.positionLen() {
			if block.Kind == Image {
				return Pos{pos.Block, 1}
			}
			text := block.PlainText()
			_, end := graphemeBounds(text, pos.Offset+1)
			return Pos{pos.Block, end}
		}
		if pos.Block+1 < len(blocks) {
			return Pos{pos.Block + 1, 0}
		}
	case WordStart:
		for i, offset := pos.Block, pos.Offset; i >= 0; i-- {
			block := blocks[i]
			if i != pos.Block {
				offset = block.positionLen()
			}
			if block.Kind == Image {
				if offset == 1 {
					return Pos{Block: i}
				}
			} else if offset, ok := wordBoundary(block.PlainText(), offset, true); ok {
				return Pos{i, offset}
			}
		}
		return Pos{}
	case WordEnd:
		for i, offset := pos.Block, pos.Offset; i < len(blocks); i++ {
			if i != pos.Block {
				offset = 0
			}
			block := blocks[i]
			if block.Kind == Image {
				if offset == 0 {
					return Pos{i, 1}
				}
			} else if offset, ok := wordBoundary(block.PlainText(), offset, false); ok {
				return Pos{i, offset}
			}
		}
		return Pos{len(blocks) - 1, blocks[len(blocks)-1].positionLen()}
	}
	return pos
}

// graphemeBounds returns the boundaries enclosing offset. At a boundary it
// returns offset twice. The input is an entire block so clusters can cross runs.
func graphemeBounds(text string, offset int) (start, end int) {
	offset = min(max(offset, 0), len(text))
	// Adjacent ASCII bytes break except CR LF, which never appear in a block.
	if offset == 0 || offset == len(text) ||
		text[offset-1] < utf8.RuneSelf && text[offset] < utf8.RuneSelf {
		return offset, offset
	}

	var seg segmenter.Segmenter
	if text[offset-1] < utf8.RuneSelf && utf8.RuneStart(text[offset]) {
		// After ASCII, the contextual Unicode rules cannot join to the
		// next rune. Check the pair for marks and other local rules before
		// falling back to scanning the enclosing cluster.
		_, size := utf8.DecodeRuneInString(text[offset:])
		if seg.InitWithString(text[offset-1:offset+size]) == nil {
			it := seg.GraphemeIterator()
			if it.Next() && it.Grapheme().LengthInBytes == 1 {
				return offset, offset
			}
		}
	}
	if seg.InitWithString(text) != nil {
		seg.Init([]rune(text))
	}
	it := seg.GraphemeIterator()
	for it.Next() {
		end = advanceRunes(text, start, len(it.Grapheme().Text))
		if end == offset {
			return offset, offset
		}
		if end > offset {
			return start, end
		}
		start = end
	}
	return offset, offset
}

func wordBoundary(text string, offset int, left bool) (int, bool) {
	var seg segmenter.Segmenter
	seg.Init([]rune(text))
	it := seg.GraphemeIterator()
	boundary := -1
	consider := func(start, end int) bool {
		if left {
			if start >= offset {
				return true
			}
			boundary = start
		} else if end > offset {
			boundary = end
			return true
		}
		return false
	}
	start, wordStart := 0, -1
	for it.Next() {
		cluster := it.Grapheme().Text
		end := advanceRunes(text, start, len(cluster))
		first := cluster[0]
		next, _ := utf8.DecodeRuneInString(text[end:])
		apostrophe := (first == '\'' || first == '’') && wordStart >= 0 &&
			unicode.IsLetter(next) && !unicode.Is(unicode.Han, next)
		if wordLetter(first) || apostrophe {
			if wordStart < 0 {
				wordStart = start
			}
		} else {
			if wordStart >= 0 {
				if consider(wordStart, start) {
					return boundary, boundary >= 0
				}
				wordStart = -1
			}
			if (unicode.Is(unicode.Han, first) || unicode.IsSymbol(first)) && consider(start, end) {
				return boundary, boundary >= 0
			}
		}
		start = end
	}
	if wordStart >= 0 {
		consider(wordStart, len(text))
	}
	return boundary, boundary >= 0
}

func advanceRunes(text string, offset, count int) int {
	for range count {
		_, width := utf8.DecodeRuneInString(text[offset:])
		offset += width
	}
	return offset
}

func wordLetter(r rune) bool {
	return r == '_' || unicode.IsNumber(r) || unicode.IsLetter(r) && !unicode.Is(unicode.Han, r)
}

func caret(pos Pos) Selection {
	return Selection{Anchor: pos, Head: pos}
}
