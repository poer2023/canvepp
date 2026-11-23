package nsview

import (
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

type ScrollState struct {
	Handle
	X, Y, MaxX, MaxY float32
}

func (s *ScrollState) ScrollTo(x, y float32, a Animation) {
	s.X, s.Y = x, y
	if e := s.element; e != nil {
		e.state.ref.ScrollTo(core.Point{X: core.Points(x), Y: core.Points(y)}, a.Duration > 0)
	}
}

func (s *ScrollState) Scrolling() bool { return s.Valid() && s.element.Pressed() }

type ListState struct {
	Handle
	Key        func(int) any
	Label      func(int) string
	Header     func(int) bool
	Selected   *int
	KeepOffset bool
	index      int
	offset     core.Point
}

func (s *ListState) ScrollTo(index int, align Align) {
	s.index = index
	s.offset = core.Point{}
	if e := s.element; e != nil {
		e.state.ref.ScrollToIndexAt(index, float32(align)/2, 0, false)
	}
}

func (s *ListState) ScrollToEnd() {
	if e := s.element; e != nil {
		e.state.ref.ScrollToEnd(false)
	}
}

type GridState = ListState

func Scroll(c *Context) Element { return makeElement(c, kindScroll) }
func (e Element) TrackScroll(s *ScrollState) Element {
	e.scrollState = s
	s.element = e
	return e
}

type scrollbarLook struct {
	width, edge float32
	idle        time.Duration
}

func (e Element) ThinScrollbar(width, edge float32, idle time.Duration) Element {
	e.scrollbar = &scrollbarLook{width, edge, idle}
	return e
}

func (e Element) scrollbarMaker(get func() Element) core.ScrollbarMaker {
	look := e.scrollbar
	if look == nil {
		return nil
	}
	inset := core.Points((look.edge - look.width) / 2)
	thumb := func() core.Style {
		return core.Style{Background: get().context.Theme().Scrollbar.native()}
	}
	return &base.ScrollbarTheme{
		Mode:           base.ScrollbarHover,
		Motion:         base.ScrollbarMotion{Idle: float64(look.idle.Milliseconds()), Enter: 90, Exit: 115},
		MinThumbLength: 26,
		Vertical: &base.ScrollbarLook{
			Style: core.Style{Position: core.Absolute, Right: core.Pt(0), Top: core.Pt(0), Bottom: core.Pt(0),
				Width: core.Pt(core.Points(look.edge)), Padding: core.Edges{Left: inset, Right: inset}},
			ThumbStyle: core.Style{CornerRadius: core.Points(look.width / 2)}, ThumbStyleFunc: thumb,
		},
		Horizontal: &base.ScrollbarLook{
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
				Height: core.Pt(core.Points(look.edge)), Padding: core.Edges{Top: inset, Bottom: inset}},
			ThumbStyle: core.Style{CornerRadius: core.Points(look.width / 2)}, ThumbStyleFunc: thumb,
		},
	}
}

func (e Element) scrollOffset() core.Point {
	if s := e.scrollState; s != nil {
		return core.Point{X: core.Points(s.X), Y: core.Points(s.Y)}
	}
	if s := e.listState; s != nil && s.KeepOffset {
		return s.offset
	}
	return core.Point{}
}

func (e Element) scrolled(ev core.ScrollEvent) {
	if ev.Stale {
		return
	}
	if s := e.listState; s != nil && s.KeepOffset {
		s.offset = ev.Offset
	}
	if s := e.scrollState; s != nil {
		x, y := float32(ev.Offset.X), float32(ev.Offset.Y)
		w := max(0, float32(ev.ContentSize.Width-ev.Size.Width))
		h := max(0, float32(ev.ContentSize.Height-ev.Size.Height))
		if s.X != x || s.Y != y || s.MaxX != w || s.MaxY != h {
			s.X, s.Y, s.MaxX, s.MaxY = x, y, w, h
			e.context.surface.Invalidate()
		}
	}
}

func List(c *Context, s *ListState, count int, row func(int)) Element {
	e := makeElement(c, kindList)
	e.listState, e.listCount, e.listRow = s, count, row
	e.Bind(&s.Handle)
	return e
}

func GridView(c *Context, s *GridState, count int, w, h float32, item func(int)) Element {
	e := List(c, s, count, item)
	e.cellWidth, e.cellHeight = w, h
	return e
}

func (s *Surface) nativeList(get func() Element, layout func(core.Bounds)) core.Node {
	first := get()
	if first.cellWidth <= 0 {
		return s.listNode(get, layout, 1)
	}
	columns := core.NewMemo(s.scope, func() int {
		e := get()
		w := e.Bounds().W - float32(e.style.Padding.Left+e.style.Padding.Right)
		gap := float32(e.style.Gap)
		return max(1, int((w+gap)/(e.cellWidth+gap)))
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		count := columns.Get()
		return core.Untracked(cx, func() core.Node { return s.listNode(get, layout, count) })
	})
}

func (s *Surface) listNode(get func() Element, layout func(core.Bounds), columns int) core.Node {
	first := get()
	offset := first.scrollOffset()
	estimate := first.cellHeight
	if estimate <= 0 {
		estimate = 42
	}
	return core.List{
		Count: func() int { return get().listCount },
		Key: func(i int) any {
			if key := get().listState.Key; key != nil {
				return key(i)
			}
			return i
		},
		NumColumns: columns, EstimatedSize: core.Points(estimate),
		Gap: first.style.Gap, ColumnGap: first.style.Gap,
		StyleFunc: func() core.Style { return get().nativeStyle() },
		Ref:       &first.state.ref, Bar: first.scrollbarMaker(get), TestID: first.label,
		OnLayout: func(bounds core.Bounds) {
			layout(bounds)
			if offset != (core.Point{}) && bounds.Size.Height > 0 {
				first.state.ref.ScrollTo(offset, false)
				offset = core.Point{}
			}
		},
		InitialScrollIndex: first.listState.index,
		OnScroll:           func(ev core.ScrollEvent) { get().scrolled(ev) },
		Row: func(scope *core.Scope, row core.ListRow) core.Node {
			memo := core.NewMemo(scope, func() Element {
				list := get()
				i := row.Index()
				c := list.context
				old, key, children, deferred := *c.parent, c.key, list.children, c.deferred
				var itemKey any = i
				if f := list.listState.Key; f != nil && i >= 0 && i < list.listCount {
					itemKey = f(i)
				}
				*c.parent, c.key, c.deferred = list, fmt.Sprintf("row:%v", itemKey), true
				defer func() { *c.parent, c.key, list.children, c.deferred = old, key, children, deferred }()
				host := Box(c).FillWidth()
				if list.cellHeight > 0 {
					host.Height(list.cellHeight)
				}
				host.Children(func() {
					if i >= 0 && i < list.listCount {
						list.listRow(i)
					}
				})
				return host
			})
			node := s.nativeNode(memo.Get)
			rowPath := memo.Get().path
			scope.Cleanup(func() {
				for path := range s.states {
					if path == rowPath || strings.HasPrefix(path, rowPath+"/") {
						delete(s.states, path)
					}
				}
			})
			return node
		},
	}
}

type Anchor uint8

const (
	AnchorTop Anchor = iota
	AnchorBottom
	AnchorRight
	AnchorLeft
	AnchorTopEnd
	AnchorBottomEnd
)

func (e Element) AttachTo(anchor Element, at, self Anchor) Element {
	e.anchor, e.anchorSide = anchor, at
	e.endAlign = at == AnchorBottomEnd || at == AnchorTopEnd || self == AnchorTopEnd || self == AnchorBottomEnd
	return e
}

func Overlay(c *Context, fn func()) { c.Root().Children(fn) }

func PopoverBase(c *Context, anchor Element, open *bool, fn func(Element)) Element {
	if !*open {
		return nil
	}
	var panel Element
	Overlay(c, func() {
		panel = makeElement(c, kindOverlay).Key(anchor.path+"-popover").AttachTo(anchor, AnchorBottom, AnchorTop)
		panel.dismiss = func() { *open = false }
		panel.Children(func() { fn(panel) })
	})
	return panel
}

func DialogBase(c *Context, open *bool, fn func(backdrop, panel Element)) Element {
	if !*open {
		return nil
	}
	var panel Element
	Overlay(c, func() {
		back := makeElement(c, kindOverlay).Key("dialog").Fill().Center()
		back.dismiss = func() { *open = false }
		back.Children(func() {
			panel = Box(c)
			panel.Children(func() { fn(back, panel) })
		})
	})
	return panel
}

func (s *Surface) overlay(get func() Element, layout func(core.Bounds), children []core.Node) core.Node {
	first := get()
	var anchor *core.Ref
	placement := core.PlaceBottom
	align := core.AlignStart
	if first.anchor != nil {
		anchor = &first.anchor.state.ref
		switch first.anchorSide {
		case AnchorTop, AnchorTopEnd:
			placement = core.PlaceTop
		case AnchorLeft:
			placement = core.PlaceLeft
		case AnchorRight:
			placement = core.PlaceRight
		}
	}
	if first.endAlign {
		align = core.AlignEnd
	}
	dismiss := func() {
		if fn := get().dismiss; fn != nil {
			fn()
			s.Invalidate()
		}
	}
	return core.Overlay{
		Anchor: anchor, Placement: placement, Align: align, Margin: 4, Children: children,
		StyleFunc: func() core.Style { return get().nativeStyle() }, Ref: &first.state.ref,
		OnPosition: func(pos core.OverlayPosition) { layout(pos.Bounds) },
		OnCancel:   dismiss, OnPressOutside: func(core.Point) { dismiss() },
	}
}

type SelectParts[T comparable] struct {
	Trigger Element
	context *Context
	value   *T
	open    *bool
}

func SelectBase[T comparable](c *Context, value *T) SelectParts[T] {
	trigger := ButtonBase(c)
	if next, ok := trigger.state.pending.(T); ok {
		*value = next
	}
	open := Local(trigger, "open", func() bool { return false })
	trigger.OnClick(func() { *open = !*open })
	return SelectParts[T]{Trigger: trigger, context: c, value: value, open: open}
}

func (s SelectParts[T]) Popup(fn func(Element)) { PopoverBase(s.context, s.Trigger, s.open, fn) }
func (s SelectParts[T]) Item(value T) Element {
	return ButtonBase(s.context).OnClick(func() { s.Trigger.state.changed, s.Trigger.state.pending = true, value; *s.open = false })
}

func Drop[T any](e Element) (T, bool) {
	e.dropTarget = true
	value, ok := e.state.localDrop.(T)
	return value, ok
}

func DragOver[T any](e Element) (T, bool) {
	value, ok := e.context.surface.dragData.(T)
	bounds, mounted := e.state.ref.Bounds()
	return value, ok && mounted && bounds.Contains(e.context.surface.dragAt)
}
func TitleBar(c *Context) Element { return Row(c).DragWindow() }

type Material struct{ Blur float32 }

func (e Element) Material(m Material) Element {
	e.style.BackdropFilters = []core.Filter{core.Blur(core.Points(m.Blur))}
	return e
}
