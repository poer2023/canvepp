package main

import (
	"testing"

	ui "canvepp/native/internal/nsview"
)

func TestCanvasArrowHoldIsOneUndo(t *testing.T) {
	for _, releaseEvent := range []bool{false, true} {
		name := "native key-down events"
		if releaseEvent {
			name = "with explicit key-up"
		}
		t.Run(name, func(t *testing.T) {
			a := testDesktop()
			e := a.editor
			e.Selection["0"], e.Selection["1"] = true, true
			e.Node("1").PositionLocked = true
			start, locked := e.Node("0").Position, e.Node("1").Position
			down := ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyRight}
			repeat := down
			repeat.Repeat = true

			if !a.canvasInput(down) {
				t.Fatal("canvas did not handle the arrow key")
			}
			for range 30 {
				a.canvasInput(repeat)
			}
			first := Point{start.X + 31, start.Y}
			if got := e.Node("0").Position; got != first || len(e.undo) != 1 {
				t.Fatalf("held arrow moved to %v with %d undo steps, want %v and 1", got, len(e.undo), first)
			}
			if e.Node("1").Position != locked {
				t.Fatal("held arrow moved a locked node")
			}
			e.Undo()
			if got := e.Node("0").Position; got != start {
				t.Fatalf("one undo moved to %v, want %v", got, start)
			}
			e.Redo()
			if got := e.Node("0").Position; got != first {
				t.Fatalf("redo moved to %v, want %v", got, first)
			}

			a.canvasInput(down)
			a.canvasInput(repeat)
			if releaseEvent {
				a.canvasInput(ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyRight})
			}
			down.Mods = ui.Shift
			a.canvasInput(down)
			if got := e.Node("0").Position.X; got != first.X+12 || len(e.undo) != 3 {
				t.Fatalf("a fresh Shift+Right moved to %v with %d undo steps", got, len(e.undo))
			}
			e.Undo()
			if got := e.Node("0").Position.X; got != first.X+2 {
				t.Fatalf("undo of the fresh press moved to %v, want %v", got, first.X+2)
			}
		})
	}
}

func TestDragUndoRetainsLatest100Steps(t *testing.T) {
	e := fixture()
	e.Selection["0"] = true
	for range 150 {
		e.BeginDrag()
		e.MoveDrag(1, 0)
		e.EndDrag()
	}
	if len(e.undo) != 100 {
		t.Fatalf("150 drags left %d undo entries, want 100", len(e.undo))
	}
	for range 101 {
		e.Undo()
	}
	if x := e.Node("0").Position.X; x != 50 || len(e.undo) != 0 {
		t.Fatalf("undo limit left position %v with %d entries, want 50 and 0", x, len(e.undo))
	}
	for range 100 {
		e.Redo()
	}
	if x := e.Node("0").Position.X; x != 150 || len(e.undo) != 100 {
		t.Fatalf("redo restored position %v with %d undo entries, want 150 and 100", x, len(e.undo))
	}
}
