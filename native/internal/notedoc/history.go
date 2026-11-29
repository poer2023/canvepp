package notedoc

import "time"

const (
	historyLimit      = 200
	typingMergeWindow = 750 * time.Millisecond
)

// EditKind describes an edit for undo grouping. Use EditTyping for ordinary
// keystrokes and EditComposition for a committed input-method transaction.
type EditKind uint8

const (
	EditOther EditKind = iota
	EditTyping
	EditComposition
)

// History stores up to 200 undo steps. Its zero value is ready to use.
// It holds read-only document snapshots and needs no clock of its own.
type History struct {
	undo, redo []historyStep
}

type historyStep struct {
	before, after State
	at            time.Time
	typing        bool
}

// Record records a change and discards redo steps. Adjacent forward typing
// within 750 ms groups together. Replacement, block breaks and composition
// commits each start a separate step.
func (h *History) Record(before, after State, kind EditKind, at time.Time) {
	if sameDocument(before.Doc, after.Doc) {
		if before.Sel != after.Sel || before.pending != after.pending {
			h.BreakGroup()
		}
		return
	}

	typing := kind == EditTyping && adjacentInsertion(before, after)
	if typing && len(h.undo) != 0 {
		last := &h.undo[len(h.undo)-1]
		elapsed := at.Sub(last.at)
		if last.typing && elapsed >= 0 && elapsed <= typingMergeWindow &&
			last.after.Sel == before.Sel && last.after.pending == before.pending &&
			sameDocument(last.after.Doc, before.Doc) {
			last.after, last.at = after, at
			return
		}
	}

	clear(h.redo)
	h.redo = h.redo[:0]
	if len(h.undo) == historyLimit {
		copy(h.undo, h.undo[1:])
		h.undo = h.undo[:historyLimit-1]
	}
	h.undo = append(h.undo, historyStep{before: before, after: after, at: at, typing: typing})
}

func adjacentInsertion(before, after State) bool {
	start, end := before.Sel.Head, after.Sel.Head
	if !before.Sel.Collapsed() || !after.Sel.Collapsed() ||
		start.Block != end.Block || end.Offset <= start.Offset {
		return false
	}
	if len(before.Doc.Blocks) == 0 {
		return start == (Pos{}) && len(after.Doc.Blocks) == 1 &&
			after.Doc.Blocks[0].Kind == Paragraph && after.Doc.Blocks[0].positionLen() == end.Offset
	}
	if len(before.Doc.Blocks) != len(after.Doc.Blocks) ||
		start.Block < 0 || start.Block >= len(before.Doc.Blocks) {
		return false
	}
	old, next := before.Doc.Blocks[start.Block], after.Doc.Blocks[end.Block]
	return old.Kind == next.Kind && old.Level == next.Level &&
		next.positionLen()-old.positionLen() == end.Offset-start.Offset
}

func sameDocument(a, b Doc) bool {
	return len(a.Blocks) == len(b.Blocks) &&
		(len(a.Blocks) == 0 || &a.Blocks[0] == &b.Blocks[0])
}

// BreakGroup ends the active typing group, for example when focus or the
// selection changes independently of a document edit.
func (h *History) BreakGroup() {
	if len(h.undo) != 0 {
		h.undo[len(h.undo)-1].typing = false
	}
}

// CanUndo reports whether an undo step is available.
func (h *History) CanUndo() bool { return len(h.undo) != 0 }

// CanRedo reports whether a redo step is available.
func (h *History) CanRedo() bool { return len(h.redo) != 0 }

// Undo moves one step to the redo history and returns its original state.
func (h *History) Undo() (State, bool) {
	if !h.CanUndo() {
		return State{}, false
	}
	step := popStep(&h.undo)
	h.BreakGroup()
	step.typing = false
	h.redo = append(h.redo, step)
	return step.before, true
}

// Redo restores the next redo state.
func (h *History) Redo() (State, bool) {
	if !h.CanRedo() {
		return State{}, false
	}
	step := popStep(&h.redo)
	h.undo = append(h.undo, step)
	return step.after, true
}

func popStep(steps *[]historyStep) historyStep {
	i := len(*steps) - 1
	step := (*steps)[i]
	(*steps)[i] = historyStep{}
	*steps = (*steps)[:i]
	return step
}
