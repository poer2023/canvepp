// Package nsview maps Canvepp's frame-based view declarations onto keyed
// NSGo nodes. The application owns editor and form state; NSGo owns layout,
// native controls, drawing, and accessibility.
package nsview

import (
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

type View func(*Context)

type frameState struct {
	press                 core.Point
	spaceDown, middleDown bool
	pinchScale            float32
	keyboardFocused       bool
	fileDrag              bool
	deferred              bool
	id                    uint64
	ref                   core.Ref
	bounds                Rect
	hovered               bool
	pressed               bool
	focused               bool
	pointer               Point
	locals                map[any]any
	pending               any
	changed               bool
	submit                bool
	dropped               []string
	localDrop             any
	seen                  uint64
	entrance              *paneEntrance
	panes                 *paneChildren
}

// Surface retains native views by identity across edits and input events.
type Surface struct {
	dragAt         core.Point
	layoutQueued   bool
	scope          *core.Scope
	view           View
	revision       *core.Signal[uint64]
	paintRevision  *core.Signal[uint64]
	states         map[string]*frameState
	root           Element
	frame          uint64
	nextID         uint64
	wait           time.Duration
	timer          func() bool
	drawTimer      func() bool
	drawAt         time.Time
	shortcuts      map[string]func()
	key            string
	activeTextKeys *core.Signal[*textBinding]
	onDrop         func([]string)
	dragData       any
}

func NewSurface(scope *core.Scope, view View, onDrop func([]string)) *Surface {
	return &Surface{
		scope: scope, view: view, onDrop: onDrop, revision: core.NewSignal(scope, uint64(0)),
		paintRevision: core.NewSignal(scope, uint64(0)),
		states:        map[string]*frameState{},
	}
}

func (s *Surface) Invalidate() {
	s.revision.Update(func(n uint64) uint64 { return n + 1 })
}

func (s *Surface) requestDraw(after time.Duration) {
	at := s.scope.Now().Add(after)
	if s.drawTimer != nil {
		if !at.Before(s.drawAt) {
			return
		}
		s.drawTimer()
	}
	s.drawAt = at
	s.drawTimer = s.scope.AfterFunc(after, func() {
		s.drawTimer = nil
		s.paintRevision.Update(func(n uint64) uint64 { return n + 1 })
	})
}

func (s *Surface) Update(fn func()) {
	s.scope.Post(func() { fn(); s.Invalidate() })
}

func (s *Surface) build() Element {
	s.revision.Get()
	s.frame++
	s.wait = -1
	theme := LightTheme()
	if s.scope.Dark() {
		theme = DarkTheme()
	}
	c := &Context{surface: s, theme: theme, now: s.scope.Now(), parent: new(Element), deferred: new(bool)}
	s.shortcuts = make(map[string]func())
	root := makeElement(c, kindView)
	c.root, *c.parent, s.root = root, root, root
	root.Fill()
	s.view(c)
	s.transitionChildren(root, c.Now(), c.Preferences().ReduceMotion)
	s.key = ""
	for key, state := range s.states {
		if state.deferred {
			continue
		}
		if state.seen != s.frame {
			delete(s.states, key)
		} else {
			state.changed, state.submit, state.dropped, state.pending, state.localDrop = false, false, nil, nil, nil
		}
	}
	if s.timer != nil {
		s.timer()
		s.timer = nil
	}
	if s.wait >= 0 {
		s.timer = s.scope.AfterFunc(s.wait, s.Invalidate)
	}
	return root
}

func (s *Surface) Node() core.Node {
	s.scope.OnBackPress(func() bool {
		s.shortcut("escape")
		return true
	})
	for _, key := range []string{"mod+,", "mod+shift+space"} {
		s.scope.OnKey(key, func() { s.shortcut(key) })
	}
	s.activeTextKeys = core.NewSignal(s.scope, (*textBinding)(nil))
	s.scope.Effect(func() {
		active := s.activeTextKeys.Get()
		if active == nil {
			return
		}
		for _, key := range active.keys {
			s.scope.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways}, func() {
				input := active.get()
				e := coreKey(key)
				e.value = *input.input
				if fn := input.textKey; fn != nil && fn(e) {
					s.Invalidate()
				}
			})
		}
	})
	frame := core.NewMemo(s.scope, s.build)
	return s.nativeNode(frame.Get)
}

func (s *Surface) shortcut(key string) {
	s.key = key
	if fn := s.shortcuts[key]; fn != nil {
		fn()
	}
	s.Invalidate()
}

type Context struct {
	surface           *Surface
	root              Element
	parent            *Element
	theme             *Theme
	now               time.Time
	key               any
	deferred          *bool
	controlBackground core.Color
}

func (c *Context) Key(key any) *Context {
	copy := *c
	copy.key = key
	return &copy
}

// WithControlBackground supplies a solid fill for controls that otherwise
// leave their surface transparent, including rows declared by a native list.
func (c *Context) WithControlBackground(color Color) *Context {
	copy := *c
	copy.controlBackground = color.native()
	return &copy
}

func (c *Context) Root() Element { return c.root }

// WriteClipboard replaces the desktop clipboard with text from this surface.
func (c *Context) WriteClipboard(text string) { c.surface.scope.SetClipboard(text) }

func (c *Context) Theme() *Theme     { return c.theme }
func (c *Context) SetTheme(t *Theme) { *c.theme = *t }
func (c *Context) InListRow() bool   { return *c.deferred }

// Invalidate schedules a new frame for this surface.
func (c *Context) Invalidate() { c.surface.Invalidate() }

func (c *Context) InvalidateAfterLayout(needed func() bool) {
	c.surface.scope.Post(func() {
		if needed() {
			c.surface.Invalidate()
		}
	})
}
func (c *Context) Size() (float32, float32) {
	size := c.surface.scope.Env().Window()
	return float32(size.Width), float32(size.Height)
}
func (c *Context) PixelRatio() float32 { return c.surface.scope.Env().PixelRatio() }

type TitleBarInsets struct{ Height, Left, Right float32 }

func (c *Context) TitleBar() TitleBarInsets {
	bar := c.surface.scope.Env().TitleBar()
	left := float32(bar.Left)
	if runtime.GOOS == "darwin" {
		// The SDK reserves eight extra points after the traffic lights.
		left = max(0, left-8)
	}
	return TitleBarInsets{float32(bar.Top), left, float32(bar.Right)}
}

func (c *Context) Vibrancy() bool {
	return c.surface.scope.Env().WindowMaterial() != core.WindowMaterialNone
}
func (c *Context) Now() time.Time { return c.now }
func (c *Context) Preferences() Preferences {
	env := c.surface.scope.Env()
	return Preferences{ReduceMotion: env.ReduceMotion(), HighContrast: env.IncreaseContrast()}
}

func (c *Context) After(delay time.Duration) {
	delay = max(delay, time.Millisecond)
	s := c.surface
	if s.wait < 0 || delay < s.wait {
		s.wait = delay
	}
}

func (c *Context) AnimationFrame() { c.After(time.Second / 60) }

func (c *Context) MeasureText(w float32, spans ...Span) (float32, float32) {
	if len(spans) == 1 && w > 0 {
		span := spans[0]
		return c.ShapeText(span.Text, Font{Size: span.Size, Weight: span.Weight, Family: c.theme.Font}, w).Size()
	}
	var x, height float32
	for _, span := range spans {
		metrics := c.surface.scope.MeasureText(span.Text, core.Font{Size: core.Points(span.Size), Family: c.theme.Font, Weight: core.FontWeight(span.Weight)})
		x += float32(metrics.Width)
		height = max(height, float32(metrics.LineHeight))
	}
	if w > 0 && x > w {
		lines := int(x/w) + 1
		return w, height * float32(lines)
	}
	return x, height
}

func (c *Context) OnShortcut(mods Modifiers, key Key, fn func()) {
	c.surface.shortcuts[shortcutName(mods, key)] = fn
}

func (c *Context) Shortcut(mods Modifiers, key Key) bool {
	return c.surface.key == shortcutName(mods, key)
}

type Element = *element

type nodeKind string

const (
	kindView    nodeKind = "view"
	kindButton  nodeKind = "button"
	kindText    nodeKind = "text"
	kindInput   nodeKind = "input"
	kindImage   nodeKind = "image"
	kindIcon    nodeKind = "icon"
	kindScroll  nodeKind = "scroll"
	kindList    nodeKind = "list"
	kindOverlay nodeKind = "overlay"
	kindDialog  nodeKind = "dialog"
	kindNative  nodeKind = "native"
)

type element struct {
	textKeys                                                           []string
	dropTarget, acceptsFiles                                           bool
	nativeComponent                                                    *core.Native
	context                                                            *Context
	kind                                                               nodeKind
	key                                                                any
	shader                                                             *shaderFill
	path                                                               string
	state                                                              *frameState
	parent                                                             Element
	style                                                              core.Style
	disabledOpacity                                                    core.Opacity
	transition                                                         *ElementTransition
	children                                                           []Element
	label, description, text, placeholder, accessibilityText           string
	role                                                               Role
	level                                                              int
	focus, autofocus, disabled, hidden, dragWindow, noInput, passInput bool
	horizontalFocus, highlighted                                       bool
	leaving                                                            bool
	selected, expanded, masked, multiline, selectable                  bool
	input                                                              *string
	toggle                                                             *bool
	icon                                                               *SVG
	image                                                              *Bitmap
	fit                                                                Fit
	onClick, onChange, onSubmit                                        func()
	handleInput                                                        func(InputEvent) bool
	onKeyDown                                                          func(core.KeyEvent) bool
	onBlur                                                             func()
	textKey                                                            func(TextKey) bool
	textSink                                                           *TextSinkCallbacks
	onFileDrop                                                         func([]string)
	dataDrop                                                           func(ExternalDrop)
	draw, drawOver                                                     func(*Painter, Rect)
	scrollState                                                        *ScrollState
	listState                                                          *ListState
	listCount                                                          int
	listRow                                                            func(int)
	cellWidth, cellHeight                                              float32
	scrollbar                                                          *scrollbarLook
	anchor                                                             Element
	anchorSide                                                         Anchor
	anchorAlign                                                        core.Align
	dismiss, cancel                                                    func()
	menu                                                               func(*Menu)
	contextMenu                                                        func(*Menu)
	drag                                                               any
	tip, invalid                                                       string
}

func makeElement(c *Context, kind nodeKind) Element {
	e := &element{context: c, kind: kind, style: core.Style{FlexShrink: 1}}
	identity := c.key
	if parent := *c.parent; parent != nil {
		e.parent = parent
		if identity == nil {
			identity = len(parent.children)
		}
		parent.children = append(parent.children, e)
	}
	e.Key(identity)
	return e
}

func (e Element) Key(key any) Element {
	e.key = key
	parent := ""
	if ancestor := *e.context.parent; ancestor != nil {
		parent = ancestor.path
	}
	format := "%T:%v"
	if reflect.ValueOf(key).Kind() == reflect.Pointer {
		format = "%T:%p"
	}
	e.path = parent + "/" + string(e.kind) + ":" + strconv.Quote(fmt.Sprintf(format, key, key))
	s := e.context.surface
	e.state = s.states[e.path]
	if e.state == nil {
		s.nextID++
		e.state = &frameState{id: s.nextID, deferred: e.context.InListRow()}
		s.states[e.path] = e.state
	}
	e.state.seen = s.frame
	return e
}

func (e Element) Children(fn func()) Element {
	c, previous, key := e.context, *e.context.parent, e.context.key
	*c.parent, c.key = e, nil
	defer func() { *c.parent, c.key = previous, key }()
	fn()
	return e
}

// Child returns the direct child declared with the given string key.
func (e Element) Child(key string) Element {
	for _, child := range e.children {
		if child.key == key {
			return child
		}
	}
	return nil
}

func Local[T any](e Element, key any, initial func() T) *T {
	if e.state.locals == nil {
		e.state.locals = make(map[any]any)
	}
	if v, ok := e.state.locals[key].(*T); ok {
		return v
	}
	v := initial()
	e.state.locals[key] = &v
	return &v
}

type Handle struct {
	element Element
	focus   bool
}

func (h *Handle) Focus() {
	if h.element == nil {
		h.focus = true
		return
	}
	e := h.element
	if _, mounted := e.state.ref.Frame(); mounted {
		e.state.ref.Focus()
	} else if e.state.seen == e.context.surface.frame {
		e.AutoFocus()
	} else {
		h.focus = true
	}
}

// FocusAfterUpdate waits for the current change in the view tree, such
// as dismissal of a modal, before requesting focus.
func (h *Handle) FocusAfterUpdate() {
	if h.element == nil {
		h.focus = true
		return
	}
	scope := h.element.context.surface.scope
	scope.Post(func() {
		scope.AfterFunc(time.Millisecond, h.Focus)
	})
}

func (h Handle) Bounds(*Context) Rect {
	if h.element == nil {
		return Rect{}
	}
	return h.element.Bounds()
}

func (h Handle) Valid() bool             { return h.element != nil }
func (h Handle) Focused(c *Context) bool { return h.Valid() && h.element.Focused() }
func (h *Handle) OnShortcut(c *Context, mods Modifiers, key Key, fn func()) {
	c.OnShortcut(mods, key, func() {
		if h.Valid() && h.element.Focused() {
			fn()
		}
	})
}

func (e Element) Bind(h *Handle) Element {
	h.element = e
	if h.focus {
		e.AutoFocus()
		h.focus = false
	}
	return e
}

func (e Element) Bounds() Rect {
	if e == nil {
		return Rect{}
	}
	if b, ok := e.state.ref.Bounds(); ok {
		return Rect{float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)}
	}
	return e.state.bounds
}
func (e Element) ID() uint64 {
	if e == nil {
		return 0
	}
	return e.state.id
}
func (e Element) Valid() bool { return e != nil }
func (e Element) Mounted() bool {
	if e == nil {
		return false
	}
	_, mounted := e.state.ref.Bounds()
	return mounted
}
func (e Element) LocalToWindow(x, y float32) (float32, float32) {
	r := e.Bounds()
	return r.X + x, r.Y + y
}
func (e Element) Hovered() bool      { return e.state.hovered }
func (e Element) Pressed() bool      { return e.state.pressed }
func (e Element) Focused() bool      { return e.state.focused }
func (e Element) FocusVisible() bool { return e.Focused() && e.state.keyboardFocused }
func (e Element) FocusWithin() bool {
	return e.state.ref.HoldsFocus()
}
func (e Element) Highlighted() bool { return e.highlighted || e.Hovered() || e.FocusVisible() }
func (e Element) PointerPosition() (float32, float32, bool) {
	return e.state.pointer.X, e.state.pointer.Y, e.Hovered()
}
func (e Element) Changed() bool   { return e.state.changed }
func (e Element) Submitted() bool { return e.state.submit }
func (e Element) DroppedFiles() []string {
	e.acceptsFiles = true
	return e.state.dropped
}
func (e Element) FileDragOver() bool { return e.state.fileDrag }
func (e Element) IsDisabled() bool   { return e != nil && e.disabled }
func (e Element) Focus() Element     { e.state.ref.Focus(); return e }

func (e Element) childNodes(get func() Element) core.Node {
	return core.Each(func() []Element { return get().children }, func(item Element) string { return item.path },
		func(_ *core.Scope, item func() Element, _ func() int) core.Node {
			return e.context.surface.nativeNode(item)
		})
}

func (s *Surface) nativeNode(get func() Element) core.Node {
	first := get()
	ref := &first.state.ref
	children := []core.Node{first.childNodes(get)}
	style := func() core.Style { return get().nativeStyle() }
	layout := func(b core.Bounds) {
		r := Rect{float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)}
		if first.state.bounds != r {
			first.state.bounds = r
			// A TextSink follows a caret that its parent already laid out.
			// Moving only this absolute input needs no second surface frame.
			if first.kind == kindTextSink {
				return
			}
			if !s.layoutQueued {
				s.layoutQueued = true
				s.scope.Post(func() { s.layoutQueued = false; s.Invalidate() })
			}
		}
	}
	label := func() string { return get().label }
	switch first.kind {
	case kindNative:
		node := *first.nativeComponent
		node.StyleFunc = style
		node.OnLayout = layout
		return node
	case kindText:
		return core.Text{
			Ref: ref, StyleFunc: style, ContentFunc: func() string { return get().text }, LabelFunc: label,
			Role: first.role, PointerEvents: first.pointerEvents(), OnLayout: layout, Selectable: nativeSelectable(first.selectable),
		}
	case kindInput:
		return s.nativeInput(get, layout)
	case kindTextSink:
		return s.nativeTextSink(get, layout)
	case kindImage:
		return core.Image{Ref: ref, StyleFunc: style, Label: first.label, SourceFunc: func() core.ImageSource { return get().image.source() }, ResizeMode: fitMode(first.fit), OnLayout: layout}
	case kindIcon:
		return core.Icon{SVGFunc: func() *core.SVG { return get().icon.raw }, StyleFunc: style, Label: first.label}
	case kindScroll:
		return core.Scroll{
			Ref: ref, StyleFunc: style, Children: children, OnLayout: layout, Bar: first.scrollbarMaker(get),
			Label: first.label, TestID: first.label, ContentOffset: first.scrollOffset(),
			OnScroll: func(ev core.ScrollEvent) { get().scrolled(ev) },
		}
	case kindList:
		return s.nativeList(get, layout)
	case kindOverlay:
		return s.overlay(get, layout, children)
	case kindDialog:
		return core.Modal{
			StyleFunc: style, Children: children, Label: first.label,
			OnRequestClose: func(string) {
				get().dismiss()
				s.Invalidate()
			},
		}
	}
	paint := func(over bool) core.Node {
		return core.Show{When: func() bool {
			e := get()
			if over {
				return e.drawOver != nil
			}
			return e.draw != nil
		}, Then: func(*core.Scope) core.Node { return s.canvas(get, over) }}
	}
	children = []core.Node{paint(false), children[0], paint(true)}
	if first.shader != nil {
		children = append([]core.Node{shaderBackdrop(get)}, children...)
	}
	if first.anchor != nil {
		return s.overlay(get, layout, children)
	}
	return s.nativeView(get, ref, layout, children)
}

func (e Element) nativeStyle() core.Style {
	style := e.style
	if style.Background == 0 && e.context.controlBackground != 0 && (e.kind == kindButton || e.kind == kindInput) {
		for parent := e.parent; parent != nil; parent = parent.parent {
			if parent.shader != nil && parent.shader.program != nil {
				style.Background = parent.style.Background
				if style.Background == 0 {
					style.Background = e.context.controlBackground
				}
				break
			}
			if parent.style.Background != 0 {
				break
			}
		}
	}
	if e.hidden {
		style.Display = core.DisplayNone
	}
	if e.disabled && !e.leaving {
		opacity := float32(.5)
		if e.disabledOpacity != (core.Opacity{}) {
			opacity = e.disabledOpacity.Value()
		}
		style.Opacity = core.Alpha(style.Opacity.Value() * opacity)
	}
	if e.parent != nil && e.parent.kind == kindScroll {
		// Lay out vertical scroll content at its own height. Shrinking it to
		// the viewport clips form controls instead of giving them scroll room.
		style.FlexShrink = 0
	}
	return style
}

func (e Element) pointerEvents() core.PointerEvents {
	if e.noInput {
		return core.PointerEventsNone
	}
	if e.passInput {
		return core.PointerEventsBoxNone
	}
	return e.style.PointerEvents
}

// Set the name at declaration time so custom numeric, console, and other keys
// can be translated once per input event instead of scanning the tree.
func shortcutName(mods Modifiers, key Key) string {
	var value string
	if mods&Cmd != 0 {
		value += "mod+"
	}
	if mods&Ctrl != 0 {
		value += "ctrl+"
	}
	if mods&Shift != 0 {
		value += "shift+"
	}
	return value + string(key)
}

func changed[T any](a, b T) bool { return !reflect.DeepEqual(a, b) }

func nativeSelectable(selectable bool) core.Selectable {
	if selectable {
		return core.SelectableOn
	}
	return core.SelectableAuto
}

func Native(c *Context, component core.Native) Element {
	e := makeElement(c, kindNative)
	e.nativeComponent = &component
	return e
}
