package notedoc

import "strings"

// SetHighlight sets the selected text's background color. NoHighlight
// clears it. At a caret it sets the color for subsequent typing.
func (s State) SetHighlight(color Highlight) State {
	s = s.ready()
	color = normalizeHighlight(color)
	start, end := s.Sel.Ordered()
	if start == end {
		s.pending = s.inlineStyle()
		s.pending.highlight = color
		return s
	}
	return s.format(start, end, func(run Run) Run {
		run.Highlight = color
		return run
	})
}

// InsertFileLink replaces the selection with the file name linked to id.
// Invalid IDs and empty names leave the document unchanged.
func (s State) InsertFileLink(id, name string) State {
	link := filePrefix + id
	name = strings.ReplaceAll(normalizeNewlines(name), "\n", " ")
	if FileRefID(link) == "" || name == "" {
		return s
	}
	return s.InsertFragment(Doc{Blocks: []Block{{Runs: []Run{{Text: name, Link: link}}}}})
}

// InsertImage replaces the selection with a picture, splitting any text
// around it. The caret follows the picture at offset 1.
func (s State) InsertImage(attrs ImageAttrs) State {
	if !imageSource.MatchString(attrs.Src) {
		return s
	}
	return s.InsertFragment(Doc{Blocks: []Block{{Kind: Image, Image: &attrs}}})
}

// SetImageWidth changes the indicated picture's width in points. Zero
// restores its natural width.
func (s State) SetImageWidth(block, width int) State {
	return s.changeImage(block, func(attrs *ImageAttrs) { attrs.Width = width })
}

// SetImageAlign changes the indicated picture's alignment.
func (s State) SetImageAlign(block int, align ImageAlign) State {
	return s.changeImage(block, func(attrs *ImageAttrs) { attrs.Align = align })
}

func (s State) changeImage(index int, change func(*ImageAttrs)) State {
	s = s.ready()
	if index < 0 || index >= len(s.Doc.Blocks) {
		return s
	}
	block := s.Doc.Blocks[index]
	if block.Kind != Image || block.Image == nil {
		return s
	}
	attrs := *block.Image
	change(&attrs)
	attrs = normalizeImage(attrs)
	if attrs != *block.Image {
		block.Image = &attrs
		s.Doc = s.Doc.replaceBlocks(index, index+1, []Block{block})
	}
	return s
}

// DeleteImage removes the indicated picture and moves the caret to an
// adjacent block. Deleting the only block leaves one empty paragraph.
func (s State) DeleteImage(block int) State {
	s = s.ready()
	if block < 0 || block >= len(s.Doc.Blocks) || s.Doc.Blocks[block].Kind != Image {
		return s
	}
	s.Doc = s.Doc.replaceBlocks(block, block+1, nil)
	return s.caretAfterRemovedBlocks(block)
}

func (s State) caretAfterRemovedBlocks(block int) State {
	if block > 0 {
		block--
		return s.WithSelection(caret(Pos{Block: block, Offset: s.Doc.Blocks[block].positionLen()}))
	}
	return s.WithSelection(Selection{})
}

func (s State) selectImage(block int) State {
	return s.WithSelection(Selection{Anchor: Pos{Block: block}, Head: Pos{block, 1}})
}

// replaceImages splices whole pictures while allowing neighboring text to
// join only at the textual edges of the replacement fragment.
func (s State) replaceImages(start, end Pos, fragment []Block, adoptKind bool) State {
	left, right := s.Doc.Blocks[start.Block], s.Doc.Blocks[end.Block]
	var prefix, suffix []Block
	first, last := &fragment[0], &fragment[len(fragment)-1]
	at := Pos{start.Block + len(fragment) - 1, last.positionLen()}

	if left.Kind == Image {
		if start.Offset == 1 {
			prefix = []Block{left}
			at.Block++
		}
	} else if first.Kind == Image {
		if start.Offset > 0 {
			left.Runs = appendRange(nil, left, 0, start.Offset)
			prefix = []Block{left}
			at.Block++
		}
	} else {
		style := left
		if adoptKind && start.Offset == 0 && left.Kind == Paragraph && first.Kind != Paragraph {
			style = *first
		}
		style.Runs = joinRuns(left, start.Offset, first.Runs, Block{}, 0)
		*first = style
		if first == last {
			at.Offset += start.Offset
		}
	}

	if right.Kind == Image {
		if end.Offset == 0 {
			suffix = []Block{right}
		}
	} else if last.Kind == Image {
		if end.Offset < right.positionLen() {
			right.Runs = appendRange(nil, right, end.Offset, right.positionLen())
			suffix = []Block{right}
		}
	} else {
		last.Runs = joinRuns(*last, last.positionLen(), nil, right, end.Offset)
	}

	if left.Kind == Image && right.Kind == Image && len(fragment) == 1 &&
		first.Kind == Paragraph && len(first.Runs) == 0 && start != end {
		// A deletion between pictures has no text block to join.
		fragment = nil
	}
	blocks := append(prefix, fragment...)
	blocks = append(blocks, suffix...)
	s.Doc = s.Doc.replaceBlocks(start.Block, end.Block+1, blocks)
	if fragment == nil {
		return s.caretAfterRemovedBlocks(start.Block + len(prefix))
	}
	return s.placeCaret(at, true)
}
