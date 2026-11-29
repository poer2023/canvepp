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
	Key                func(int) any
	Label              func(int) string
	Header             func(int) bool
	Selected           *int
	KeepOffset         bool
	EstimatedRowHeight float32
	index              int
	align              Align
	position           core.ListPosition
	positionKey        any
	hasPosition        bool
}

func (s *ListState) ScrollTo(index int, align Align) {
	s.index, s.align = index, align
	s.hasPosition, s.positionKey = false, nil
	if e := s.element; e != nil {
		e.state.ref.ScrollToIndexAt(index, float32(align)/2, 0, false)
	}
}

func (s *ListState) initialPosition(count int) (index int, align Align, offset core.Points) {
	if !s.KeepOffset || !s.hasPosition {
		return s.index, s.align, 0
	}
	index = min(s.position.Index, max(0, count-1))
	if s.positionKey != nil && s.Key != nil && count > 0 && s.Key(index) != s.positionKey {
		for i := 0; i < count; i++ {
			if s.Key(i) == s.positionKey {
				index = i
				break
			}
		}
	}
	return index, Start, s.position.Offset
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
	return core.Point{}
}

func (e Element) scrolled(ev core.ScrollEvent) {
	if ev.Stale {
		return
	}
	if s := e.listState; s != nil {
		// Keep a scroll request through a grid's column recalculation, then
		// let the current viewport own the position again.
		s.index, s.align = 0, Start
	}
	if s := e.listState; s != nil && s.KeepOffset {
		if p, ok := e.state.ref.ListPosition(); ok && p.Index >= 0 && p.Index < e.listCount {
			// A pixel offset drifts when previously measured rows are estimated
			// again. Restore the same row and displacement inside it.
			s.position, s.hasPosition, s.positionKey = p, true, nil
			if s.Key != nil {
				s.positionKey = s.Key(p.Index)
			}
		}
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
	estimate := first.cellHeight
	if estimate <= 0 {
		estimate = first.listState.EstimatedRowHeight
	}
	if estimate <= 0 {
		estimate = 42
	}
	index, align, offset := first.listState.initialPosition(first.listCount)
	restore := align != Start || offset != 0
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
			if restore && bounds.Size.Height > 0 {
				restore = false
				first.state.ref.ScrollToIndexAt(index, float32(align)/2, -offset, false)
			}
		},
		ContentOffset:      first.scrollOffset(),
		InitialScrollIndex: index,
		OnScroll:           func(ev core.ScrollEvent) { get().scrolled(ev) },
		Row: func(scope *core.Scope, row core.ListRow) core.Node {
			memo := core.NewMemo(scope, func() Element {
				list := get()
				i := row.Index()
				c := list.context
				old, key, children, deferred := *c.parent, c.key, list.children, c.InListRow()
				var itemKey any = i
				if f := list.listState.Key; f != nil && i >= 0 && i < list.listCount {
					itemKey = f(i)
				}
				*c.parent, c.key, *c.deferred = list, fmt.Sprintf("row:%v", itemKey), true
				defer func() { *c.parent, c.key, list.children, *c.deferred = old, key, children, deferred }()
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
	e.anchorAlign = core.AlignCenter
	if at == AnchorBottomEnd || at == AnchorTopEnd || self == AnchorTopEnd || self == AnchorBottomEnd {
		e.anchorAlign = core.AlignEnd
	}
	return e
}

func Overlay(c *Context, fn func()) {
	if c.InListRow() {
		// NSGo hoists a row's overlay while giving it the same lifetime as the row.
		fn()
		return
	}
	c.Root().Children(fn)
}

func PopoverBase(c *Context, anchor Element, open *bool, fn func(Element)) Element {
	return PopoverWithCancel(c, anchor, open, nil, fn)
}

// PopoverWithCancel lets an anchored command return Esc focus to its editor.
func PopoverWithCancel(c *Context, anchor Element, open *bool, cancel func(), fn func(Element)) Element {
	if !*open {
		return nil
	}
	var panel Element
	Overlay(c, func() {
		panel = makeElement(c, kindOverlay).Key(anchor.path+"-popover").AttachTo(anchor, AnchorBottom, AnchorTop)
		panel.anchorAlign = core.AlignStart
		panel.dismiss = func() { *open = false }
		panel.cancel = cancel
		panel.Children(func() { fn(panel) })
	})
	return panel
}

func DialogBase(c *Context, open *bool, onDismiss func(), fn func(backdrop, panel Element)) Element {
	if !*open {
		return nil
	}
	var panel Element
	Overlay(c, func() {
		dialog := makeElement(c, kindDialog).Key("dialog").Fill().Center()
		dialog.dismiss = func() {
			*open = false
			if onDismiss != nil {
				onDismiss()
			}
		}
		dialog.Children(func() {
			back := Box(c.Key("backdrop")).Absolute().Left(0).Top(0).Fill().OnClick(dialog.dismiss)
			panel = Box(c.Key("panel")).OnClick(func() {})
			panel.Children(func() { fn(back, panel) })
		})
		dialog.Label(panel.label)
	})
	return panel
}

func (s *Surface) overlay(get func() Element, layout func(core.Bounds), children []core.Node) core.Node {
	first := get()
	var anchor *core.Ref
	placement := core.PlaceBottom
	var offset core.Points
	if first.anchor != nil {
		anchor = &first.anchor.state.ref
		margin := first.style.Margin
		switch first.anchorSide {
		case AnchorTop, AnchorTopEnd:
			placement, offset = core.PlaceTop, margin.Bottom
		case AnchorLeft:
			placement, offset = core.PlaceLeft, margin.Right
		case AnchorRight:
			placement, offset = core.PlaceRight, margin.Left
		default:
			offset = margin.Top
		}
	}
	dismiss := func() {
		if fn := get().dismiss; fn != nil {
			fn()
			s.Invalidate()
		}
	}
	var role core.Role
	var label string
	if first.kind == kindOverlay {
		role, label = first.role, first.label
	}
	node := core.Overlay{
		Anchor: anchor, Placement: placement, Align: first.anchorAlign, Offset: offset, Margin: 4, Children: children,
		Role: role, Label: label, PointerEvents: first.pointerEvents(),
		StyleFunc: func() core.Style {
			style := get().nativeStyle()
			if anchor != nil {
				style.Margin = core.Edges{}
			}
			return style
		},
		Ref:        &first.state.ref,
		OnPosition: func(pos core.OverlayPosition) { layout(pos.Bounds) },
	}
	if first.dismiss != nil {
		node.OnPressOutside = func(core.Point) { dismiss() }
		node.OnCancel = func() {
			dismiss()
			if cancel := get().cancel; cancel != nil {
				cancel()
			} else if anchor != nil {
				anchor.Focus()
			}
		}
	}
	return node
}

type SelectParts[T comparable] struct {
	Trigger Element
	context *Context
	value   *T
	state   *selectState[T]
}

type selectState[T comparable] struct {
	open      bool
	highlight int
	options   []T
}

func SelectBase[T comparable](c *Context, value *T) SelectParts[T] {
	trigger := ButtonBase(c).Role(core.RoleCombobox)
	if next, ok := trigger.state.pending.(T); ok {
		*value = next
	}
	state := Local(trigger, "select", func() selectState[T] { return selectState[T]{highlight: -1} })
	s := SelectParts[T]{Trigger: trigger, context: c, value: value, state: state}
	trigger.Expanded(state.open).HandleInput(s.key)
	trigger.OnClick(func() { s.setOpen(!state.open) })
	return s
}

func (s SelectParts[T]) setOpen(open bool) {
	s.state.open, s.state.highlight = open, -1
}

func (s SelectParts[T]) choose(value T) {
	if *s.value != value {
		s.Trigger.state.changed, s.Trigger.state.pending = true, value
	}
	s.setOpen(false)
	s.Trigger.Focus()
}

func (s SelectParts[T]) key(event InputEvent) bool {
	if event.Kind != InputKeyDown || event.Mods != 0 {
		return false
	}
	state := s.state
	if !state.open {
		if event.Key == KeyDown || event.Key == KeyUp {
			s.setOpen(true)
			return true
		}
		return false
	}
	last := len(state.options) - 1
	switch event.Key {
	case KeyDown:
		state.highlight = min(last, state.highlight+1)
	case KeyUp:
		state.highlight = max(0, state.highlight-1)
	case KeyHome:
		state.highlight = 0
	case KeyEnd:
		state.highlight = last
	case KeyEnter, KeySpace:
		if state.highlight >= 0 && state.highlight <= last {
			s.choose(state.options[state.highlight])
		}
	case KeyEscape:
		s.setOpen(false)
	default:
		return false
	}
	return true
}

func (s SelectParts[T]) Popup(fn func(Element)) {
	PopoverBase(s.context, s.Trigger, &s.state.open, func(panel Element) {
		s.state.options = s.state.options[:0]
		panel.MinWidth(s.Trigger.Bounds().W)
		fn(panel)
	})
}

func (s SelectParts[T]) Item(value T) Element {
	i := len(s.state.options)
	s.state.options = append(s.state.options, value)
	if s.state.highlight < 0 && *s.value == value {
		s.state.highlight = i
	}
	item := ButtonBase(s.context).Role(core.RoleOption).OnClick(func() { s.choose(value) })
	item.highlighted = i == s.state.highlight
	return item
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
