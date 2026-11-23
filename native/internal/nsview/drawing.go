package nsview

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"time"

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
}
type Span struct {
	Text   string
	Size   float32
	Weight int
}
type TextLayout struct {
	text string
	font Font
	wrap float32
}

func ShapeText(text string, font Font, wrap float32) *TextLayout {
	return &TextLayout{text, font, wrap}
}
func (l *TextLayout) Size() (float32, float32) {
	lines := strings.Split(l.text, "\n")
	var width float32
	var count int
	for _, line := range lines {
		w := float32(0)
		for _, r := range line {
			if r >= 0x2e80 {
				w += l.font.Size
			} else {
				w += l.font.Size * .56
			}
		}
		if l.wrap > 0 && w > l.wrap {
			count += int(w/l.wrap) + 1
			w = l.wrap
		} else {
			count++
		}
		width = max(width, w)
	}
	return width, float32(count) * l.font.Size * 1.25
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
func (p *Painter) Text(x, y float32, text string, size float32, color Color) {
	p.TextLayout(ShapeText(text, Font{Size: size, Family: p.context.theme.Font}, 0), x, y, color)
}
func (p *Painter) TextLayout(layout *TextLayout, x, y float32, color Color) {
	font := core.Font{Family: layout.font.Family, Size: core.Points(layout.font.Size), Weight: core.FontWeight(layout.font.Weight)}
	d := p.drawing.SetTextBaseline(core.BaselineTop).SetFillColor(color.native())
	for _, line := range strings.Split(layout.text, "\n") {
		d.FillText(line, x, y, font)
		y += layout.font.Size * 1.25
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
