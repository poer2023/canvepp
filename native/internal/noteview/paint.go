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
	// Paint pictures and text backgrounds before selection.
	// Only emit drawing commands for rows intersecting the viewport.
	visible := l.blocks[first:max(first, end)]
	for _, block := range visible {
		if block.image {
			l.paintImage(p, block, origin)
			continue
		}
		from, to := block.visibleRows(top, bottom)
		for j := from; j < to; j++ {
			for _, part := range block.rows[j].fragments {
				background := l.highlightBackground(part.highlight)
				if background.A == 0 && part.marks&notedoc.Code != 0 {
					background = l.colors.CodeBackground
				}
				if background.A != 0 {
					p.Fill(ui.Rect{X: origin.X + part.x, Y: origin.Y + block.rowY(j),
						W: part.width, H: block.lineHeight}, background, 0)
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
	if l.highlightBackground(part.highlight).A != 0 && l.colors.HighlightText.A != 0 {
		color = l.colors.HighlightText
	}
	if part.fileIcon > 0 {
		side := part.fileIcon * .8
		p.Icon(fileLinkIcon, ui.Rect{X: x, Y: y + (part.font.Size-side)/2, W: side, H: side}, color)
	}
	text(x+part.fileIcon, y, part.text, part.font, color)
	if part.marks&notedoc.Strike != 0 {
		strike := y + part.font.Size*.55
		p.Line(x, strike, x+part.width, strike, l.caretWidth, color)
	}
	if part.link != "" || part.composing {
		underline := y + part.font.Size
		p.Line(x, underline, x+part.width, underline, l.caretWidth, color)
	}
}

func (l *Layout) highlightBackground(color notedoc.Highlight) ui.Color {
	if color == notedoc.NoHighlight || int(color) >= len(l.colors.Highlights) {
		return ui.Transparent
	}
	return l.colors.Highlights[color]
}

func (l *Layout) paintImage(p *ui.Painter, block placement, origin ui.Point) {
	rect := translated(block.imageRect(), origin)
	if rect.W <= 0 {
		return
	}
	if block.bitmap != nil {
		p.Image(block.bitmap, rect, ui.Contain)
		return
	}
	p.Fill(rect, l.colors.CodeBackground, 0)
	side := min(block.fontSize*1.5, rect.W/2, rect.H/2)
	p.Icon(imagePlaceholderIcon, ui.Rect{X: rect.X + (rect.W-side)/2, Y: rect.Y + (rect.H-side)/2, W: side, H: side}, l.colors.Marker)
}

// Lucide file-text and image glyphs, matching the host's icon set.
var fileLinkIcon = noteGlyph(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/>
<path d="M14 2v4a2 2 0 0 0 2 2h4M10 9H8m8 4H8m8 4H8"/>`)

var imagePlaceholderIcon = noteGlyph(`<rect x="3" y="3" width="18" height="18" rx="2"/>
<circle cx="9" cy="9" r="2"/><path d="m21 15-3.1-3.1a2 2 0 0 0-2.8 0L6 21"/>`)

func noteGlyph(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + paths + "</svg>"))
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
