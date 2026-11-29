package nsview

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func Box(c *Context) Element    { return makeElement(c, kindView) }
func Row(c *Context) Element    { return Box(c).Row() }
func Column(c *Context) Element { return Box(c).Column() }
func Grid(c *Context) Element   { return Box(c).Grid() }
func Spacer(c *Context) Element { return Box(c).Grow(1) }
func Text(c *Context, text string) Element {
	e := makeElement(c, kindText)
	e.text = text
	return e.FontSize(c.Theme().FontSize)
}
func Textf(c *Context, f string, values ...any) Element { return Text(c, fmt.Sprintf(f, values...)) }
func ButtonBase(c *Context) Element {
	return makeElement(c, kindButton).Row().Center().Shrink(0).Role(RoleButton).Focusable().Cursor(CursorPointer)
}
func Button(c *Context, text string) Element {
	e := ButtonBase(c)
	if text != "" {
		e.Center().Children(func() { Text(c, text) })
	}
	return e
}
func PrimaryButton(c *Context, text string) Element {
	t := c.Theme()
	return Button(c, text).Background(t.Accent).TextColor(t.AccentText).Padding(6, 12).Radius(6)
}
func SwitchBase(c *Context, value *bool) Element {
	e := ButtonBase(c).Role(core.RoleSwitch)
	e.toggle = value
	if next, ok := e.state.pending.(bool); ok {
		*value = next
	}
	return e
}
func Checkbox(c *Context, value *bool, text string) Element {
	e := SwitchBase(c, value).Role(core.RoleCheckbox).Row().AlignItems(Center).Gap(6).Label(text)
	e.Children(func() {
		mark := "□"
		if *value {
			mark = "✓"
		}
		Text(c, mark)
		Text(c, text)
	})
	return e
}
func RadioBase(c *Context, selected bool) Element {
	return ButtonBase(c).Role(core.RoleRadio).Selected(selected)
}
func Divider(c *Context) Element {
	return Box(c).Height(1).AlignSelf(Stretch).Shrink(0).Background(c.Theme().Border)
}
func TextInput(c *Context, binding *string) Element {
	e := makeElement(c, kindInput).FontSize(c.Theme().FontSize)
	e.input = binding
	if value, ok := e.state.pending.(string); ok {
		*binding = value
	}
	return e
}
func TextArea(c *Context, binding *string) Element {
	e := TextInput(c, binding)
	e.multiline = true
	return e
}
func (e Element) Label(text string) Element       { e.label = text; return e }
func (e Element) Description(text string) Element { e.description = text; return e }
func (e Element) Role(role Role) Element          { e.role = role; return e }
func (e Element) Level(n int) Element             { e.level = n; return e }
func (e Element) Focusable() Element              { e.focus = true; return e }
func (e Element) AutoFocus() Element              { e.autofocus = true; return e }
func (e Element) FocusRing(visible bool) Element {
	if !visible {
		e.style.OutlineWidth = 0
	}
	return e
}
func (e Element) DragWindow() Element             { e.dragWindow = true; return e }
func (e Element) Disabled(disabled bool) Element  { e.disabled = disabled; return e }
func (e Element) Hidden(hide bool) Element        { e.hidden = hide; return e }
func (e Element) IgnoreInput(ignore bool) Element { e.noInput = ignore; return e }
func (e Element) PassThrough() Element            { e.passInput = true; return e }
func (e Element) Selected(selected bool) Element  { e.selected = selected; return e }
func (e Element) Expanded(expanded bool) Element  { e.expanded = expanded; return e }
func (e Element) Password() Element               { e.masked = true; return e }
func (e Element) Placeholder(s string) Element    { e.placeholder = s; return e }
func (e Element) Error(s string) Element          { e.invalid = s; return e }
func (e Element) Value(s string) Element          { e.description = s; return e }
func (e Element) Selectable() Element             { e.selectable = true; return e }
func (e Element) OnClick(fn func()) Element       { e.onClick = fn; return e }
func (e Element) OnChange(fn func()) Element      { e.onChange = fn; return e }
func (e Element) OnSubmit(fn func()) Element      { e.onSubmit = fn; return e }
func (e Element) OnTextKey(fn func(TextKey) bool, keys ...string) Element {
	e.textKey, e.textKeys = fn, keys
	return e
}
func (e Element) HandleInput(fn func(InputEvent) bool) Element  { e.handleInput = fn; return e }
func (e Element) OnKeyDown(fn func(core.KeyEvent) bool) Element { e.onKeyDown = fn; return e }
func (e Element) OnBlur(fn func()) Element                      { e.onBlur = fn; return e }
func (e Element) OnShortcut(mods Modifiers, key Key, fn func()) Element {
	e.context.OnShortcut(mods, key, func() {
		if e.Focused() {
			fn()
		}
	})
	return e
}
func (e Element) Shortcut(mods Modifiers, key Key) bool {
	return e.Focused() && e.context.Shortcut(mods, key)
}
func (e Element) Drag(value any) Element { e.drag = value; return e }
func (e Element) FocusGroup(orientation Orientation) Element {
	e.horizontalFocus = orientation == Horizontal
	return e
}

func (e Element) radioGroup() Element {
	if e.role == core.RoleRadio && e.parent != nil && e.parent.horizontalFocus {
		return e.parent
	}
	return nil
}

func radioOptions(group Element) []Element {
	var options []Element
	for _, child := range group.children {
		if child.role == core.RoleRadio && child.onClick != nil && child.focus && !child.disabled && !child.hidden {
			options = append(options, child)
		}
	}
	return options
}

func (e Element) acceptsFocus() bool {
	if group := e.radioGroup(); group != nil {
		options := radioOptions(group)
		for _, option := range options {
			if option.selected {
				return option == e
			}
		}
		return len(options) > 0 && options[0] == e
	}
	return e.focus
}

func (s *Surface) moveRadioFocus(e Element, key Key, mods Modifiers) bool {
	group := e.radioGroup()
	if group == nil || mods != 0 {
		return false
	}
	options := radioOptions(group)
	i := slices.Index(options, e)
	if i < 0 {
		return false
	}
	switch key {
	case KeyLeft:
		i = (i + len(options) - 1) % len(options)
	case KeyRight:
		i = (i + 1) % len(options)
	case KeyHome:
		i = 0
	case KeyEnd:
		i = len(options) - 1
	default:
		return false
	}
	option := options[i]
	option.onClick()
	s.Invalidate()
	s.scope.AfterFunc(time.Millisecond, option.state.ref.Focus)
	return true
}

type Key string

const (
	KeyA         Key = "a"
	KeyC         Key = "c"
	KeyN         Key = "n"
	KeyO         Key = "o"
	KeyS         Key = "s"
	KeyT         Key = "t"
	KeyV         Key = "v"
	KeyZ         Key = "z"
	KeyBackspace Key = "backspace"
	KeyComma     Key = ","
	KeyDelete    Key = "delete"
	KeyDown      Key = "down"
	KeyEnd       Key = "end"
	KeyEnter     Key = "enter"
	KeyEscape    Key = "escape"
	KeyHome      Key = "home"
	KeyLeft      Key = "left"
	KeyPageDown  Key = "pagedown"
	KeyPageUp    Key = "pageup"
	KeyRight     Key = "right"
	KeySpace     Key = "space"
	KeyTab       Key = "tab"
	KeyUp        Key = "up"
)

type Modifiers uint8

const (
	Cmd Modifiers = 1 << iota
	Ctrl
	Shift
	Alt
)

func modifiers(m core.Modifiers) Modifiers {
	var modifiers Modifiers
	if m.Platform || runtime.GOOS != "darwin" && m.Control {
		modifiers |= Cmd
	}
	if m.Control && runtime.GOOS == "darwin" {
		modifiers |= Ctrl
	}
	if m.Shift {
		modifiers |= Shift
	}
	return modifiers
}

type TextKey struct {
	Key    Key
	Mods   Modifiers
	Repeat bool
	value  string
}

func (k TextKey) Text() string { return k.value }

func coreKey(key string) TextKey {
	var mods Modifiers
	parts := strings.Split(key, "+")
	for _, word := range parts[:len(parts)-1] {
		switch word {
		case "mod":
			mods |= Cmd
		case "ctrl":
			mods |= Ctrl
		case "shift":
			mods |= Shift
		}
	}
	return TextKey{Key: Key(parts[len(parts)-1]), Mods: mods}
}

type InputKind uint8

const (
	InputKeyDown InputKind = iota + 1
	InputKeyUp
	InputPointerDown
	InputPointerMove
	InputPointerUp
	InputScroll
	InputZoom
	InputCommand
)

type InputEvent struct {
	Kind              InputKind
	Key, PhysicalKey  Key
	Mods              Modifiers
	Repeat            bool
	Text              string
	Caret             int
	X, Y              float32
	PageX, PageY      float32 // Pointer location in the containing surface.
	Button, Clicks    int
	DX, DY            float32
	Precise, Momentum bool
	Scale             float32
	Start, End        int
	Time              time.Time
}

func (s *Surface) event(get func() Element, ev InputEvent) bool {
	ev.Time = time.Now()
	if current := get(); current.handleInput != nil {
		taken := current.handleInput(ev)
		s.Invalidate()
		return taken
	}
	return false
}

func (s *Surface) keys(get func() Element, event core.KeyEvent) bool {
	if fn := get().onKeyDown; fn != nil && fn(event) {
		s.Invalidate()
		return true
	}
	key, mods := Key(event.Key), modifiers(event.Modifiers)
	if fn := get().textKey; fn != nil && fn(TextKey{Key: key, Mods: mods, Repeat: event.Repeat}) {
		s.Invalidate()
		return true
	}
	if get().input != nil && mods&(Cmd|Ctrl) == 0 && key != KeyEscape {
		return false
	}
	if s.event(get, InputEvent{Kind: InputKeyDown, Key: key, PhysicalKey: key, Mods: mods, Repeat: event.Repeat}) {
		state := get().state
		if key == KeySpace && !event.Repeat && !state.spaceDown {
			state.spaceDown = true
			s.watchSpace(get, mods)
		}
		return true
	}
	if s.moveRadioFocus(get(), key, mods) {
		return true
	}
	name := shortcutName(mods, key)
	if _, ok := s.shortcuts[name]; ok && name != "escape" {
		s.shortcut(name)
		return true
	}
	return false
}

func (s *Surface) watchSpace(get func() Element, mods Modifiers) {
	s.scope.AfterFunc(16*time.Millisecond, func() {
		current := get()
		if current.state.seen != s.frame {
			return
		}
		if spacePressed() {
			s.watchSpace(get, mods)
		} else {
			current.state.spaceDown = false
			s.event(get, InputEvent{Kind: InputKeyUp, Key: KeySpace, PhysicalKey: KeySpace, Mods: mods})
		}
	})
}

func (s *Surface) watchMiddle(get func() Element) {
	s.scope.AfterFunc(16*time.Millisecond, func() {
		current := get()
		if current.state.seen != s.frame {
			return
		}
		if middlePressed() {
			s.watchMiddle(get)
			return
		}
		current.state.middleDown = false
		p := current.state.pointer
		s.event(get, InputEvent{Kind: InputPointerUp, Button: 2, X: p.X, Y: p.Y})
	})
}

func (s *Surface) panDrag(get func() Element, event core.PanEvent) {
	current := get()
	point := core.Point{X: current.state.press.X + event.Translation.X, Y: current.state.press.Y + event.Translation.Y}
	switch event.Phase {
	case core.GestureBegan, core.GestureChanged:
		s.dragData, s.dragAt = current.drag, point
	case core.GestureEnded:
		var visit func(Element) bool
		visit = func(e Element) bool {
			for i := len(e.children) - 1; i >= 0; i-- {
				if visit(e.children[i]) {
					return true
				}
			}
			if e.dropTarget && !e.hidden && !e.disabled {
				if bounds, ok := e.state.ref.Bounds(); ok && bounds.Contains(point) {
					e.state.localDrop = current.drag
					e.state.pointer = Point{float32(point.X - bounds.Origin.X), float32(point.Y - bounds.Origin.Y)}
					return true
				}
			}
			return false
		}
		visit(s.root)
		s.dragData = nil
	case core.GestureCancelled:
		s.dragData = nil
	}
	s.Invalidate()
}

func mouseEvent(kind InputKind, at, page core.Point, mods core.Modifiers, button, clicks int) InputEvent {
	return InputEvent{
		Kind: kind, X: float32(at.X), Y: float32(at.Y), PageX: float32(page.X), PageY: float32(page.Y),
		Mods: modifiers(mods), Button: button, Clicks: clicks,
	}
}

// Observe the native hint events so pointer focus and keyboard focus can
// share the same control without opening the same tooltip.
type keyboardFocusHint struct {
	surface *Surface
	state   *frameState
}

func (keyboardFocusHint) Render(*core.Scope) core.Node { return nil }

func (h keyboardFocusHint) Hint(*core.Scope, *core.Ref) (core.Node, func(core.HintChange)) {
	return nil, func(change core.HintChange) {
		if change == core.HintFocus || change == core.HintBlur {
			h.state.keyboardFocused = change == core.HintFocus
			h.surface.Invalidate()
		}
	}
}

func (s *Surface) nativeView(get func() Element, ref *core.Ref, layout func(core.Bounds), children []core.Node) core.Node {
	first := get()
	state := first.state
	view := core.View{
		Ref: ref, StyleFunc: func() core.Style { return get().nativeStyle() }, Children: children,
		Role: first.role, LabelFunc: func() string { return get().label }, OnLayout: layout,
		AccessibilityDescriptionFunc: func() string { return get().description },
		AccessibilityElementsHidden:  func() bool { return get().leaving },
		AccessibilityLevel:           func() int { return get().level },
		Disabled:                     func() bool { return get().disabled }, Selected: func() bool { return get().selected },
		Expanded: func() bool { return get().expanded }, Selectable: first.selectable,
		Focusable: func() bool { return get().acceptsFocus() }, OnKeyDown: func(ev core.KeyEvent) bool { return s.keys(get, ev) },
		NoFocus: first.parent != nil && first.parent.kind == kindDialog,
		OnFocus: func() { state.focused = true; s.Invalidate() },
		OnBlur: func() {
			state.focused, state.keyboardFocused, state.pressed = false, false, false
			if fn := get().onBlur; fn != nil {
				fn()
			}
			s.Invalidate()
		},
	}
	if first.focus {
		view.Tooltip = keyboardFocusHint{s, state}
	}
	view.PointerEvents = first.pointerEvents()
	if first.dragWindow {
		view.Desktop.WindowDrag = core.WindowDragOn
	}
	if first.toggle != nil {
		view.Checked = func() bool { return *get().toggle }
	} else if first.role == core.RoleRadio {
		view.Checked = func() bool { return get().selected }
	}
	if first.onClick != nil || first.toggle != nil || first.menu != nil {
		view.OnPress = func(ev core.PressEvent) {
			current := get()
			switch {
			case current.menu != nil:
				s.popup(current.menu, ev.PagePosition)
			case current.toggle != nil:
				state.pending = !*current.toggle
				state.changed = true
				if current.onChange != nil {
					current.onChange()
				}
			case current.onClick != nil && s.dragData == nil:
				current.onClick()
				if current.radioGroup() != nil {
					s.scope.AfterFunc(time.Millisecond, ref.Focus)
				}
			}
			s.Invalidate()
		}
	}
	if view.OnPress != nil || first.handleInput != nil || first.drag != nil {
		view.OnPressDown = func(ev core.PressEvent) {
			state.pressed = true
			state.press = ev.PagePosition
			if get().acceptsFocus() {
				ref.Focus()
			}
			s.event(get, mouseEvent(InputPointerDown, ev.Position, ev.PagePosition, ev.Modifiers, 0, ev.Clicks))
			s.Invalidate()
		}
		view.OnPressUp = func(ev core.PressEvent) {
			state.pressed = false
			s.event(get, mouseEvent(InputPointerUp, ev.Position, ev.PagePosition, ev.Modifiers, 0, ev.Clicks))
			s.Invalidate()
		}
	}
	view.OnMouseEnter = func(ev core.MouseEvent) {
		state.hovered = true
		state.pointer = Point{float32(ev.Position.X), float32(ev.Position.Y)}
		s.Invalidate()
	}
	view.OnMouseLeave = func(core.MouseEvent) { state.hovered = false; s.Invalidate() }
	if first.drag != nil {
		view.OnPan = func(ev core.PanEvent) { s.panDrag(get, ev) }
	}
	if first.handleInput != nil {
		view.OnMouseMove = func(ev core.MouseEvent) {
			state.pointer = Point{float32(ev.Position.X), float32(ev.Position.Y)}
			button := 0
			if ev.PressedButton == core.MouseButtonMiddle {
				button = 2
				if !state.middleDown {
					state.middleDown = true
					s.event(get, mouseEvent(InputPointerDown, ev.Position, ev.PagePosition, ev.Modifiers, button, 1))
					s.watchMiddle(get)
				}
			}
			s.event(get, mouseEvent(InputPointerMove, ev.Position, ev.PagePosition, ev.Modifiers, button, 0))
		}
		view.OnWheel = func(ev core.WheelEvent) {
			in := mouseEvent(InputScroll, ev.Position, core.Point{}, ev.Modifiers, 0, 0)
			// OnWheel gives content motion; InputScroll gives viewport offset motion.
			in.DX, in.DY, in.Precise = -float32(ev.Delta.X), -float32(ev.Delta.Y), ev.Touchpad
			s.event(get, in)
		}
		view.OnPinch = func(ev core.GestureEvent) {
			previous := state.pinchScale
			if ev.Phase == core.GestureBegan || previous <= 0 {
				previous = 1
			}
			state.pinchScale = ev.Value
			if ev.Phase == core.GestureEnded || ev.Phase == core.GestureCancelled {
				state.pinchScale = 0
			}
			if ev.Phase != core.GestureCancelled && ev.Value > 0 && ev.Value != previous {
				in := mouseEvent(InputZoom, ev.Position, core.Point{}, core.Modifiers{}, 0, 0)
				in.Scale = ev.Value / previous
				s.event(get, in)
			}
		}
	}
	if first.contextMenu != nil {
		view.OnContextMenu = func(ev core.ContextMenuEvent) {
			if build := get().contextMenu; build != nil {
				s.event(get, mouseEvent(InputPointerDown, ev.Position, ev.PagePosition, ev.Modifiers, 1, 1))
				s.popup(build, ev.PagePosition)
			}
		}
	}
	if first == s.root || first.onFileDrop != nil || first.acceptsFiles {
		view.OnFileDrop = func(uris []string) {
			var paths []string
			for _, raw := range uris {
				link, err := url.Parse(raw)
				if err != nil || link.Scheme != "file" {
					continue
				}
				p := link.Path
				if runtime.GOOS == "windows" {
					if link.Host != "" {
						p = "//" + link.Host + p
					} else {
						p = strings.TrimPrefix(p, "/")
					}
				}
				paths = append(paths, filepath.FromSlash(p))
			}
			state.dropped = paths
			if fn := get().onFileDrop; fn != nil {
				fn(paths)
			} else if s.onDrop != nil && state == s.root.state {
				s.onDrop(paths)
			}
			s.Invalidate()
		}
		view.OnFileDragEnter = func() { state.fileDrag = true; s.Invalidate() }
		view.OnFileDragLeave = func() { state.fileDrag = false; s.Invalidate() }
		if first.acceptsFiles {
			bindDesktopDrop(&view, get, s.Invalidate)
		}
	}
	if first.autofocus {
		s.scope.AfterFunc(time.Millisecond, ref.Focus)
	}
	return view
}

type textBinding struct {
	get  func() Element
	keys []string
}

func (s *Surface) nativeInput(get func() Element, layout func(core.Bounds)) core.Node {
	first := get()
	state := first.state
	binding := &textBinding{get: get, keys: first.textKeys}
	if first.autofocus {
		// A press can mount this field while a focus command for the clicked
		// view is still queued. Focus the field after that commit.
		s.scope.AfterFunc(time.Millisecond, state.ref.Focus)
	}
	return core.Input{
		Ref: &state.ref, LabelFunc: func() string { return get().label },
		AccessibilityDescriptionFunc: func() string { return get().description },
		Invalid:                      func() bool { return get().invalid != "" },
		PlaceholderFunc:              func() string { return get().placeholder },
		StyleFunc: func() core.Style {
			current := get()
			style := current.nativeStyle()
			style.PlaceholderColor = current.context.Theme().TextMuted.native()
			return style
		},
		Value:     func() string { return *get().input },
		Multiline: first.multiline, Masked: first.masked, Disabled: func() bool { return get().disabled },
		OnChange: func(value string) {
			current := get()
			*current.input = value
			state.changed, state.pending = true, value
			if current.onChange != nil {
				current.onChange()
			}
			s.Invalidate()
		},
		OnSubmit: func(string) {
			state.submit = true
			if fn := get().onSubmit; fn != nil {
				fn()
			}
			s.Invalidate()
		},
		OnFocus: func() {
			state.focused = true
			if len(binding.keys) > 0 {
				s.activeTextKeys.Set(binding)
			}
			s.Invalidate()
		},
		OnBlur: func() {
			state.focused = false
			if s.activeTextKeys.GetUntracked() == binding {
				s.activeTextKeys.Set(nil)
			}
			if fn := get().onBlur; fn != nil {
				fn()
			}
			s.Invalidate()
		},
		OnLayout: layout,
	}
}

type Menu struct {
	items    []desktop.MenuItem
	choose   []int
	selected func([]int)
}
type MenuItem struct {
	menu  *Menu
	index int
}

func (m *Menu) Item(label string) MenuItem {
	id := len(m.items)
	m.items = append(m.items, desktop.MenuItem{Label: label, OnSelect: func() { m.selected([]int{id}) }})
	return MenuItem{m, id}
}
func (m *Menu) Separator() { m.items = append(m.items, desktop.MenuItem{Separator: true}) }
func (i MenuItem) Disabled(disabled bool) MenuItem {
	i.menu.items[i.index].Disabled = disabled
	return i
}
func (i MenuItem) Checked(checked bool) MenuItem { i.menu.items[i.index].Checked = checked; return i }
func (i MenuItem) Radio(selected bool) MenuItem {
	item := &i.menu.items[i.index]
	item.Radio, item.Checked = true, selected
	return i
}
func (i MenuItem) Shortcut(mods Modifiers, key Key) MenuItem {
	i.menu.items[i.index].Shortcut = shortcutName(mods, key)
	return i
}
func (i MenuItem) Chosen() bool { return len(i.menu.choose) == 1 && i.menu.choose[0] == i.index }
func (m *Menu) Submenu(label string, fn func(*Menu)) MenuItem {
	id := len(m.items)
	sub := &Menu{selected: func(path []int) { m.selected(append([]int{id}, path...)) }}
	if len(m.choose) > 1 && m.choose[0] == id {
		sub.choose = m.choose[1:]
	}
	fn(sub)
	m.items = append(m.items, desktop.MenuItem{Label: label, Items: sub.items})
	return MenuItem{m, id}
}
func (s *Surface) popup(build func(*Menu), at core.Point) {
	m := &Menu{selected: func(path []int) { build(&Menu{choose: path}); s.Invalidate() }}
	build(m)
	desktop.PopupMenu(s.scope, m.items, at, nil)
}
func (e Element) Menu(build func(*Menu)) Element              { e.menu = build; return e }
func (e Element) ContextMenu(build func(*Menu)) Element       { e.contextMenu = build; return e }
func (e Element) PopoverMenuButton(build func(*Menu)) Element { return e.Menu(build) }
