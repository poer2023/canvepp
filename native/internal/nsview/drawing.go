package nsview

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strings"
	"time"

	"github.com/go-text/typesetting/segmenter"
	"github.com/nsgo-dev/nsgo/core"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

type Bitmap struct {
	pixels    *image.RGBA
	pixelated bool
}

func (b *Bitmap) Pixelated() *Bitmap {
	b.pixelated = true
	return b
}

func NewBitmap(img image.Image) *Bitmap {
	b := img.Bounds()
	// Keep the buffer when it is already a tightly packed RGBA at origin;
	// decoded images frequently qualify and skipping the copy saves megabytes.
	if rgba, ok := img.(*image.RGBA); ok && b.Min == (image.Point{}) && rgba.Stride == 4*b.Dx() {
		return &Bitmap{pixels: rgba}
	}
	pixels := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(pixels, pixels.Bounds(), img, b.Min, draw.Src)
	return &Bitmap{pixels: pixels}
}
func DecodeBitmap(data []byte) (*Bitmap, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return NewBitmap(img), nil
}
func (b *Bitmap) Size() (int, int) {
	if b == nil {
		return 0, 0
	}
	return b.pixels.Rect.Dx(), b.pixels.Rect.Dy()
}
func (b *Bitmap) ColorAt(x, y int) Color {
	if b == nil {
		return Transparent
	}
	c := color.NRGBAModel.Convert(b.pixels.At(x, y)).(color.NRGBA)
	return Color{c.R, c.G, c.B, c.A}
}
func (b *Bitmap) source() core.ImageSource {
	if b == nil {
		return core.ImageSource{}
	}
	return core.ImageSource{Pixels: b.pixels}
}

type Fit uint8

const (
	Contain Fit = iota
	Cover
)

func fitMode(f Fit) core.ResizeMode {
	if f == Cover {
		return core.Cover
	}
	return core.Contain
}
func (e Element) Fit(f Fit) Element       { e.fit = f; return e }
func Image(c *Context, b *Bitmap) Element { e := makeElement(c, kindImage); e.image = b; return e }

type SVG struct{ raw *core.SVG }

func MustParseSVG(data []byte) *SVG { return &SVG{core.MustParseSVG(data)} }
func Icon(c *Context, svg *SVG, size ...float32) Element {
	e := makeElement(c, kindIcon)
	e.icon = svg
	if len(size) > 0 {
		e.Size(size[0], size[0])
	}
	return e
}

type Font struct {
	Size, LineHeight float32
	Weight           int
	Family           string
	Italic           bool
}
type Span struct {
	Text   string
	Size   float32
	Weight int
}
type TextLayout struct {
	lines   []string
	font    core.Font
	advance float32
	width   float32
}

var hardLineBreaks = strings.NewReplacer(
	"\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n",
)

func (f Font) native() core.Font {
	return core.Font{Family: f.Family, Size: core.Points(f.Size), Weight: core.FontWeight(f.Weight), Italic: f.Italic}
}

func ShapeText(text string, font Font, wrap float32) *TextLayout {
	var drawing core.Drawing
	// Without a platform text engine NSGo measures by rune count. Use
	// that exact advance, including its default font size and rounding.
	return shapeTextWithRuneAdvance(text, font, wrap, drawing.TextMetrics, drawing.TextMetrics("x", font.native()).Width)
}

func (c *Context) ShapeText(text string, font Font, wrap float32) *TextLayout {
	return shapeText(text, font, wrap, c.surface.scope.MeasureText)
}

func (p *Painter) ShapeText(text string, font Font, wrap float32) *TextLayout {
	return shapeText(text, font, wrap, p.drawing.TextMetrics)
}

// TextWidth measures a single, unwrapped run in the same font used by TextFont.
func (c *Context) TextWidth(text string, font Font) float32 {
	return c.surface.scope.MeasureText(text, font.native()).Width
}

func (p *Painter) TextWidth(text string, font Font) float32 {
	return p.drawing.TextMetrics(text, font.native()).Width
}

func (l *TextLayout) Size() (float32, float32) {
	return l.width, float32(len(l.lines)) * l.advance
}

func shapeText(text string, font Font, wrap float32, measure func(string, core.Font) core.TextMetrics) *TextLayout {
	return shapeTextWithRuneAdvance(text, font, wrap, measure, 0)
}

func shapeTextWithRuneAdvance(text string, font Font, wrap float32, measure func(string, core.Font) core.TextMetrics, runeAdvance float32) *TextLayout {
	layout := &TextLayout{font: font.native(), advance: font.Size * font.LineHeight}
	if layout.advance <= 0 {
		layout.advance = measure("", layout.font).LineHeight
	}
	measureWidth := func(s string) float32 { return measure(s, layout.font).Width }
	var seg segmenter.Segmenter
	for _, line := range strings.Split(hardLineBreaks.Replace(text), "\n") {
		width := measureWidth(line)
		if wrap <= 0 || width <= wrap {
			layout.addLine(line, width)
			continue
		}
		breaks := TextBreaks(line, &seg)
		if breaks == nil {
			layout.addLine(line, width)
			continue
		}
		layout.wrapLine(line, wrap, breaks, measureWidth, runeAdvance)
	}
	return layout
}

func (l *TextLayout) addLine(line string, width float32) {
	l.lines = append(l.lines, line)
	l.width = max(l.width, width)
}

// TextBreak is a grapheme boundary. Legal indicates a Unicode line break.
type TextBreak struct {
	ByteOffset, RuneOffset int
	Legal                  bool
}

// TextBreaks returns the boundaries used to wrap a single line, including
// the leading offset. seg is caller-owned scratch. Invalid UTF-8 returns nil.
func TextBreaks(line string, seg *segmenter.Segmenter) []TextBreak {
	return AppendTextBreaks(nil, line, seg)
}

// AppendTextBreaks appends the same boundaries to a caller-owned buffer.
func AppendTextBreaks(dst []TextBreak, line string, seg *segmenter.Segmenter) []TextBreak {
	if seg.InitWithString(line) != nil {
		return nil
	}
	breaks := append(slices.Grow(dst, len(line)/2+1), TextBreak{})
	words, clusters := seg.LineIterator(), seg.GraphemeIterator()
	legal := 0
	for clusters.Next() {
		g := clusters.Grapheme()
		end := g.OffsetInBytes + g.LengthInBytes
		for legal < end && words.Next() {
			part := words.Line()
			legal = part.OffsetInBytes + part.LengthInBytes
		}
		breaks = append(breaks, TextBreak{end, g.Offset + len(g.Text), end == legal})
	}
	return breaks
}

func (l *TextLayout) wrapLine(line string, wrap float32, breaks []TextBreak, width func(string) float32, runeAdvance float32) {
	// Native shaping can change earlier advances when a grapheme is
	// appended. Preserve the first overflowing prefix, even if a later
	// prefix fits again, and reuse exact widths for repeated prefixes.
	var prefixes map[string]float32
	if runeAdvance == 0 {
		prefixes = make(map[string]float32)
	}
	for start, last := 0, len(breaks)-1; start < last; {
		fit, word := start, start
		var fitWidth, wordWidth float32
		offset := breaks[start].ByteOffset
		for end := start + 1; end <= last; end++ {
			var w float32
			if runeAdvance != 0 {
				w = float32(breaks[end].RuneOffset-breaks[start].RuneOffset) * runeAdvance
			} else {
				part := line[offset:breaks[end].ByteOffset]
				var ok bool
				if w, ok = prefixes[part]; !ok {
					w = width(part)
					prefixes[part] = w
				}
			}
			if w > wrap && fit > start {
				break
			}
			fit, fitWidth = end, w
			if breaks[end].Legal {
				word, wordWidth = end, w
			}
		}
		// Use the last Unicode line break that fits, or a whole grapheme
		// when an individual word is wider than the available space.
		if fit < last && word > start {
			fit, fitWidth = word, wordWidth
		}
		l.addLine(line[offset:breaks[fit].ByteOffset], fitWidth)
		start = fit
	}
}
func RegisterFont(data []byte, family string) error {
	registeredFonts = append(registeredFonts, localFont{data, family})
	return nil
}

type localFont struct {
	bytes  []byte
	family string
}

var registeredFonts []localFont

func RegisterFonts(scope *core.Scope) {
	for _, font := range registeredFonts {
		_ = scope.RegisterFont(font.bytes)
	}
}

type Painter struct {
	drawing *core.Drawing
	context *Context
	scale   float32
}

// ReserveOps gives a recurring drawing enough space for its previous frame.
func (p *Painter) ReserveOps(n int) { p.drawing.Ops = slices.Grow(p.drawing.Ops, n) }
func (p *Painter) OpCount() int     { return len(p.drawing.Ops) }

func (p *Painter) Theme() *Theme  { return p.context.Theme() }
func (p *Painter) Now() time.Time { return time.Now() }
func (p *Painter) After(d time.Duration) {
	p.context.surface.requestDraw(d)
}
func (p *Painter) Transform(t Transform, x, y float32, fn func()) {
	p.drawing.Save().Translate(x, y).Scale(t.ScaleX, t.ScaleY).Translate(-x, -y)
	defer p.drawing.Restore()
	fn()
}
func (p *Painter) Scale() float32 { return p.scale }
func (p *Painter) AnimationFrameRate(fps float32) {
	if fps > 0 {
		p.After(time.Duration(float64(time.Second) / float64(fps)))
	}
}
func (p *Painter) AnimationFrame() { p.AnimationFrameRate(60) }
func (p *Painter) Fill(r Rect, color Color, radius float32) {
	p.drawing.SetFillColor(color.native()).BeginPath().RoundRect(r.X, r.Y, r.W, r.H, radius).Fill()
}
func (p *Painter) Stroke(r Rect, color Color, radius, width float32) {
	p.drawing.SetStrokeColor(color.native()).SetLineWidth(width).BeginPath().RoundRect(r.X, r.Y, r.W, r.H, radius).Stroke()
}
func (p *Painter) Line(x0, y0, x1, y1, width float32, c Color) {
	p.drawing.SetStrokeColor(c.native()).SetLineWidth(width).BeginPath().MoveTo(x0, y0).LineTo(x1, y1).Stroke()
}
func (p *Painter) StrokePolyline(points [][2]float32, width float32, c Color) {
	if len(points) < 2 {
		return
	}
	d := p.drawing.SetStrokeColor(c.native()).SetLineWidth(width).BeginPath().MoveTo(points[0][0], points[0][1])
	for _, point := range points[1:] {
		d.LineTo(point[0], point[1])
	}
	d.Stroke()
}
func (p *Painter) Clip(r Rect, radius float32, f func()) {
	p.drawing.Save().BeginPath().RoundRect(r.X, r.Y, r.W, r.H, radius).Clip()
	defer p.drawing.Restore()
	f()
}

// ClipScale clips in screen coordinates and draws in points relative to r.
func (p *Painter) ClipScale(r Rect, scale float32, f func()) {
	p.drawing.Save().BeginPath().Rect(r.X, r.Y, r.W, r.H).Clip().Transform(scale, 0, 0, scale, r.X, r.Y)
	defer p.drawing.Restore()
	f()
}
func (p *Painter) Text(x, y float32, text string, size float32, color Color) {
	p.TextLayout(&TextLayout{
		lines:   strings.Split(hardLineBreaks.Replace(text), "\n"),
		font:    Font{Size: size, Family: p.context.theme.Font}.native(),
		advance: size * 1.25,
	}, x, y, color)
}

// TextFont draws one pre-laid-out run with its top at y.
func (p *Painter) TextFont(x, y float32, text string, font Font, color Color) {
	p.DrawTextRun(x, y, p.PrepareTextRun(text, font), color)
}

// TextRun holds a positioned run's platform font and top-to-baseline offset.
type TextRun struct{ op core.DrawOp }

func (p *Painter) PrepareTextRun(text string, font Font) TextRun {
	native := font.native()
	if native.Size == 0 {
		native.Size = core.DefaultFontSize
	}
	if native.Weight == 0 {
		native.Weight = core.FontWeightNormal
	}
	return TextRun{core.DrawOp{Kind: core.DrawFillText, Text: text, Font: native,
		Y1: p.drawing.TextMetrics(text, native).Ascent, TextAlign: core.TextAlignStart, TextBaseline: core.BaselineTop}}
}

func (p *Painter) DrawTextRun(x, y float32, run TextRun, color Color) {
	// The baseline is already resolved. Drawing needn't replay earlier paths
	// to recover text alignment or measure the run again.
	run.op.X, run.op.Y = x, y
	p.drawing.SetFillColor(color.native())
	p.drawing.Ops = append(p.drawing.Ops, run.op)
}

// TextAscent measures the distance from the top of a run to its baseline.
func (p *Painter) TextAscent(text string, font Font) float32 {
	return p.drawing.TextMetrics(text, font.native()).Ascent
}

// TextFontBaseline draws a run at a baseline the caller already measured.
func (p *Painter) TextFontBaseline(x, y float32, text string, font Font, color Color) {
	p.drawing.SetTextBaseline(core.BaselineAlphabetic).SetFillColor(color.native()).FillText(text, x, y, font.native())
}

func (p *Painter) TextLayout(layout *TextLayout, x, y float32, color Color) {
	d := p.drawing.SetTextBaseline(core.BaselineTop).SetFillColor(color.native())
	for _, line := range layout.lines {
		d.FillText(line, x, y, layout.font)
		y += layout.advance
	}
}
func (p *Painter) Icon(svg *SVG, r Rect, c Color) {
	if svg == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	d := p.drawing
	d.Save().Translate(r.X, r.Y)
	svg.raw.Draw(d, core.Size{Width: core.Points(r.W), Height: core.Points(r.H)}, c.native())
	d.Restore()
}
func (p *Painter) Image(bitmap *Bitmap, r Rect, fit Fit) {
	bw, bh := bitmap.Size()
	if bw == 0 || bh == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	scale := min(r.W/float32(bw), r.H/float32(bh))
	if fit == Cover {
		scale = max(r.W/float32(bw), r.H/float32(bh))
	}
	w, h := float32(bw)*scale, float32(bh)*scale
	p.drawing.Save().BeginPath().Rect(r.X, r.Y, r.W, r.H).Clip().
		DrawImageIn(bitmap.source(), r.X+(r.W-w)/2, r.Y+(r.H-h)/2, w, h).Restore()
}

type ImageOptions struct{ Tint Color }

// OffscreenContext returns the surface scope and repaint callback for retained images.
func (p *Painter) OffscreenContext() (*core.Scope, func()) {
	s := p.context.surface
	return s.scope, s.Invalidate
}

func (p *Painter) ImageSourceRegion(source core.ImageSource, src, dst Rect) {
	d := p.drawing.SetImageSmoothing(false)
	if src.X == 0 && src.Y == 0 && src.W == float32(source.Size.Width) && src.H == float32(source.Size.Height) {
		d.DrawImageIn(source, dst.X, dst.Y, dst.W, dst.H)
	} else {
		d.DrawImageFrom(source, src.X, src.Y, src.W, src.H, dst.X, dst.Y, dst.W, dst.H)
	}
	d.SetImageSmoothing(true)
}

func (p *Painter) ImageRegion(bitmap *Bitmap, src, dst Rect, options ImageOptions) {
	if bitmap == nil || dst.W <= 0 || dst.H <= 0 {
		return
	}
	image := bitmap.source()
	if options.Tint.A > 0 {
		color := options.Tint
		p.drawing.Save().SetAlpha(float32(color.A)/255).
			DrawImageFrom(image, src.X, src.Y, src.W, src.H, dst.X, dst.Y, dst.W, dst.H).Restore()
	} else {
		p.drawing.DrawImageFrom(image, src.X, src.Y, src.W, src.H, dst.X, dst.Y, dst.W, dst.H)
	}
}
func (e Element) Draw(fn func(*Painter, Rect)) Element     { e.draw = fn; return e }
func (e Element) DrawOver(fn func(*Painter, Rect)) Element { e.drawOver = fn; return e }
func (e Element) Cache() Element                           { return e }
func (s *Surface) canvas(get func() Element, over bool) core.Node {
	return core.Canvas{
		Style: core.Style{Position: core.Absolute, Width: core.Pct(100), Height: core.Pct(100)},
		Draw: func(d *core.Drawing, size core.Size) {
			s.paintRevision.Get()
			e := get()
			p := &Painter{d, e.context, s.scope.Env().PixelRatio()}
			fn := e.draw
			if over {
				fn = e.drawOver
			}
			if fn != nil {
				fn(p, Rect{W: float32(size.Width), H: float32(size.Height)})
			}
		},
	}
}
