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
	images     noteImageView
	imageAttrs []notedoc.ImageAttrs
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
		entry.imageAttrs = nil
		entry.title, entry.titleReady = "", false
		entry.runs = noteview.TextRunCache{}
	}
	return entry
}

func (entry *canvasNoteLayout) bodyLayout(width float32, style noteview.Style, measure noteview.MeasureFunc) *noteview.Layout {
	if entry.layout != nil && entry.width == width && entry.style == style {
		return entry.layout
	}
	entry.prepareDoc()
	entry.layout = entry.cache.Layout(entry.doc, width, style, nil, measure)
	entry.runs = noteview.TextRunCache{}
	entry.width, entry.style = width, style
	return entry.layout
}

func (entry *canvasNoteLayout) prepareDoc() {
	if entry.doc.Blocks != nil {
		return
	}
	entry.doc = notedoc.Parse(entry.body)
	for _, block := range entry.doc.Blocks {
		if block.Image != nil {
			entry.imageAttrs = append(entry.imageAttrs, *block.Image)
		}
	}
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

func (e *Editor) paintCanvasNote(p *ui.Painter, n Node, rect, viewport ui.Rect, width, radius, zoom float32, editing bool, a *desktop) {
	background, style := canvasNoteStyle(p.Theme(), n.NoteColor)
	textPixels := style.Body.Size * zoom * p.Scale()
	if textPixels < 2 || !a.paintCanvasNoteSkin(p, e, n, rect, viewport, radius) {
		p.Fill(rect, background, radius)
	}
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
	entry.prepareDoc()
	style = a.noteImageStyle(&entry.images, style, n.noteIdentity(), width-2*canvasNotePadding, zoom, p.Scale(), entry.imageAttrs)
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

func (a *desktop) canvasNoteHitLayout(n Node, point Point) (*canvasNoteLayout, *noteview.Layout, ui.Point) {
	e := a.editor
	if a.notes.measure == nil || !e.visible(n) || a.isEditingCanvasNote(e, n.ID) {
		return nil, nil, ui.Point{}
	}
	n = a.canvasNoteForPaint(e, n)
	if n.Config.Text == "" {
		return nil, nil, ui.Point{}
	}
	q := nodeRect(n, e.Assets)
	_, style := canvasNoteStyle(a.notes.theme, n.NoteColor)
	zoom := float32(e.View.Zoom)
	if style.Body.Size*zoom*a.notes.pixelRatio < 4 {
		return nil, nil, ui.Point{}
	}
	local := ui.Point{X: float32(point.X-q.X) - canvasNotePadding, Y: float32(point.Y-q.Y) - canvasNotePadding}
	w, h := float32(q.W)-2*canvasNotePadding, float32(q.H)-2*canvasNotePadding
	if local.X < 0 || local.Y < 0 || local.X >= w || local.Y >= h {
		return nil, nil, local
	}
	entry := e.canvasNoteLayout(n)
	entry.prepareDoc()
	style = a.noteImageStyle(&entry.images, style, n.noteIdentity(), w, zoom, a.notes.pixelRatio, entry.imageAttrs)
	layout := entry.bodyLayout(w, style, a.notes.measure)
	if local.Y >= canvasNoteBodyHeight(layout, h, zoom) {
		return nil, nil, local
	}
	return entry, layout, local
}

func (a *desktop) canvasNoteLink(n Node, at Point) string {
	if _, layout, local := a.canvasNoteHitLayout(n, at); layout != nil {
		return layout.LinkAt(local)
	}
	return ""
}

func (a *desktop) canvasNoteImage(n Node, at Point) notedoc.ImageAttrs {
	if entry, layout, local := a.canvasNoteHitLayout(n, at); layout != nil {
		if i, ok := layout.ImageAt(local); ok {
			return *entry.doc.Blocks[i].Image
		}
	}
	return notedoc.ImageAttrs{}
}

func (a *desktop) canvasNoteFileHover(c *ui.Context, canvas ui.Element) {
	var link, noteID string
	x, y, over := canvas.PointerPosition()
	if over && a.gesture == "" && a.notes.active == nil {
		point := a.editor.World(Point{float64(x), float64(y)})
		if n := a.editor.Node(a.editor.Hit(point)); n != nil && n.isNote() {
			link = a.canvasNoteLink(*n, point)
			noteID = n.noteIdentity()
			if link != "" || a.canvasNoteImage(*n, point).Src != "" {
				canvas.Cursor(ui.CursorPointer)
			}
		}
	}
	a.noteFilePopup(c, &a.notes.fileHover, noteID, link, x, y, float32(a.canvasW), float32(a.canvasH), nil)
}
