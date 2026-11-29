package notedoc

import (
	"testing"
	"time"
)

var historyTime = time.Unix(1_700_000_000, 0)

func recordText(h *History, s State, text string, kind EditKind, elapsed time.Duration) State {
	next := s.InsertText(text)
	h.Record(s, next, kind, historyTime.Add(elapsed))
	return next
}

func requireHistoryState(t *testing.T, step func() (State, bool), text string, pos Pos) State {
	t.Helper()
	s, ok := step()
	if !ok || s.Doc.PlainText() != text || s.Sel.Head != pos {
		t.Fatalf("history returned %q, %+v, %v, want %q at %+v", s.Doc.PlainText(), s.Sel, ok, text, pos)
	}
	return s
}

func TestHistoryTypingAndComposition(t *testing.T) {
	var history History
	var s State
	s = recordText(&history, s, "a", EditTyping, 0)
	s = recordText(&history, s, "b", EditTyping, 200*time.Millisecond)
	s = recordText(&history, s, "中文👩🏽‍💻", EditComposition, 210*time.Millisecond)
	s = recordText(&history, s, "c", EditTyping, 220*time.Millisecond)
	s = recordText(&history, s, "d", EditTyping, 230*time.Millisecond)
	const compositionEnd = len("ab中文👩🏽‍💻")
	if s.Doc.PlainText() != "ab中文👩🏽‍💻cd" || !history.CanUndo() || history.CanRedo() {
		t.Fatal("unexpected typing or history state")
	}

	requireHistoryState(t, history.Undo, "ab中文👩🏽‍💻", Pos{0, compositionEnd})
	requireHistoryState(t, history.Undo, "ab", Pos{0, 2})
	requireHistoryState(t, history.Undo, "", Pos{})
	if _, ok := history.Undo(); ok || history.CanUndo() || !history.CanRedo() {
		t.Fatal("unexpected undo step")
	}
	requireHistoryState(t, history.Redo, "ab", Pos{0, 2})
	requireHistoryState(t, history.Redo, "ab中文👩🏽‍💻", Pos{0, compositionEnd})
	requireHistoryState(t, history.Redo, "ab中文👩🏽‍💻cd", Pos{0, compositionEnd + 2})
	if _, ok := history.Redo(); ok || history.CanRedo() {
		t.Fatal("unexpected redo step")
	}
}

func TestHistoryClosesGroups(t *testing.T) {
	var history History
	s := NewState(Parse(""))
	s = recordText(&history, s, "a", EditTyping, 0)
	s = recordText(&history, s, "b", EditTyping, 750*time.Millisecond)
	s = recordText(&history, s, "c", EditTyping, 1501*time.Millisecond)
	s = recordText(&history, s, "d", EditTyping, 1500*time.Millisecond)
	s = s.Move(DocumentStart, false)
	s = recordText(&history, s, "X", EditTyping, 1501*time.Millisecond)
	history.BreakGroup()
	s = recordText(&history, s, "Y", EditTyping, 1502*time.Millisecond)
	if s.Doc.PlainText() != "XYabcd" {
		t.Fatal("unexpected edit result")
	}

	requireHistoryState(t, history.Undo, "Xabcd", Pos{0, 1})
	requireHistoryState(t, history.Undo, "abcd", Pos{})
	requireHistoryState(t, history.Undo, "abc", Pos{0, 3})
	requireHistoryState(t, history.Undo, "ab", Pos{0, 2})
	requireHistoryState(t, history.Undo, "", Pos{})
	s = requireHistoryState(t, history.Redo, "ab", Pos{0, 2})
	recordText(&history, s, "q", EditTyping, 751*time.Millisecond)
	if history.CanRedo() {
		t.Fatal("new edit did not discard redo history")
	}
	requireHistoryState(t, history.Undo, "ab", Pos{0, 2})
}

func TestHistoryRestoresSelectionAndFormats(t *testing.T) {
	var history History
	before := at("- [ ] 中文", Pos{}).WithSelection(selection(Pos{0, len("中文")}, Pos{0, 0}))
	after := before.ToggleMark(Italic).ToggleTask(0)
	history.Record(before, after, EditOther, historyTime)
	got := requireHistoryState(t, history.Undo, "中文", Pos{})
	if got.Sel != before.Sel {
		t.Fatalf("undo selection = %+v, want %+v", got.Sel, before.Sel)
	}
	assertDoc(t, got.Doc, before.Doc)
	got = requireHistoryState(t, history.Redo, "中文", Pos{})
	assertDoc(t, got.Doc, Parse("- [x] *中文*"))

	history.Record(got, got.Move(BlockEnd, false), EditOther, historyTime)
	history.Record(got, got.ToggleTask(9), EditOther, historyTime)
	requireHistoryState(t, history.Undo, "中文", Pos{})
	if history.CanUndo() {
		t.Fatal("selection-only and no-op edits should not add history steps")
	}
}

func TestHistoryLimit(t *testing.T) {
	var history History
	s := at("", Pos{})
	for range 205 {
		s = recordText(&history, s, "a", EditOther, 0)
	}
	n := 0
	for history.CanUndo() {
		s, _ = history.Undo()
		n++
	}
	if n != 200 || s.Doc.PlainText() != "aaaaa" {
		t.Fatalf("undid %d steps, resulting text %q", n, s.Doc.PlainText())
	}
	n = 0
	for history.CanRedo() {
		s, _ = history.Redo()
		n++
	}
	if n != 200 || len(s.Doc.PlainText()) != 205 {
		t.Fatalf("redid %d steps, resulting text has %d bytes", n, len(s.Doc.PlainText()))
	}
}
