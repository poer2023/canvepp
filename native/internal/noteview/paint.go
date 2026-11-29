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

func (c *TextRunCache) text(p *ui.Painter) paintTextFunc {
	if c == nil {
		return p.TextFont
	}
	return func(x, y float32, text string, font ui.Font, color ui.Color) {
		key := measureKey{text, font}
		run, ok := c.runs[key]
		if !ok {
			run = p.PrepareTextRun(text, font)
			if c.runs == nil {
				c.runs = make(map[measureKey]ui.TextRun)
			}
			c.runs[key] = run
		}
		p.DrawTextRun(x, y, run, color)
	}
}

// Paint draws the note at origin using its cached geometry. The host owns
// the note background, clip and caret blink schedule.
func (l *Layout) Paint(p *ui.Painter, origin ui.Point, options PaintOptions) {
	top, bottom := float32(0), float32(math.Inf(1))
	if visible := options.VisibleRows; visible != nil {
		if visible.Top >= visible.Bottom {
			return
		}
		top, bottom = visible.Top, visible.Bottom
	}
	l.paint(p, origin, options, top, bottom, options.TextRuns.text(p))
}

type paintTextFunc func(x, y float32, text string, font ui.Font, color ui.Color)

func (l *Layout) paint(p *ui.Painter, origin ui.Point, options PaintOptions, top, bottom float32, text paintTextFunc) {
	first := sort.Search(len(l.blocks), func(i int) bool {
		block := l.blocks[i]
		return block.rowY(len(block.rows)) > top
	})
	end := sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].y >= bottom })
	// Paint code backgrounds before selection so the highlight stays visible.
	// Only emit drawing commands for rows intersecting the viewport.
	visible := l.blocks[first:max(first, end)]
	for _, block := range visible {
		from, to := block.visibleRows(top, bottom)
		for j := from; j < to; j++ {
			for _, part := range block.rows[j].fragments {
				if part.marks&notedoc.Code != 0 {
					p.Fill(ui.Rect{X: origin.X + part.x, Y: origin.Y + block.rowY(j),
						W: part.width, H: block.lineHeight}, l.colors.CodeBackground, 0)
				}
			}
		}
	}
	if options.Selection != nil {
		l.selectionRectsBetween(*options.Selection, first, end, top, bottom, func(rect ui.Rect) {
			p.Fill(translated(rect, origin), l.colors.Selection, 0)
		})
	}
	for _, block := range visible {
		from, to := block.visibleRows(top, bottom)
		blockTop := origin.Y + block.y
		if from == 0 && block.marker.text != "" {
			marker := block.marker
			text(origin.X+marker.x, textTop(blockTop, block.lineHeight, marker.font.Size), marker.text, marker.font, l.colors.Marker)
		}
		if from == 0 && block.checkbox.W > 0 {
			l.paintCheckbox(p, translated(block.checkbox, ui.Point{X: origin.X, Y: blockTop}), block.checked)
		}
		for j := from; j < to; j++ {
			y := origin.Y + block.rowY(j)
			for _, part := range block.rows[j].fragments {
				l.paintFragment(p, origin.X+part.x, textTop(y, block.lineHeight, part.font.Size), part, text)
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
		if rect.Y+rect.H > top && rect.Y < bottom {
			p.Fill(translated(rect, origin), l.colors.Caret, 0)
		}
	}
}

func (b placement) visibleRows(top, bottom float32) (from, to int) {
	from = sort.Search(len(b.rows), func(i int) bool { return b.rowY(i+1) > top })
	to = sort.Search(len(b.rows), func(i int) bool { return b.rowY(i) >= bottom })
	return from, to
}

func textTop(top, lineHeight, size float32) float32 {
	return top + (lineHeight-size)/2
}

func (l *Layout) paintFragment(p *ui.Painter, x, y float32, part fragment, text paintTextFunc) {
	color := l.colors.Text
	if part.link != "" {
		color = l.colors.Link
	}
	text(x, y, part.text, part.font, color)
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
