package noteview

import (
	"math"
	"sort"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

// PaintOptions enables transient editor decorations. Caret controls whether
// an insertion bar is visible. CompositionCaret overrides its geometry when
// a composition is active.
type PaintOptions struct {
	Selection        *notedoc.Selection
	Caret            *Caret
	CompositionCaret *int
	VisibleRows      *RowRange
	TextRuns         *TextRunCache
}

// RowRange bounds displayed rows in content-local points. The host still
// clips the note to its viewport to handle partially visible rows.
type RowRange struct{ Top, Bottom float32 }

// TextRunCache retains the baseline measurements of a displayed layout.
// Use its zero value when replacing the layout or changing the measuring backend.
type TextRunCache struct{ runs map[measureKey]ui.TextRun }

func (c *TextRunCache) paint(p *ui.Painter, x, y float32, part fragment, color ui.Color) {
	if c == nil {
		p.TextFont(x, y, part.text, part.font, color)
		return
	}
	key := measureKey{part.text, part.font}
	run, ok := c.runs[key]
	if !ok {
		run = p.PrepareTextRun(part.text, part.font)
		if c.runs == nil {
			c.runs = make(map[measureKey]ui.TextRun)
		}
		c.runs[key] = run
	}
	p.DrawTextRun(x, y, run, color)
}

// Paint draws the note at origin using its cached geometry. The host owns
// the note background, clip and caret blink schedule.
func (l *Layout) Paint(p *ui.Painter, origin ui.Point, options PaintOptions) {
	blocks := l.blocks
	if visible := options.VisibleRows; visible != nil {
		if visible.Top >= visible.Bottom {
			return
		}
		first := sort.Search(len(blocks), func(i int) bool {
			return blocks[i].rowY(len(blocks[i].rows)) > visible.Top
		})
		end := sort.Search(len(blocks), func(i int) bool {
			return blocks[i].y >= visible.Bottom
		})
		blocks = blocks[first:end]
	}
	// Paint code backgrounds before selection so the highlight stays
	// visible over code. Paint ink and the insertion bar above both.
	for _, block := range blocks {
		first, end := block.visibleRows(options.VisibleRows)
		for j := first; j < end; j++ {
			row := block.rows[j]
			for _, part := range row.fragments {
				if part.marks&notedoc.Code != 0 {
					p.Fill(ui.Rect{X: origin.X + part.x, Y: origin.Y + block.rowY(j),
						W: part.width, H: block.lineHeight}, l.colors.CodeBackground, 0)
				}
			}
		}
	}
	if options.Selection != nil {
		l.selectionRects(*options.Selection, func(rect ui.Rect) {
			p.Fill(translated(rect, origin), l.colors.Selection, 0)
		})
	}
	for _, block := range blocks {
		first, end := block.visibleRows(options.VisibleRows)
		top := origin.Y + block.y
		if first == 0 && block.marker.text != "" {
			marker := block.marker
			options.TextRuns.paint(p, origin.X+marker.x, textTop(top, block.lineHeight, marker.font.Size), marker, l.colors.Marker)
		}
		if first == 0 && block.checkbox.W > 0 {
			l.paintCheckbox(p, translated(block.checkbox, ui.Point{X: origin.X, Y: top}), block.checked)
		}
		for j := first; j < end; j++ {
			row := block.rows[j]
			top := origin.Y + block.rowY(j)
			for _, part := range row.fragments {
				l.paintFragment(p, origin.X+part.x, textTop(top, block.lineHeight, part.font.Size), part, options.TextRuns)
			}
		}
	}
	if options.Caret != nil {
		rect := l.CaretRect(*options.Caret)
		if options.CompositionCaret != nil {
			if composition, ok := l.CompositionRect(*options.CompositionCaret); ok {
				rect = composition
			}
		}
		p.Fill(translated(rect, origin), l.colors.Caret, 0)
	}
}

func (b placement) visibleRows(visible *RowRange) (first, end int) {
	if visible == nil {
		return 0, len(b.rows)
	}
	first = max(0, int(math.Floor(float64((visible.Top-b.y)/b.lineHeight))))
	end = min(len(b.rows), int(math.Ceil(float64((visible.Bottom-b.y)/b.lineHeight))))
	return first, end
}

func textTop(top, lineHeight, size float32) float32 {
	return top + (lineHeight-size)/2
}

func (l *Layout) paintFragment(p *ui.Painter, x, y float32, part fragment, runs *TextRunCache) {
	color := l.colors.Text
	if part.link != "" {
		color = l.colors.Link
	}
	runs.paint(p, x, y, part, color)
	if part.marks&notedoc.Strike != 0 {
		strike := y + part.font.Size*.55
		p.Line(x, strike, x+part.width, strike, l.caretWidth, color)
	}
	if part.link != "" || part.composing {
		underline := y + part.font.Size
		p.Line(x, underline, x+part.width, underline, l.caretWidth, color)
	}
}

func (l *Layout) paintCheckbox(p *ui.Painter, box ui.Rect, checked bool) {
	width := l.caretWidth
	// Stroke inward so the visible outline and the hit box agree.
	p.Stroke(ui.Rect{X: box.X + width/2, Y: box.Y + width/2, W: box.W - width, H: box.H - width},
		l.colors.Marker, box.W/6, width)
	if checked {
		at := func(x, y float32) [2]float32 { return [2]float32{box.X + x*box.W, box.Y + y*box.H} }
		p.StrokePolyline([][2]float32{at(.22, .52), at(.42, .71), at(.78, .31)}, width, l.colors.Marker)
	}
}

func translated(rect ui.Rect, origin ui.Point) ui.Rect {
	rect.X += origin.X
	rect.Y += origin.Y
	return rect
}
