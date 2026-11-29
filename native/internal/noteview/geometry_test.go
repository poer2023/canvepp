package noteview

import (
	"slices"
	"testing"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func layoutTestPos(block, offset int) notedoc.Pos { return notedoc.Pos{Block: block, Offset: offset} }

func TestCaretHitRoundTripAndVerticalMovement(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{layoutTestParagraph("abcdefgh"), layoutTestParagraph("xy"), layoutTestParagraph("长行世界")}}
	l := new(Cache).Layout(doc, 20, layoutTestStyle(), nil, layoutTestWidth)
	for i, block := range l.blocks {
		for j, row := range block.rows {
			for k, stop := range row.stops {
				upstream := k == len(row.stops)-1 && j+1 < len(block.rows)
				caret := Caret{Pos: layoutTestPos(i, stop.offset), Upstream: upstream}
				want := ui.Rect{X: stop.x, Y: block.rowY(j), W: 1, H: 20}
				if got := l.CaretRect(caret); got != want {
					t.Fatalf("caret %+v rect %+v, want %+v", caret, got, want)
				}
				point := ui.Point{X: want.X, Y: want.Y + want.H/2}
				if got := l.HitTest(point); got != caret || l.CaretRect(got) != want {
					t.Fatalf("hit %+v returned %+v, want %+v", point, got, caret)
				}
			}
		}
	}
	start := Caret{Pos: layoutTestPos(0, 7)}
	x := l.CaretRect(start).X
	short := l.MoveVertical(start, 1, x)
	if short.Pos != layoutTestPos(1, 2) || l.MoveVertical(short, 1, x).Pos != layoutTestPos(2, len("长行世")) {
		t.Fatal("vertical movement should restore preferred x after crossing a shorter block")
	}
	wrap := Caret{Pos: layoutTestPos(0, 4), Upstream: true}
	if got := l.MoveVertical(wrap, 1, 0); got != (Caret{Pos: layoutTestPos(0, 4)}) {
		t.Fatalf("vertical movement from end of wrapped row returned %+v", got)
	}
}

func TestCrossRowAndBlockSelection(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{layoutTestParagraph("abcdef"), {}, layoutTestParagraph("xyz")}}
	l := new(Cache).Layout(doc, 15, layoutTestStyle(), nil, layoutTestWidth)
	selection := notedoc.Selection{Anchor: layoutTestPos(2, 2), Head: layoutTestPos(0, 2)}
	want := []ui.Rect{
		{X: 10, W: 5, H: 20},
		{Y: 20, W: 17.5, H: 20},
		{Y: 44, W: 2.5, H: 20},
		{Y: 68, W: 10, H: 20},
	}
	if got := l.SelectionRects(selection); !slices.Equal(got, want) {
		t.Fatalf("selection rects %+v, want %+v", got, want)
	}
	if got := l.SelectionRects(notedoc.Selection{Anchor: layoutTestPos(0, 1), Head: layoutTestPos(0, 3)}); !slices.Equal(got, []ui.Rect{{X: 5, W: 10, H: 20}}) {
		t.Fatalf("selecting to a wrap boundary added another row: %+v", got)
	}
}

func TestTaskAndLinkHit(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{
		{Kind: notedoc.Task, Level: 1, Runs: []notedoc.Run{{Text: "abcdef", Link: "https://example.test"}}},
		layoutTestParagraph("next"),
	}}
	l := new(Cache).Layout(doc, 49, layoutTestStyle(), nil, layoutTestWidth)
	if block, ok := l.TaskAt(ui.Point{X: 20, Y: 8}); !ok || block != 0 {
		t.Fatalf("task hit = %d, %t", block, ok)
	}
	if _, ok := l.TaskAt(ui.Point{X: 20, Y: 28}); ok {
		t.Fatal("continuation row has a checkbox hit")
	}
	for _, y := range []float32{10, 30} {
		if got := l.LinkAt(ui.Point{X: 38, Y: y}); got != "https://example.test" {
			t.Fatalf("link hit at y=%g: %q", y, got)
		}
	}
	if got := l.LinkAt(ui.Point{X: 38, Y: 42}); got != "" {
		t.Fatalf("block gap hit link %q", got)
	}
}

func TestCompositionUsesDisplayOffsetsOnly(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{layoutTestParagraph("abcde"), layoutTestParagraph("next")}}
	var cache Cache
	style := layoutTestStyle()
	c := &Composition{At: layoutTestPos(0, 2), Text: "中文"}
	l := cache.Layout(doc, 20, style, c, layoutTestWidth)
	if got := l.CaretRect(Caret{Pos: layoutTestPos(0, 3)}); got.X != 5 || got.Y != 20 {
		t.Fatalf("caret after preedit: %+v", got)
	}
	if got := l.HitTest(ui.Point{X: 15, Y: 10}).Pos; got != c.At {
		t.Fatalf("hit inside preedit = %+v, want %+v", got, c.At)
	}
	if got, ok := l.CompositionRect(len("中")); !ok || got.X != 15 || got.Y != 0 {
		t.Fatalf("preedit caret: %+v, %t", got, ok)
	}
	if got, ok := l.CompositionRect(len(c.Text)); !ok || got.X != 0 || got.Y != 20 {
		t.Fatalf("preedit end at a wrap: %+v, %t", got, ok)
	}
	next := cache.Layout(doc, 20, style, nil, layoutTestWidth)
	if _, ok := next.CompositionRect(0); ok || doc.Blocks[0].Runs[0].Text != "abcde" || next.blocks[1].blockLayout != l.blocks[1].blockLayout {
		t.Fatal("preedit leaked into the document or changed the next block")
	}
}
