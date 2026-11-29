package nsview

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

type Point struct{ X, Y float32 }
type Rect struct{ X, Y, W, H float32 }

type Color struct{ R, G, B, A uint8 }

var Transparent Color

func RGBA(r, g, b uint8, opacity float32) Color {
	return Color{r, g, b, uint8(math.Round(float64(255 * max(0, min(opacity, 1)))))}
}
func Hex(hex string) Color {
	value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
	if err != nil {
		panic(fmt.Sprintf("invalid color %q: %v", hex, err))
	}
	return Color{uint8(value >> 16), uint8(value >> 8), uint8(value), 255}
}
func (c Color) Alpha(alpha float32) Color { return RGBA(c.R, c.G, c.B, float32(c.A)/255*alpha) }
func (c Color) Mix(other Color, fraction float32) Color {
	fraction = max(0, min(fraction, 1))
	mix := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(float32(a) + (float32(b)-float32(a))*fraction)))
	}
	return Color{mix(c.R, other.R), mix(c.G, other.G), mix(c.B, other.B), mix(c.A, other.A)}
}
func (c Color) native() core.Color {
	return core.RGBA(uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B), float32(c.A)/255)
}

type Theme struct {
	Dark                                                                       bool
	Background, Surface, SurfaceHover, SurfacePressed, Border, Text, TextMuted Color
	Accent, AccentHover, AccentPressed, AccentText, Danger, Warning, Success   Color
	Selection, Focus, Inverse, InverseText, Scrollbar                          Color
	ScrollbarWidth, Radius, Spacing, FontSize                                  float32
	Font                                                                       string
}

func LightTheme() *Theme {
	return &Theme{
		Background: Hex("#ffffff"), Surface: Hex("#f4f4f5"), SurfaceHover: Hex("#e9e9ec"), SurfacePressed: Hex("#dddde1"),
		Border: Hex("#d9d9de"), Text: Hex("#18181b"), TextMuted: Hex("#71717a"), Accent: Hex("#2563eb"),
		AccentHover: Hex("#1d4ed8"), AccentPressed: Hex("#1e40af"), AccentText: Hex("#ffffff"),
		Danger: Hex("#dc2626"), Warning: Hex("#d97706"), Success: Hex("#16a34a"), Selection: RGBA(37, 99, 235, .25), Focus: RGBA(37, 99, 235, .55),
		Scrollbar: RGBA(0, 0, 0, .32), Radius: 6, Spacing: 4, FontSize: 13,
	}
}
func DarkTheme() *Theme {
	t := LightTheme()
	t.Dark = true
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = Hex("#18181b"), Hex("#27272a"), Hex("#323236"), Hex("#3c3c41")
	t.Border, t.Text, t.TextMuted = Hex("#3f3f46"), Hex("#f4f4f5"), Hex("#a1a1aa")
	t.Danger, t.Warning, t.Success = Hex("#ef4444"), Hex("#f59e0b"), Hex("#22c55e")
	return t
}

type Preferences struct{ ReduceMotion, HighContrast, ReduceTransparency bool }
type Role = core.Role
type Cursor = core.Cursor

const (
	RoleButton        = core.RoleButton
	RoleHeading       = core.RoleHeader
	RoleMenuItemRadio = core.RoleMenuItemRadio
	RoleRadioGroup    = core.RoleRadioGroup
	RoleSlider        = core.RoleAdjustable
	RoleSplitter      = core.RoleGroup
	RoleStatus        = core.RoleStatus
	RoleTab           = core.RoleTab
	RoleTooltip       = core.RoleText
	CursorDefault     = core.CursorDefault
	CursorPointer     = core.CursorPointer
	CursorText        = core.CursorText
	CursorGrab        = core.CursorGrab
	CursorGrabbing    = core.CursorGrabbing
	CursorColResize   = core.CursorColResize
	CursorRowResize   = core.CursorRowResize
	CursorNwseResize  = core.CursorNwseResize
)

type Align uint8

const (
	Start Align = iota
	Center
	End
	Stretch
)

func alignment(a Align) core.Align {
	return [...]core.Align{core.AlignStart, core.AlignCenter, core.AlignEnd, core.AlignStretch}[a]
}

type Orientation bool

const Horizontal Orientation = true

func pt(n float32) core.Length { return core.Pt(core.Points(n)) }
func edges(n ...float32) core.Edges {
	at := func(i int) core.Points { return core.Points(n[i%len(n)]) }
	if len(n) == 3 {
		return core.Edges{Top: at(0), Right: at(1), Bottom: at(2), Left: at(1)}
	}
	return core.Edges{Top: at(0), Right: at(1), Bottom: at(2), Left: at(3)}
}
func (e Element) Width(w float32) Element           { e.style.Width = pt(w); return e }
func (e Element) Height(h float32) Element          { e.style.Height = pt(h); return e }
func (e Element) Size(w, h float32) Element         { return e.Width(w).Height(h) }
func (e Element) MinWidth(w float32) Element        { e.style.MinWidth = pt(w); return e }
func (e Element) MaxWidth(w float32) Element        { e.style.MaxWidth = pt(w); return e }
func (e Element) MaxWidthPercent(w float32) Element { e.style.MaxWidth = core.Pct(w); return e }
func (e Element) MinHeight(h float32) Element       { e.style.MinHeight = pt(h); return e }
func (e Element) FillWidth() Element                { e.style.Width = core.Pct(100); return e }
func (e Element) FillHeight() Element               { e.style.Height = core.Pct(100); return e }
func (e Element) Fill() Element                     { return e.FillWidth().FillHeight() }
func (e Element) Grow(f float32) Element {
	e.style.FlexGrow = f
	if e.style.FlexBasis == (core.Length{}) {
		e.style.FlexBasis = core.Pct(0)
	}
	return e
}
func (e Element) Shrink(f float32) Element { e.style.FlexShrink = f; return e }
func (e Element) Basis(w float32) Element  { e.style.FlexBasis = pt(w); return e }
func (e Element) Row() Element {
	e.style.Direction = core.Row
	if e.style.AlignItems == 0 {
		e.style.AlignItems = core.AlignCenter
	}
	return e
}
func (e Element) Column() Element { e.style.Direction = core.Column; return e }
func (e Element) Wrap() Element   { e.style.Wrap = core.Wrap; return e }
func (e Element) Reverse() Element {
	if e.style.Direction == core.Row {
		e.style.Direction = core.RowReverse
	} else {
		e.style.Direction = core.ColumnReverse
	}
	return e
}
func (e Element) AlignItems(a Align) Element { e.style.AlignItems = alignment(a); return e }
func (e Element) AlignSelf(a Align) Element  { e.style.AlignSelf = alignment(a); return e }
func (e Element) Justify(a Align) Element {
	e.style.JustifyContent = [...]core.Justify{core.JustifyStart, core.JustifyCenter, core.JustifyEnd, core.JustifyStart}[a]
	return e
}
func (e Element) Center() Element       { return e.AlignItems(Center).Justify(Center) }
func (e Element) Gap(n float32) Element { e.style.Gap = core.Points(n); return e }
func (e Element) Grid() Element         { e.style.Display = core.DisplayGrid; return e }
func (e Element) Columns(n int) Element {
	e.style.GridTemplateColumns = core.GridTracks(fmt.Sprintf("repeat(%d, minmax(0, 1fr))", max(1, n)))
	return e
}
func (e Element) Padding(n ...float32) Element  { e.style.Padding = edges(n...); return e }
func (e Element) Margin(n ...float32) Element   { e.style.Margin = edges(n...); return e }
func (e Element) MarginStart(n float32) Element { e.style.Margin.Left = core.Points(n); return e }
func (e Element) Absolute() Element             { e.style.Position = core.Absolute; return e }
func (e Element) Left(n float32) Element        { e.style.Left = pt(n); return e }
func (e Element) Start(n float32) Element       { return e.Left(n) }
func (e Element) Right(n float32) Element       { e.style.Right = pt(n); return e }
func (e Element) Top(n float32) Element         { e.style.Top = pt(n); return e }
func (e Element) Bottom(n float32) Element      { e.style.Bottom = pt(n); return e }
func (e Element) Background(c Color) Element    { e.style.Background = c.native(); return e }
func (e Element) TextColor(c Color) Element     { e.style.Color = c.native(); return e }
func (e Element) Font(f string) Element         { e.style.FontFamily = f; return e }
func (e Element) FontSize(s float32) Element    { e.style.FontSize = core.Points(s); return e }
func (e Element) FontWeight(w int) Element      { e.style.FontWeight = core.FontWeight(w); return e }
func (e Element) Bold() Element                 { return e.FontWeight(700) }
func (e Element) FontFeatures(features ...string) Element {
	for _, feature := range features {
		if feature == "tnum" {
			e.style.FontVariant = core.FontTabularNums
		}
	}
	return e
}
func (e Element) LineHeight(ratio float32) Element {
	return e.FixedLineHeight(ratio * e.context.theme.FontSize)
}
func (e Element) FixedLineHeight(n float32) Element { e.style.LineHeight = core.Points(n); return e }
func (e Element) MaxLines(n int) Element            { e.style.NumberOfLines = n; return e }
func (e Element) SingleLine() Element               { return e.MaxLines(1) }
func (e Element) Lines(minimum, maximum int) Element {
	e.MinHeight(float32(minimum) * e.context.theme.FontSize * 1.3)
	return e.MaxLines(maximum)
}
func (e Element) Opacity(n float32) Element { e.style.Opacity = core.Alpha(n); return e }

// DisabledOpacity overrides the standard dimming when the control is disabled.
func (e Element) DisabledOpacity(n float32) Element {
	e.disabledOpacity = core.Alpha(n)
	return e
}
func (e Element) Clip() Element { e.style.Overflow = core.Hidden; return e }
func (e Element) Radius(r ...float32) Element {
	e.style.CornerRadius = core.Points(r[0])
	if len(r) == 4 {
		e.style.CornerRadii = core.Corners{TopLeft: core.Points(r[0]), TopRight: core.Points(r[1]), BottomRight: core.Points(r[2]), BottomLeft: core.Points(r[3])}
	}
	return e
}
func (e Element) Border(w float32, c Color) Element {
	e.style.BorderWidth = core.Points(w)
	return e.BorderColor(c)
}
func (e Element) BorderWidth(w ...float32) Element { e.style.Borders = edges(w...); return e }
func (e Element) BorderColor(c Color) Element      { e.style.BorderColor = c.native(); return e }
func (e Element) Cursor(c Cursor) Element          { e.style.Cursor = c; return e }
func (e Element) Translate(x, y float32) Element {
	e.style.Transform.TranslateX = core.Points(x)
	e.style.Transform.TranslateY = core.Points(y)
	return e
}
func (e Element) Scale(x, y float32) Element {
	e.style.Transform.ScaleX = x
	e.style.Transform.ScaleY = y
	return e
}

type Transform struct{ ScaleX, ScaleY float32 }

func Scaling(x, y float32) Transform            { return Transform{x, y} }
func (e Element) Transform(t Transform) Element { return e.Scale(t.ScaleX, t.ScaleY) }

type Easing func(float32) float32

func EaseOut(x float32) float32 { v := 1 - x; return 1 - v*v*v }
func EaseIn(x float32) float32  { return x * x * x }

type Animation struct {
	Duration time.Duration
	Ease     Easing
}
type Motion struct {
	X, Y, Opacity float32
	Collapse      bool
}
type ElementTransition struct {
	Duration               time.Duration
	Ease                   Easing
	Position, Size, Colors bool
	Enter, Exit            *Motion
}

type interpolated[T comparable] struct {
	from, target, current T
	start                 time.Time
}

func interpolate[T comparable](e Element, key any, target T, a Animation, mix func(T, T, float32) T) T {
	state := Local(e, key, func() interpolated[T] { return interpolated[T]{from: target, target: target, current: target} })
	if e.context.Preferences().ReduceMotion {
		state.from, state.target, state.current = target, target, target
		return target
	}
	now := e.context.Now()
	if state.target != target {
		state.from, state.target, state.start = state.current, target, now
	}
	if state.current == target {
		return target
	}
	duration := a.Duration
	if duration <= 0 {
		duration = 180 * time.Millisecond
	}
	t := min(1, float32(now.Sub(state.start))/float32(duration))
	if t >= 1 {
		state.current = target
		return target
	}
	if a.Ease != nil {
		t = a.Ease(t)
	} else {
		t = EaseOut(t)
	}
	state.current = mix(state.from, target, t)
	e.context.AnimationFrame()
	return state.current
}
func (e Element) AnimateColor(key any, target Color, a Animation) Color {
	return interpolate(e, key, target, a, Color.Mix)
}
func (e Element) AnimateTo(key any, target float32, a Animation) float32 {
	return interpolate(e, key, target, a, func(x, y, t float32) float32 { return x + (y-x)*t })
}
func (e Element) AnimateWith(key any, v float32, d time.Duration, f Easing) float32 {
	return e.AnimateTo(key, v, Animation{Duration: d, Ease: f})
}
func (e Element) Jump(key any, v float32) float32 {
	state := Local(e, key, func() interpolated[float32] { return interpolated[float32]{} })
	*state = interpolated[float32]{from: v, target: v, current: v}
	return v
}
func (e Element) Transition(t ElementTransition) Element {
	if t.Colors {
		e.style.Transition = core.Transition{Duration: t.Duration, Properties: core.TransitionBackground | core.TransitionBorder}
	}
	e.transition = &t
	return e
}
