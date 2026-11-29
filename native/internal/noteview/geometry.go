package noteview

import (
	"math"
	"sort"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

// Caret disambiguates a position shared by two soft-wrapped rows. The
// zero-value affinity uses the beginning of the following row.
type Caret struct {
	Pos      notedoc.Pos
	Upstream bool // Use the end of the preceding row at a soft wrap.
}

// CaretRect returns the insertion bar in content-local coordinates.
func (l *Layout) CaretRect(caret Caret) ui.Rect {
	block, index, offset := l.locate(caret)
	return l.insertionRect(block, index, offset)
}

// CompositionRect returns the insertion bar at a byte offset inside the
// display-only composition, for caret drawing and IME candidate placement.
func (l *Layout) CompositionRect(offset int) (ui.Rect, bool) {
	if l.compositionBlock < 0 {
		return ui.Rect{}, false
	}
	block := l.blocks[l.compositionBlock]
	offset = block.composingAt + min(block.composingLen, max(0, offset))
	return l.insertionRect(block, block.rowFor(offset, false), offset), true
}

func (l *Layout) insertionRect(block placement, index, offset int) ui.Rect {
	x := block.rows[index].xForOffset(offset)
	if block.image && offset == 1 {
		x = max(block.rows[0].stops[0].x, x-l.caretWidth)
	}
	return ui.Rect{X: x, Y: block.rowY(index), W: l.caretWidth, H: block.lineHeight}
}

func (l *Layout) locate(caret Caret) (placement, int, int) {
	block := l.blocks[l.clampBlock(caret.Pos.Block)]
	offset := block.visibleOffset(caret.Pos.Offset)
	return block, block.rowFor(offset, caret.Upstream), offset
}

func (l *Layout) clampBlock(index int) int {
	return min(len(l.blocks)-1, max(0, index))
}

func (b placement) rowY(index int) float32 {
	return b.y + float32(index)*b.lineHeight
}

func (b *blockLayout) end(row int) int {
	stops := b.rows[row].stops
	return stops[len(stops)-1].offset
}

func (b *blockLayout) rowFor(offset int, upstream bool) int {
	index := sort.Search(len(b.rows), func(i int) bool {
		end := b.end(i)
		return end > offset || (upstream && end == offset)
	})
	return min(index, len(b.rows)-1)
}

func (b *blockLayout) visibleOffset(offset int) int {
	offset = min(b.length, max(0, offset))
	if offset > b.composingAt {
		offset += b.composingLen
	}
	return offset
}

func (b *blockLayout) documentOffset(offset int) int {
	if offset > b.composingAt {
		return max(b.composingAt, offset-b.composingLen)
	}
	return offset
}

func (r row) xForOffset(offset int) float32 {
	index := sort.Search(len(r.stops), func(i int) bool { return r.stops[i].offset > offset })
	return r.stops[max(0, index-1)].x
}

func (r row) nearest(x float32) int {
	i := sort.Search(len(r.stops), func(i int) bool { return r.stops[i].x >= x })
	if i == len(r.stops) || (i > 0 && x-r.stops[i-1].x < r.stops[i].x-x) {
		i--
	}
	return i
}

// HitTest returns the closest caret on the row at point. Points outside the
// content and in block gaps snap to the nearest row.
func (l *Layout) HitTest(point ui.Point) Caret {
	block, index := l.rowAt(point.Y)
	return l.caretOnRow(block, index, point.X)
}

func (l *Layout) rowAt(y float32) (int, int) {
	i := sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].y > y }) - 1
	i = max(0, i)
	block := l.blocks[i]
	end := block.rowY(len(block.rows))
	if i+1 < len(l.blocks) && y-end > l.blocks[i+1].y-y {
		return i + 1, 0
	}
	return i, min(len(block.rows)-1, max(0, int((y-block.y)/block.lineHeight)))
}

func (l *Layout) caretOnRow(blockIndex, rowIndex int, x float32) Caret {
	block := l.blocks[blockIndex]
	row := block.rows[rowIndex]
	i := row.nearest(x)
	return Caret{
		Pos:      notedoc.Pos{Block: blockIndex, Offset: block.documentOffset(row.stops[i].offset)},
		Upstream: i == len(row.stops)-1 && rowIndex+1 < len(block.rows),
	}
}

// MoveVertical moves by visual rows. Keep goalX from the original CaretRect
// across successive moves to restore the column after shorter rows.
func (l *Layout) MoveVertical(caret Caret, rows int, goalX float32) Caret {
	block, index, _ := l.locate(caret)
	current := block.firstRow + index
	target := min(l.rowCount-1, max(0, current+rows))
	if current == target {
		return caret
	}
	i := sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].firstRow > target }) - 1
	return l.caretOnRow(i, target-l.blocks[i].firstRow, goalX)
}

// SelectionRects returns the highlight for each selected visual row. A
// selected paragraph break has a visible advance, including on empty blocks.
func (l *Layout) SelectionRects(sel notedoc.Selection) []ui.Rect {
	var rects []ui.Rect
	l.selectionRects(sel, func(rect ui.Rect) { rects = append(rects, rect) })
	return rects
}

func (l *Layout) selectionRects(sel notedoc.Selection, draw func(ui.Rect)) {
	l.selectionRectsBetween(sel, 0, len(l.blocks), 0, float32(math.Inf(1)), draw)
}

func (l *Layout) selectionRectsBetween(sel notedoc.Selection, first, endBlock int, top, bottom float32, draw func(ui.Rect)) {
	start, end := sel.Anchor, sel.Head
	if start.Block > end.Block || (start.Block == end.Block && start.Offset > end.Offset) {
		start, end = end, start
	}
	start.Block, end.Block = l.clampBlock(start.Block), l.clampBlock(end.Block)
	for i := max(start.Block, first); i < min(endBlock, end.Block+1); i++ {
		block := l.blocks[i]
		from, to := 0, block.end(len(block.rows)-1)
		if i == start.Block {
			from = block.visibleOffset(start.Offset)
		}
		if i == end.Block {
			to = block.visibleOffset(end.Offset)
		}
		if block.image {
			if from < to && block.rowY(1) > top && block.y < bottom {
				draw(block.imageRect())
			}
			continue
		}
		firstRow, endRow := block.visibleRows(top, bottom)
		for j := max(firstRow, block.rowFor(from, false)); j < endRow; j++ {
			row := block.rows[j]
			if row.stops[0].offset > to {
				break
			}
			left, right := row.xForOffset(from), row.xForOffset(to)
			if i < end.Block && j == len(block.rows)-1 {
				right += block.fontSize / 4
			}
			if right > left {
				draw(ui.Rect{X: left, Y: block.rowY(j), W: right - left, H: block.lineHeight})
			}
		}
	}
}

// TaskAt returns the block whose checkbox contains point.
func (l *Layout) TaskAt(point ui.Point) (int, bool) {
	i, _ := l.rowAt(point.Y)
	block := l.blocks[i]
	box := block.checkbox
	box.Y += block.y
	if contains(box, point) {
		return i, true
	}
	return 0, false
}

// LinkAt returns the URL under point, or an empty string.
func (l *Layout) LinkAt(point ui.Point) string {
	i, j := l.rowAt(point.Y)
	block := l.blocks[i]
	for _, part := range block.rows[j].fragments {
		bounds := ui.Rect{X: part.x, Y: block.rowY(j), W: part.width, H: block.lineHeight}
		if part.link != "" && contains(bounds, point) {
			return part.link
		}
	}
	return ""
}

// FileLinkAt returns the stored file ID under point, including over the
// file icon, or an empty string.
func (l *Layout) FileLinkAt(point ui.Point) string {
	return notedoc.FileRefID(l.LinkAt(point))
}

// ImageRect returns the picture bounds of the indexed block.
func (l *Layout) ImageRect(block int) (ui.Rect, bool) {
	if block < 0 || block >= len(l.blocks) || !l.blocks[block].image {
		return ui.Rect{}, false
	}
	return l.blocks[block].imageRect(), true
}

func (b placement) imageRect() ui.Rect {
	stops := b.rows[0].stops
	return ui.Rect{X: stops[0].x, Y: b.y, W: stops[1].x - stops[0].x, H: b.lineHeight}
}

// ImageAt returns the picture block whose bounds contain point.
func (l *Layout) ImageAt(point ui.Point) (int, bool) {
	i, _ := l.rowAt(point.Y)
	if rect, ok := l.ImageRect(i); ok && contains(rect, point) {
		return i, true
	}
	return 0, false
}

// ImageResizeHandle returns the bottom-right hit region inside the picture.
func (l *Layout) ImageResizeHandle(block int) (ui.Rect, bool) {
	rect, ok := l.ImageRect(block)
	if !ok || rect.W <= 0 {
		return ui.Rect{}, false
	}
	const handleSize = 14
	w, h := min(handleSize, rect.W), min(handleSize, rect.H)
	return ui.Rect{X: rect.X + rect.W - w, Y: rect.Y + rect.H - h, W: w, H: h}, true
}

// ImageResizeAt returns the picture block whose resize region contains point.
func (l *Layout) ImageResizeAt(point ui.Point) (int, bool) {
	i, _ := l.rowAt(point.Y)
	if rect, ok := l.ImageResizeHandle(i); ok && contains(rect, point) {
		return i, true
	}
	return 0, false
}

func contains(rect ui.Rect, point ui.Point) bool {
	return point.X >= rect.X && point.X < rect.X+rect.W && point.Y >= rect.Y && point.Y < rect.Y+rect.H
}
