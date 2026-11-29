// Package noteview lays out and paints sticky note documents for display and editing.
package noteview

import (
	"hash/maphash"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"

	"github.com/go-text/typesetting/segmenter"
)

// MeasureFunc returns the advance of an unwrapped run in font.
type MeasureFunc func(text string, font ui.Font) float32

// Colors are supplied by the note's host and can change without reflow.
type Colors struct {
	Text, Marker, Link, CodeBackground, Selection, Caret ui.Color
	Highlights                                           [notedoc.HighlightGray + 1]ui.Color
	HighlightText                                        ui.Color
}

// Style gives font sizes and spacing in points at Scale 1. LineHeight in
// Body is a multiplier and applies to headings as well.
type Style struct {
	Body                            ui.Font
	HeadingSizes                    [3]float32
	CodeFamily                      string
	BlockGap, Indent, MarkerGap     float32
	CheckboxSize, CaretWidth, Scale float32
	Colors                          Colors
	ResolveImage                    *ImageResolver
}

const DefaultBodySize = 14

var bodySize atomic.Int32

// SetBodySize applies the active library's typography to newly built styles.
func SetBodySize(points int) { bodySize.Store(int32(points)) }

func DefaultStyle(theme *ui.Theme) Style {
	size := bodySize.Load()
	if size == 0 {
		size = DefaultBodySize
	}
	link := theme.Accent
	if theme.Dark {
		link = link.Mix(theme.Text, .35)
	}
	highlights, ink := lightHighlights, ui.Hex("#202020")
	if theme.Dark {
		highlights, ink = darkHighlights, ui.Hex("#f4f4f4")
	}
	return Style{
		Body:         ui.Font{Size: float32(size), LineHeight: 1.45, Family: theme.Font},
		HeadingSizes: [3]float32{22, 18, 16}, CodeFamily: "monospace",
		BlockGap: 4, Indent: 16, MarkerGap: 6, CheckboxSize: 12, CaretWidth: 1, Scale: 1,
		Colors: Colors{Text: theme.Text, Marker: theme.TextMuted, Link: link,
			CodeBackground: theme.SurfaceHover, Selection: theme.Selection, Caret: theme.Text,
			Highlights: highlights, HighlightText: ink},
	}
}

// Composition inserts display-only text at a document position.
type Composition struct {
	At   notedoc.Pos
	Text string
}

// Cache reuses shaped blocks across edits, including blocks that shift index.
// Give each note its own cache and reset it when changing text engines. A
// cache is owned by one goroutine; its layout snapshots can be retained.
type Cache struct {
	settings layoutSettings
	blocks   map[blockKey]cachedBlock
	images   map[imageKey]*blockLayout
	widths   map[measureKey]float32
	result   *Layout
	scratch  blockScratch
}

type layoutSettings struct {
	width float32
	style Style
}

type blockKey struct {
	kind      notedoc.BlockKind
	level     int
	checked   bool
	number    int
	runs      uint64
	composing string
	composeAt int
}

type cachedBlock struct {
	runs   []notedoc.Run
	layout *blockLayout
}

// Layout is a snapshot in content-local points. A subsequent Cache.Layout
// call does not change previously returned geometry.
type Layout struct {
	blocks           []placement
	height           float32
	rowCount         int
	colors           Colors
	caretWidth       float32
	compositionBlock int
}

type placement struct {
	*blockLayout
	y        float32
	firstRow int
	bitmap   *ui.Bitmap
}

type blockLayout struct {
	rows         []row
	marker       fragment
	checkbox     ui.Rect
	checked      bool
	lineHeight   float32
	fontSize     float32
	length       int
	composingAt  int
	composingLen int
	image        bool
}

type row struct {
	stops     []stop
	fragments []fragment
}

type stop struct {
	offset int // Byte index in the visible text, including any composition.
	x      float32
}

type appearance struct {
	marks     notedoc.Marks
	link      string
	highlight notedoc.Highlight
	fileIcon  float32
	composing bool
}

type fragment struct {
	text string
	font ui.Font
	appearance
	x, width float32
}

var runHashSeed = maphash.MakeSeed()

func hashRuns(runs []notedoc.Run) uint64 {
	var hash maphash.Hash
	hash.SetSeed(runHashSeed)
	for _, run := range runs {
		maphash.WriteComparable(&hash, run)
	}
	return hash.Sum64()
}

// Layout uses width in points after scaling, excluding any host padding.
// measure must remain compatible with the Painter that will draw the result.
// Use a zero Cache to lay out a new note or to discard measurements after
// changing the measuring backend.
func (c *Cache) Layout(doc notedoc.Doc, width float32, style Style, composition *Composition, measure MeasureFunc) *Layout {
	if style.Scale <= 0 {
		style.Scale = 1
	}
	colors := style.Colors
	style.Colors = Colors{}
	resolveImage := style.ResolveImage
	style.ResolveImage = nil
	settings := layoutSettings{max(0, width), style}
	old := c.blocks
	oldImages := c.images
	if settings != c.settings {
		old = nil
		oldImages = nil
	}
	if style != c.settings.style {
		c.widths = nil
	}
	blocks := doc.Blocks
	if len(blocks) == 0 {
		blocks = []notedoc.Block{{}}
	}
	result := &Layout{
		blocks: make([]placement, len(blocks)), colors: colors, compositionBlock: -1,
		caretWidth: style.CaretWidth * style.Scale,
	}
	cache := make(map[blockKey]cachedBlock, len(blocks))
	var images map[imageKey]*blockLayout
	builder := blockBuilder{measure: measure, widths: c.widths, scratch: &c.scratch}
	var numbers [2]int
	unchanged := old != nil && len(blocks) == len(c.result.blocks)
	for i, block := range blocks {
		p := placement{y: result.height, firstRow: result.rowCount}
		if block.Kind == notedoc.Image && block.Image != nil {
			if images == nil {
				images = make(map[imageKey]*blockLayout)
			}
			p.blockLayout, p.bitmap = layoutImage(*block.Image, settings, resolveImage, oldImages, images)
			numbers = [2]int{}
		} else {
			level := min(1, max(0, block.Level))
			if block.Kind == notedoc.Paragraph || block.Kind == notedoc.Heading {
				level = 0
			}
			if level == 0 {
				numbers[1] = 0
			}
			if block.Kind == notedoc.Ordered {
				numbers[level]++
			} else {
				numbers[level] = 0
			}
			key := blockKey{kind: block.Kind, level: level, checked: block.Checked,
				number: numbers[level], runs: hashRuns(block.Runs)}
			if block.Kind == notedoc.Heading {
				key.level = min(3, max(1, block.Level))
			}
			if composition != nil && composition.At.Block == i && composition.Text != "" {
				key.composing, key.composeAt = composition.Text, composition.At.Offset
				result.compositionBlock = i
			}
			entry, found := cache[key]
			if !found || !slices.Equal(entry.runs, block.Runs) {
				entry, found = old[key]
				if !found || !slices.Equal(entry.runs, block.Runs) {
					entry = cachedBlock{slices.Clone(block.Runs), builder.layout(block.Runs, key, settings)}
				}
				cache[key] = entry
			}
			p.blockLayout = entry.layout
		}
		result.blocks[i] = p
		if unchanged && p != c.result.blocks[i] {
			unchanged = false
		}
		result.rowCount += len(p.rows)
		result.height += p.lineHeight * float32(len(p.rows))
		if i+1 < len(blocks) {
			result.height += style.BlockGap * style.Scale
		}
	}
	if unchanged && c.result.colors == colors && c.result.compositionBlock == result.compositionBlock {
		return c.result
	}
	c.settings, c.blocks, c.images, c.widths, c.result = settings, cache, images, builder.widths, result
	return result
}

// Height is the full content height, including gaps between blocks.
func (l *Layout) Height() float32 { return l.height }

// CompleteRowsHeight returns the bottom of the last row that fits in limit.
func (l *Layout) CompleteRowsHeight(limit float32) float32 {
	i := sort.Search(len(l.blocks), func(i int) bool {
		b := l.blocks[i]
		return b.rowY(len(b.rows)) > limit
	})
	if i < len(l.blocks) {
		b := l.blocks[i]
		rows := sort.Search(len(b.rows), func(j int) bool { return b.rowY(j+1) > limit })
		if rows > 0 {
			return b.rowY(rows)
		}
	}
	if i > 0 {
		b := l.blocks[i-1]
		return b.rowY(len(b.rows))
	}
	return 0
}

type blockBuilder struct {
	measure MeasureFunc
	widths  map[measureKey]float32
	scratch *blockScratch
}

// Only complete rows escape the builder; segmentation and line scanning
// can reuse their scratch storage on consecutive edits of a long block.
type blockScratch struct {
	seg    segmenter.Segmenter
	breaks []ui.TextBreak
}

type measureKey struct {
	text string
	font ui.Font
}

func (b *blockBuilder) width(text string, font ui.Font) float32 {
	key := measureKey{text, font}
	if width, found := b.widths[key]; found {
		return width
	}
	if b.widths == nil {
		b.widths = make(map[measureKey]float32)
	}
	// Keep exact prefix widths across edits without retaining the entire
	// history of a frequently edited note.
	if len(b.widths) >= 8192 {
		clear(b.widths)
	}
	width := b.measure(text, font)
	b.widths[key] = width
	return width
}

type piece struct {
	start, end int
	font       ui.Font
	appearance
}

func (b *blockBuilder) layout(runs []notedoc.Run, key blockKey, settings layoutSettings) *blockLayout {
	s := settings.style
	font := s.Body
	if key.kind == notedoc.Heading {
		font.Size = s.HeadingSizes[key.level-1]
		font.Weight = max(font.Weight, 700)
	}
	font.Size *= s.Scale
	lineHeight := font.Size * font.LineHeight
	block := &blockLayout{lineHeight: lineHeight, fontSize: font.Size, checked: key.checked}
	var x float32
	switch key.kind {
	case notedoc.Bullet, notedoc.Ordered:
		x = float32(key.level) * s.Indent * s.Scale
		marker := "•"
		if key.kind == notedoc.Ordered {
			marker = strconv.Itoa(key.number) + "."
		}
		width := b.width(marker, font)
		block.marker = fragment{text: marker, font: font, x: x, width: width}
		x += width + s.MarkerGap*s.Scale
	case notedoc.Task:
		x = float32(key.level) * s.Indent * s.Scale
		side := s.CheckboxSize * s.Scale
		block.checkbox = ui.Rect{X: x, Y: (lineHeight - side) / 2, W: side, H: side}
		x += side + s.MarkerGap*s.Scale
	}
	text, pieces := blockText(runs, key, s.CodeFamily, font, block)
	block.rows = b.wrap(text, pieces, x, max(0, settings.width-x))
	if key.kind == notedoc.Task {
		block.alignTaskCheckbox()
	}
	return block
}

// Only the first wrapped row contributes. The box used by Paint and TaskAt
// shares the union of the first row's visible glyphs, including fallback runs.
func (b *blockLayout) alignTaskCheckbox() {
	top, bottom := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, part := range b.rows[0].fragments {
		if strings.TrimSpace(part.text) == "" {
			continue
		}
		if a, z, ok := taskInkBounds(part.text, part.font); ok {
			y := textTop(0, b.lineHeight, part.font.Size)
			top, bottom = min(top, y+a), max(bottom, y+z)
		}
	}
	if bottom > top {
		b.checkbox.Y = (top + bottom - b.checkbox.H) / 2
	}
}

func blockText(runs []notedoc.Run, key blockKey, codeFamily string, font ui.Font, block *blockLayout) (string, []piece) {
	var visible strings.Builder
	for _, run := range runs {
		block.length += len(run.Text)
	}
	visible.Grow(block.length + len(key.composing))
	block.composingLen = len(key.composing)
	block.composingAt = min(block.length, max(0, key.composeAt))
	pieces := make([]piece, 0, len(runs)+2)
	appendPiece := func(text string, style appearance) {
		if text == "" {
			return
		}
		start := visible.Len()
		visible.WriteString(text)
		runFont := font
		if style.marks&notedoc.Bold != 0 {
			runFont.Weight = max(font.Weight, 700)
		}
		runFont.Italic = font.Italic || style.marks&notedoc.Italic != 0
		if style.marks&notedoc.Code != 0 {
			runFont.Family = codeFamily
		}
		pieces = append(pieces, piece{start, visible.Len(), runFont, style})
	}
	inserted := key.composing == ""
	previousLink := ""
	for _, run := range runs {
		style := appearance{marks: run.Marks, link: run.Link, highlight: run.Highlight}
		if run.Link != previousLink && notedoc.FileRefID(run.Link) != "" {
			style.fileIcon = font.Size
		}
		previousLink = run.Link
		value := run.Text
		if !inserted && block.composingAt <= visible.Len()+len(value) {
			offset := block.composingAt - visible.Len()
			for offset > 0 && offset < len(value) && !utf8.RuneStart(value[offset]) {
				offset--
			}
			block.composingAt = visible.Len() + offset
			appendPiece(value[:offset], style)
			appendPiece(key.composing, appearance{marks: run.Marks, highlight: run.Highlight, composing: true})
			if offset > 0 {
				style.fileIcon = 0
			}
			value, inserted = value[offset:], true
		}
		appendPiece(value, style)
	}
	if !inserted {
		appendPiece(key.composing, appearance{composing: true})
	}
	text := visible.String()
	if key.composing == "" {
		pieces = referencePieces(text, pieces)
	}
	return text, pieces
}

func (b *blockBuilder) boundaries(text string) []ui.TextBreak {
	if breaks := ui.AppendTextBreaks(b.scratch.breaks[:0], text, &b.scratch.seg); breaks != nil {
		b.scratch.breaks = breaks
		return breaks
	}
	// Preserve original byte offsets even if a caller constructs a block
	// with invalid UTF-8. Go's range treats each invalid byte as a rune.
	breaks := make([]ui.TextBreak, 1, len(text)+1)
	for offset := range text {
		if offset != 0 {
			breaks = append(breaks, ui.TextBreak{ByteOffset: offset})
		}
	}
	return append(breaks, ui.TextBreak{ByteOffset: len(text), Legal: true})
}

func (b *blockBuilder) wrap(text string, pieces []piece, x, width float32) []row {
	if text == "" {
		return []row{{stops: []stop{{x: x}}}}
	}
	breaks := b.boundaries(text)
	var total float32
	for _, part := range pieces {
		total += b.width(text[part.start:part.end], part.font) + part.fileIcon
	}
	// Match B-3: if the whole line fits, leave it intact. Otherwise stop
	// at the first overflow, even when shaping makes a later prefix fit.
	checkWidth := total > width
	var rows []row
	var scratch [64]stop
	stops := scratch[:0]
	for start, last := 0, len(breaks)-1; start < last; {
		offset := breaks[start].ByteOffset
		first := sort.Search(len(pieces), func(i int) bool { return pieces[i].end > offset })
		i := first
		prefix := float32(0)
		stops = append(stops[:0], stop{offset, x})
		fit, word := start, start
		for end := start + 1; end <= last; end++ {
			at := breaks[end].ByteOffset
			for pieces[i].end < at {
				part := pieces[i]
				prefix += b.pieceWidth(text, part, offset, part.end)
				i++
			}
			part := pieces[i]
			advance := prefix + b.pieceWidth(text, part, offset, at)
			if checkWidth && advance > width && fit > start {
				break
			}
			fit = end
			stops = append(stops, stop{at, x + advance})
			if breaks[end].Legal {
				word = end
			}
		}
		// Prefer a Unicode word break and fall back to a whole grapheme for
		// text without a fitting break opportunity.
		if fit < last && word > start {
			fit = word
		}
		onRow := slices.Clone(stops[:fit-start+1])
		// Prefix advances can briefly go backwards (kerning, ligatures).
		// Keep hit positions ordered without moving the actual line end.
		for j := len(onRow) - 2; j > 0; j-- {
			onRow[j].x = max(x, min(onRow[j].x, onRow[j+1].x))
		}
		out := row{stops: onRow}
		at, end := x, breaks[fit].ByteOffset
		for _, part := range pieces[first:] {
			value := text[max(offset, part.start):min(end, part.end)]
			w := b.pieceWidth(text, part, offset, min(end, part.end))
			if offset > part.start {
				part.fileIcon = 0
			}
			out.fragments = append(out.fragments, fragment{value, part.font, part.appearance, at, w})
			at += w
			if part.end >= end {
				break
			}
		}
		rows = append(rows, out)
		start = fit
	}
	return rows
}

func (b *blockBuilder) pieceWidth(text string, part piece, start, end int) float32 {
	width := b.width(text[max(start, part.start):end], part.font)
	if start <= part.start {
		width += part.fileIcon
	}
	return width
}
