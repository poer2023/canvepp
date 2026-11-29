package noteview

import (
	"sort"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"

	"github.com/go-text/typesetting/segmenter"
)

type editorDrag struct {
	point  ui.Point
	base   notedoc.Selection
	clicks int
	moved  bool
}

func (d *editorDrag) outside(height float32) bool {
	return d.moved && (d.point.Y < 0 || d.point.Y > height)
}

func (e *Editor) pointer(event ui.InputEvent) bool {
	if e.layout == nil {
		return false
	}
	point := ui.Point{X: event.X / e.zoom, Y: event.Y / e.zoom}
	if e.marked == "" && e.resizeImage(event, point) {
		return true
	}
	switch event.Kind {
	case ui.InputScroll:
		e.scrollBy(event.DY / e.zoom)
		return true
	case ui.InputPointerDown:
		if event.Button != 0 {
			return false
		}
		if e.marked != "" {
			return true
		}
		e.drag, e.hasGoalX = nil, false
		local := e.contentPoint(point)
		if (event.Mods&ui.Cmd != 0 || e.options.KeepEditing && !e.focused) && e.options.OnOpenLink != nil {
			if link := e.layout.LinkAt(local); link != "" {
				e.options.OnOpenLink(link)
				return true
			}
		}
		e.Focus()
		if block, ok := e.layout.TaskAt(local); ok && event.Clicks < 2 {
			e.edit(e.state.ToggleTask(block), notedoc.EditOther, event.Time)
			return true
		}
		if block, ok := e.layout.ImageAt(local); ok && event.Mods&ui.Shift == 0 {
			e.selectState(e.state.WithSelection(notedoc.Selection{
				Anchor: notedoc.Pos{Block: block}, Head: notedoc.Pos{Block: block, Offset: 1},
			}), false)
			e.reveal = false
			return true
		}
		clicks := min(3, max(1, event.Clicks))
		caret := e.layout.HitTest(local)
		if clicks == 1 || event.Mods&ui.Shift != 0 {
			clicks = 1
			e.selectCaret(caret, event.Mods&ui.Shift != 0)
		} else {
			e.selectState(e.state.WithSelection(e.clickSelection(local, clicks)), false)
		}
		e.drag = &editorDrag{point: point, base: e.state.Sel, clicks: clicks}
		return true
	case ui.InputPointerMove:
		if e.drag == nil || event.Button != 0 {
			return e.options.OnOpenLink != nil
		}
		if point != e.drag.point {
			e.drag.moved = true
			e.dragTo(point)
		}
		return true
	case ui.InputPointerUp:
		if e.drag == nil || event.Button != 0 {
			return false
		}
		if point != e.drag.point {
			e.dragTo(point)
		}
		e.drag = nil
		return true
	}
	return false
}

func (e *Editor) contentPoint(point ui.Point) ui.Point {
	point.Y += e.scrollY
	return point
}

func (e *Editor) canDragScroll(y float32) bool {
	return y < 0 && e.scrollY > 0 || y > e.height && e.scrollY < e.maxScroll()
}

func (e *Editor) dragTo(point ui.Point) {
	drag := e.drag
	drag.point = point
	if e.canDragScroll(point.Y) {
		delta := min(point.Y, 0) + max(point.Y-e.height, 0)
		limit := 32 / e.zoom
		e.scrollBy(min(limit, max(-limit, delta)))
	}
	point.Y = min(max(0, e.height-.001), max(0, point.Y))
	local := e.contentPoint(point)
	caret := e.layout.HitTest(local)
	sel := notedoc.Selection{Anchor: drag.base.Anchor, Head: caret.Pos}
	if drag.clicks > 1 {
		to := e.clickSelection(local, drag.clicks)
		start, end := (notedoc.Selection{Anchor: drag.base.Anchor, Head: to.Anchor}).Ordered()
		switch {
		case start == to.Anchor && start != end:
			sel = notedoc.Selection{Anchor: drag.base.Head, Head: to.Anchor}
		default:
			sel.Head = to.Head
		}
	}
	e.selectState(e.state.WithSelection(sel), drag.clicks == 1 && caret.Upstream)
	// Selecting while dragging uses the viewport and explicit edge scrolling.
	e.reveal = false
}

func (e *Editor) clickSelection(point ui.Point, clicks int) notedoc.Selection {
	block, index := e.layout.rowAt(point.Y)
	row := e.layout.blocks[block].rows[index]
	text := e.state.Doc.Blocks[block].PlainText()
	start, end := 0, len(text)
	if clicks == 2 && text != "" {
		// Take the grapheme under the pointer, rather than the nearest caret:
		// the right half of a word's last glyph still belongs to that word.
		i := sort.Search(len(row.stops), func(i int) bool { return row.stops[i].x > point.X }) - 1
		i = min(max(0, len(row.stops)-2), max(0, i))
		start = row.stops[i].offset
		end = row.stops[min(i+1, len(row.stops)-1)].offset
		var sg segmenter.Segmenter
		sg.Init([]rune(text))
		words := sg.WordIterator()
		for words.Next() {
			word := words.Word()
			from, to := word.OffsetInBytes, word.OffsetInBytes+word.LengthInBytes
			if from > start {
				break
			}
			if start < to {
				start, end = from, to
				break
			}
		}
	}
	return notedoc.Selection{
		Anchor: notedoc.Pos{Block: block, Offset: start},
		Head:   notedoc.Pos{Block: block, Offset: end},
	}
}
