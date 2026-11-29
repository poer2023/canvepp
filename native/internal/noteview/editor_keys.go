package noteview

import (
	"runtime"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func (e *Editor) key(key ui.TextKey, at time.Time, write func(string), windows bool) bool {
	if e.resize != nil {
		if key.Key == ui.KeyEscape {
			e.resize = nil
		}
		return true
	}
	if key.Key == ui.KeyV && key.Mods == ui.Cmd {
		return false // Native paste is reported by TextSink.OnPaste.
	}
	if e.marked != "" {
		return false // The platform input method retains candidate navigation.
	}
	switch key.Key {
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
		return e.moveKey(key, windows)
	}
	e.hasGoalX = false
	switch key.Mods {
	case ui.Cmd:
		switch key.Key {
		case "b":
			e.edit(e.state.ToggleMark(notedoc.Bold), notedoc.EditOther, at)
		case "i":
			e.edit(e.state.ToggleMark(notedoc.Italic), notedoc.EditOther, at)
		case "e":
			e.edit(e.state.ToggleMark(notedoc.Code), notedoc.EditOther, at)
		case "k":
			e.requestLink()
		case ui.KeyZ:
			e.undo(false)
		case ui.KeyA:
			e.selectAll()
		case ui.KeyC, "x":
			e.history.BreakGroup()
			if text := e.copyText(); text != "" {
				write(text)
				if key.Key == "x" {
					e.edit(e.state.DeleteSelection(), notedoc.EditOther, at)
				}
			}
		case ui.KeyEnter:
			e.finish(CommitShortcut)
		case ui.KeyBackspace, ui.KeyDelete:
			e.deleteKey(key, windows, at)
		default:
			return false
		}
	case ui.Cmd | ui.Alt:
		var level int
		switch key.Key {
		case "0":
			e.edit(e.state.SetBlockKind(notedoc.Paragraph, 0), notedoc.EditOther, at)
			return true
		case "1":
			level = 1
		case "2":
			level = 2
		case "3":
			level = 3
		default:
			return false
		}
		e.edit(e.state.SetBlockKind(notedoc.Heading, level), notedoc.EditOther, at)
	case ui.Cmd | ui.Shift:
		switch key.Key {
		case "h":
			color := e.lastHighlight
			if last := e.options.LastHighlight; last != nil && last() != notedoc.NoHighlight {
				color = last()
			}
			e.edit(e.state.SetHighlight(color), notedoc.EditOther, at)
		case "x":
			e.edit(e.state.ToggleMark(notedoc.Strike), notedoc.EditOther, at)
		case ui.KeyZ:
			e.undo(true)
		default:
			return false
		}
	case ui.Alt:
		if key.Key != ui.KeyBackspace && key.Key != ui.KeyDelete {
			return false
		}
		e.deleteKey(key, windows, at)
	case 0, ui.Shift:
		switch key.Key {
		case ui.KeyTab:
			next := e.state.Indent()
			if key.Mods == ui.Shift {
				next = e.state.Outdent()
			}
			if e.options.OnTab != nil && sameEditorDocument(e.state.Doc, next.Doc) {
				e.options.OnTab(key.Mods == ui.Shift)
			} else {
				e.edit(next, notedoc.EditOther, at)
			}
		case ui.KeyBackspace, ui.KeyDelete:
			e.deleteKey(key, windows, at)
		case ui.KeyEnter:
			e.edit(e.state.Enter(), notedoc.EditOther, at)
		case ui.KeyEscape:
			if e.options.OnEscape == nil || !e.options.OnEscape() {
				e.finish(CommitEscape)
			}
		default:
			return false
		}
	default:
		return false
	}
	return true
}

func (e *Editor) undo(redo bool) {
	step := e.history.Undo
	if redo {
		step = e.history.Redo
	}
	if state, ok := step(); ok {
		e.setState(state)
	}
}

func (e *Editor) deleteKey(key ui.TextKey, windows bool, at time.Time) {
	state := e.state
	backward := key.Key == ui.KeyBackspace
	if state.Sel.Collapsed() {
		switch {
		case key.Mods == ui.Cmd && !windows:
			state = state.WithSelection(notedoc.Selection{Anchor: state.Sel.Head, Head: e.lineEdge(!backward).Pos})
		case key.Mods == ui.Cmd && windows, key.Mods == ui.Alt && !windows:
			movement := notedoc.WordEnd
			if backward {
				movement = notedoc.WordStart
			}
			state = state.Move(movement, true)
		}
	}
	if state.Sel.Collapsed() && key.Mods&(ui.Cmd|ui.Alt) != 0 {
		return
	}
	if backward {
		state = state.DeleteBackward()
	} else {
		state = state.DeleteForward()
	}
	e.edit(state, notedoc.EditOther, at)
}

func (e *Editor) moveKey(key ui.TextKey, windows bool) bool {
	extend := key.Mods&ui.Shift != 0
	mods := key.Mods &^ ui.Shift
	if mods != 0 && mods != ui.Cmd && mods != ui.Alt {
		return false
	}
	vertical := key.Key == ui.KeyUp || key.Key == ui.KeyDown || key.Key == ui.KeyPageUp || key.Key == ui.KeyPageDown
	if mods == 0 && vertical && e.layout != nil {
		e.moveVertical(key.Key, extend)
		return true
	}
	e.hasGoalX = false

	var movement notedoc.Movement
	switch key.Key {
	case ui.KeyHome, ui.KeyEnd:
		end := key.Key == ui.KeyEnd
		if mods != ui.Cmd {
			e.selectCaret(e.lineEdge(end), extend)
			return true
		}
		movement = chooseMovement(end, notedoc.DocumentStart, notedoc.DocumentEnd)
	case ui.KeyLeft, ui.KeyRight:
		right := key.Key == ui.KeyRight
		switch {
		case mods == ui.Cmd && !windows:
			e.selectCaret(e.lineEdge(right), extend)
			return true
		case mods == ui.Cmd && windows, mods == ui.Alt && !windows:
			movement = chooseMovement(right, notedoc.WordStart, notedoc.WordEnd)
		default:
			movement = chooseMovement(right, notedoc.GraphemeLeft, notedoc.GraphemeRight)
		}
	case ui.KeyUp, ui.KeyDown:
		down := key.Key == ui.KeyDown
		switch {
		case mods == ui.Cmd && !windows:
			movement = chooseMovement(down, notedoc.DocumentStart, notedoc.DocumentEnd)
		case mods == ui.Cmd && windows, mods == ui.Alt && !windows:
			e.moveBlock(down, extend, windows)
			return true
		default:
			return false
		}
	}
	next := e.state.Move(movement, extend)
	// A forward step arriving at a wrap is still at the end of its row.
	upstream := movement == notedoc.GraphemeRight && e.state.Sel.Head != next.Sel.Head
	e.selectState(next, upstream)
	return true
}

func (e *Editor) moveVertical(key ui.Key, extend bool) {
	caret := e.head()
	rect := e.layout.CaretRect(caret)
	if !e.hasGoalX {
		e.goalX, e.hasGoalX = rect.X, true
	}
	direction := 1
	if key == ui.KeyUp || key == ui.KeyPageUp {
		direction = -1
	}
	if key == ui.KeyPageUp || key == ui.KeyPageDown {
		y := rect.Y + rect.H/2 + float32(direction)*max(e.height, rect.H)
		e.selectCaret(e.layout.HitTest(ui.Point{X: e.goalX, Y: y}), extend)
		return
	}
	e.selectCaret(e.layout.MoveVertical(caret, direction, e.goalX), extend)
}

func chooseMovement(forward bool, backward, next notedoc.Movement) notedoc.Movement {
	if forward {
		return next
	}
	return backward
}

func (e *Editor) head() Caret { return Caret{Pos: e.state.Sel.Head, Upstream: e.upstream} }

func (e *Editor) lineEdge(end bool) Caret {
	if e.layout != nil {
		block, index, _ := e.layout.locate(e.head())
		x := float32(-1)
		if end {
			stops := block.rows[index].stops
			x = stops[len(stops)-1].x + 1
		}
		return e.layout.caretOnRow(e.state.Sel.Head.Block, index, x)
	}
	return Caret{Pos: e.state.Move(chooseMovement(end, notedoc.BlockStart, notedoc.BlockEnd), false).Sel.Head}
}

func (e *Editor) moveBlock(down, extend, windows bool) {
	head := e.state.Sel.Head
	blockStart := notedoc.Pos{Block: head.Block}
	blockEnd := e.state.Move(notedoc.BlockEnd, false).Sel.Head
	target := blockStart
	switch {
	case down && windows && head.Block+1 < len(e.state.Doc.Blocks):
		target.Block++
	case down && head != blockEnd:
		target = blockEnd
	case down && head.Block+1 < len(e.state.Doc.Blocks):
		i := head.Block + 1
		target = notedoc.Pos{Block: i, Offset: len(e.state.Doc.Blocks[i].PlainText())}
	case down:
		target = blockEnd
	case head == blockStart && head.Block > 0:
		target.Block--
	}
	e.selectCaret(Caret{Pos: target}, extend)
}

func isWindowsEditor() bool { return runtime.GOOS == "windows" }
