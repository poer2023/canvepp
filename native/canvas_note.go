package main

import (
	"strings"
	"unicode"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
)

const (
	canvasNotePadding     = 12
	canvasNoteOverflowGap = 4
)

func canvasNoteBodyHeight(layout *noteview.Layout, height, zoom float32) float32 {
	if layout.Height() <= height {
		return height
	}
	// The rule is one screen point thick. Reserve space for it and the gap
	// before looking for the last complete line in layout coordinates.
	return layout.CompleteRowsHeight(height - canvasNoteOverflowGap - 1/zoom)
}

type canvasNoteLayout struct {
	revision   int
	body       string
	doc        notedoc.Doc
	title      string
	titleReady bool
	width      float32
	style      noteview.Style
	layout     *noteview.Layout
	cache      noteview.Cache
	runs       noteview.TextRunCache
}

func canvasNoteStyle(theme *ui.Theme, name string) (ui.Color, noteview.Style) {
	fill, ink := notePalette(name, theme.Dark)
	background, text := ui.Hex(fill), ui.Hex(ink)
	style := noteview.DefaultStyle(theme)
	style.Colors.Text, style.Colors.Marker = text, text
	style.Colors.Link, style.Colors.Caret = text, text
	style.Colors.CodeBackground = background.Mix(text, .10)
	return background, style
}

func (e *Editor) canvasNoteLayout(n Node) *canvasNoteLayout {
	if e.noteLayouts == nil {
		e.noteLayouts = make(map[string]*canvasNoteLayout)
	}
	entry := e.noteLayouts[n.ID]
	if entry == nil {
		entry = new(canvasNoteLayout)
		e.noteLayouts[n.ID] = entry
	}
	if entry.body != n.Config.Text || entry.revision != n.ConfigVersion {
		entry.revision = n.ConfigVersion
		entry.body, entry.doc, entry.layout = n.Config.Text, notedoc.Doc{}, nil
		entry.title, entry.titleReady = "", false
		entry.runs = noteview.TextRunCache{}
	}
	return entry
}

func (entry *canvasNoteLayout) bodyLayout(width float32, style noteview.Style, measure noteview.MeasureFunc) *noteview.Layout {
	if entry.layout != nil && entry.width == width && entry.style == style {
		return entry.layout
	}
	if entry.doc.Blocks == nil {
		entry.doc = notedoc.Parse(entry.body)
	}
	entry.layout = entry.cache.Layout(entry.doc, width, style, nil, measure)
	entry.runs = noteview.TextRunCache{}
	entry.width, entry.style = width, style
	return entry.layout
}

func (entry *canvasNoteLayout) firstLine() string {
	if !entry.titleReady {
		line, _, _ := strings.Cut(strings.TrimLeftFunc(entry.body, unicode.IsSpace), "\n")
		entry.title = strings.TrimSpace(notedoc.Parse(line).Blocks[0].PlainText())
		chars := 0
		for i := range entry.title {
			if chars == 42 {
				entry.title = entry.title[:i] + "…"
				break
			}
			chars++
		}
		entry.titleReady = true
	}
	return entry.title
}

func (e *Editor) paintCanvasNote(p *ui.Painter, n Node, rect, viewport ui.Rect, width, radius, zoom float32, editing bool) {
	background, style := canvasNoteStyle(p.Theme(), n.NoteColor)
	p.Fill(rect, background, radius)
	textPixels := style.Body.Size * zoom * p.Scale()
	if editing || textPixels < 2 || n.Config.Text == "" {
		return
	}
	pad := canvasNotePadding * zoom
	content := ui.Rect{X: rect.X + pad, Y: rect.Y + pad, W: rect.W - 2*pad, H: rect.H - 2*pad}
	visibleTop, visibleBottom := max(content.Y, viewport.Y), min(content.Y+content.H, viewport.Y+viewport.H)
	if visibleTop >= visibleBottom || max(content.X, viewport.X) >= min(content.X+content.W, viewport.X+viewport.W) {
		return
	}
	entry := e.canvasNoteLayout(n)
	if textPixels < 4 {
		if title := entry.firstLine(); title != "" {
			font := style.Body
			font.Size *= zoom
			p.Clip(content, 0, func() { p.TextFont(content.X, content.Y, title, font, style.Colors.Text) })
		}
		return
	}
	// Read the width before projecting it so small changes in zoom cannot
	// perturb the cached layout key through floating-point rounding.
	layout := entry.bodyLayout(width-2*canvasNotePadding, style, p.TextWidth)
	limit := content.H / zoom
	bodyHeight := canvasNoteBodyHeight(layout, limit, zoom)
	if layout.Height() > limit {
		lineHeight := min(float32(1), content.H)
		p.Fill(ui.Rect{X: content.X, Y: content.Y + content.H - lineHeight, W: content.W, H: lineHeight}, background.Mix(style.Colors.Text, .5), 0)
		content.H = bodyHeight * zoom
	}
	visibleBottom = min(visibleBottom, content.Y+content.H)
	if visibleTop >= visibleBottom {
		return
	}
	rows := noteview.RowRange{Top: (visibleTop - content.Y) / zoom, Bottom: min(bodyHeight, (visibleBottom-content.Y)/zoom)}
	p.ClipScale(content, zoom, func() {
		layout.Paint(p, ui.Point{}, noteview.PaintOptions{VisibleRows: &rows, TextRuns: &entry.runs})
	})
}
