package notedoc

// ToggleMark removes the marks if all selected text has them and applies them
// otherwise. At a caret it changes the style for subsequent typing.
func (s State) ToggleMark(marks Marks) State {
	s = s.ready()
	marks &= allMarks
	if marks == 0 {
		return s
	}
	if s.Sel.Collapsed() {
		active, link := s.inlineStyle()
		if active&marks == marks {
			active &^= marks
		} else {
			active |= marks
		}
		s.pending = typingStyle{marks: active, link: link, set: true}
		return s
	}

	start, end := s.Sel.Ordered()
	remove := true
	for i := start.Block; i <= end.Block; i++ {
		block := s.Doc.Blocks[i]
		from, to := blockRange(block, i, start, end)
		offset := 0
		for _, run := range block.Runs {
			next := offset + len(run.Text)
			if from < to && next > from && offset < to && run.Marks&marks != marks {
				remove = false
				break
			}
			offset = next
		}
		if !remove {
			break
		}
	}
	return s.format(start, end, func(run Run) Run {
		if remove {
			run.Marks &^= marks
		} else {
			run.Marks |= marks
		}
		return run
	})
}

// SetLink sets or clears the link on selected text. At a caret it updates the
// adjacent link, if any, or sets the link for subsequent typing.
func (s State) SetLink(link string) State {
	s = s.ready()
	start, end := s.Sel.Ordered()
	if start == end {
		var ok bool
		start, end, ok = s.linkRange(start)
		if !ok {
			marks, _ := s.inlineStyle()
			s.pending = typingStyle{marks: marks, link: link, set: true}
			return s
		}
		if s.pending.set {
			s.pending.link = link
		}
	}
	return s.format(start, end, func(run Run) Run {
		run.Link = link
		return run
	})
}

func (s State) linkRange(pos Pos) (start, end Pos, ok bool) {
	runs := s.Doc.Blocks[pos.Block].Runs
	offset := 0
	for i, run := range runs {
		next := offset + len(run.Text)
		if pos.Offset <= next {
			if run.Link == "" {
				break
			}
			for j := i - 1; j >= 0 && runs[j].Link == run.Link; j-- {
				offset -= len(runs[j].Text)
			}
			for j := i + 1; j < len(runs) && runs[j].Link == run.Link; j++ {
				next += len(runs[j].Text)
			}
			return Pos{pos.Block, offset}, Pos{pos.Block, next}, true
		}
		offset = next
	}
	return Pos{}, Pos{}, false
}

func blockRange(block Block, i int, start, end Pos) (from, to int) {
	to = block.byteLen()
	if i == start.Block {
		from = start.Offset
	}
	if i == end.Block {
		to = end.Offset
	}
	return from, to
}

func (s State) format(start, end Pos, change func(Run) Run) State {
	var blocks []Block
	for i := start.Block; i <= end.Block; i++ {
		block := s.Doc.Blocks[i]
		from, to := blockRange(block, i, start, end)
		if from >= to {
			continue
		}

		var runs runBuilder
		changed := false
		offset := 0
		for j, run := range block.Runs {
			next := offset + len(run.Text)
			if next > from && offset < to {
				formatted := change(run)
				if !sameStyle(formatted, run) {
					if !changed {
						for _, preceding := range block.Runs[:j] {
							runs.append(preceding)
						}
						changed = true
					}
					if offset < from {
						prefix := run
						prefix.Text = run.Text[:from-offset]
						runs.append(prefix)
					}
					formatted.Text = run.Text[max(from-offset, 0):min(to-offset, len(run.Text))]
					runs.append(formatted)
					if next > to {
						run.Text = run.Text[to-offset:]
						runs.append(run)
					}
					offset = next
					continue
				}
			}
			if changed {
				runs.append(run)
			}
			offset = next
		}
		if changed {
			if blocks == nil {
				blocks = append([]Block(nil), s.Doc.Blocks[start.Block:end.Block+1]...)
			}
			blocks[i-start.Block].Runs = runs.take()
		}
	}
	if blocks != nil {
		s.Doc = s.Doc.replaceBlocks(start.Block, end.Block+1, blocks)
	}
	return s
}

// SetBlockKind applies the kind and level to the blocks touched by the
// selection. A trailing block at offset zero is excluded.
func (s State) SetBlockKind(kind BlockKind, level int) State {
	return s.changeBlockStyles(func(block Block) Block {
		return blockStyle(kind, level, block.Kind == Task && block.Checked)
	})
}

// ToggleTask toggles the checkbox in the indexed block if it is a task.
func (s State) ToggleTask(index int) State {
	s = s.ready()
	if index < 0 || index >= len(s.Doc.Blocks) || s.Doc.Blocks[index].Kind != Task {
		return s
	}
	block := s.Doc.Blocks[index]
	block.Checked = !block.Checked
	s.Doc = s.Doc.replaceBlocks(index, index+1, []Block{block})
	return s
}

// Indent increases the indent level of the selected list items up to one.
func (s State) Indent() State {
	return s.indent(1)
}

// Outdent decreases the indent level of the selected list items down to zero.
func (s State) Outdent() State {
	return s.indent(-1)
}

func (s State) indent(delta int) State {
	return s.changeBlockStyles(func(block Block) Block {
		level := block.Level
		if block.Kind.isList() {
			level += delta
		}
		return blockStyle(block.Kind, level, block.Checked)
	})
}

func (s State) changeBlockStyles(change func(Block) Block) State {
	s = s.ready()
	start, end := s.Sel.Ordered()
	if end.Block > start.Block && end.Offset == 0 {
		end.Block--
	}

	var blocks []Block
	for i := start.Block; i <= end.Block; i++ {
		block := s.Doc.Blocks[i]
		next := change(block)
		if block.Kind == next.Kind && block.Level == next.Level && block.Checked == next.Checked {
			continue
		}
		if blocks == nil {
			blocks = append([]Block(nil), s.Doc.Blocks[start.Block:end.Block+1]...)
		}
		next.Runs = block.Runs
		blocks[i-start.Block] = next
	}
	if blocks != nil {
		s.Doc = s.Doc.replaceBlocks(start.Block, end.Block+1, blocks)
	}
	return s
}
