package nsview

import "github.com/nsgo-dev/nsgo/core"

const kindTextSink nodeKind = "textSink"

// TextSinkCallbacks receive input for an editor that draws its own text and
// owns its document, selection and undo history. Empty composition text ends
// the marked text. A commit produced by an IME has fromIME set.
type TextSinkCallbacks struct {
	OnCommit      func(text string, fromIME bool)
	OnComposition func(text string)
	OnPaste       func(text string)
	OnPasteImage  func(data []byte)
	// OnKey returns true if the editor handled the key. An unhandled
	// Cmd/Ctrl+V reports the clipboard through OnPaste.
	OnKey   func(TextKey) bool
	OnFocus func()
	OnBlur  func()
}

// TextSinkHandle controls the focus of one TextSink. Its zero value is ready.
type TextSinkHandle struct {
	handle Handle
}

func (h *TextSinkHandle) Focus() { h.handle.Focus() }

func (h *TextSinkHandle) Blur() {
	h.handle.focus = false
	if e := h.handle.element; e != nil {
		e.autofocus = false
		e.state.ref.Blur()
	}
}

// TextSink places an invisible native input at caret in the parent view's
// coordinates. Keep its key and handle stable as the caret moves.
func TextSink(c *Context, handle *TextSinkHandle, caret Rect, callbacks TextSinkCallbacks) Element {
	e := makeElement(c, kindTextSink)
	e.textSink = &callbacks
	e.style.PointerEvents = core.PointerEventsNone
	e.Absolute().Left(caret.X).Top(caret.Y).Size(max(caret.W, 1), max(caret.H, 1)).
		Padding(0).Background(Transparent).TextColor(Transparent)
	if handle != nil {
		e.Bind(&handle.handle)
	}
	return e
}

// AccessibilityText exposes the document value of a self-drawn TextSink editor.
func (e Element) AccessibilityText(text string) Element {
	e.accessibilityText = text
	return e
}

func (s *Surface) nativeTextSink(get func() Element, layout func(core.Bounds)) core.Node {
	first := get()
	notify := func(fn func(TextSinkCallbacks)) {
		fn(*get().textSink)
		s.Invalidate()
	}
	commit := func(text string, fromIME bool) {
		if text != "" {
			notify(func(c TextSinkCallbacks) {
				if c.OnCommit != nil {
					c.OnCommit(text, fromIME)
				}
			})
		}
	}
	key := func(e core.KeyEvent) bool {
		mods := modifiers(e.Modifiers)
		if e.Modifiers.Alt {
			mods |= Alt
		}
		fn := get().textSink.OnKey
		if fn == nil {
			return false
		}
		handled := fn(TextKey{Key: Key(e.Key), Mods: mods, Repeat: e.Repeat})
		s.Invalidate()
		return handled
	}
	var marked string
	composition := func(text string) {
		if text == marked {
			return
		}
		marked = text
		notify(func(c TextSinkCallbacks) {
			if c.OnComposition != nil {
				c.OnComposition(text)
			}
		})
	}
	input := core.Input{
		Ref: &first.state.ref, AutoFocus: first.autofocus, HideCaret: true, NoAutoCorrect: true,
		PasteBehavior: core.PasteReport, SubmitBehavior: core.SubmitBehaviorSubmit,
		LabelFunc: func() string { return get().label }, OnLayout: layout,
		AccessibilityDescriptionFunc: func() string { return get().description },
		AccessibilityValue:           func() core.AccessibilityValue { return core.AccessibilityValue{Text: get().accessibilityText} },
		StyleFunc: func() core.Style {
			style := get().nativeStyle()
			style.SelectionColor = core.RGBA(0, 0)
			return style
		},
		OnPaste: func(p core.PasteEvent) {
			notify(func(c TextSinkCallbacks) {
				if c.OnPasteImage != nil {
					for _, file := range p.Files {
						switch file.MIME {
						case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp":
							c.OnPasteImage(file.Data)
							return
						}
					}
				}
				if p.Text != "" && c.OnPaste != nil {
					c.OnPaste(p.Text)
				}
			})
		},
		OnFocus: func() {
			first.state.focused = true
			notify(func(c TextSinkCallbacks) {
				if c.OnFocus != nil {
					c.OnFocus()
				}
			})
		},
		OnBlur: func() {
			first.state.focused = false
			composition("")
			notify(func(c TextSinkCallbacks) {
				if c.OnBlur != nil {
					c.OnBlur()
				}
			})
		},
	}
	// Desktop builds stage the SDK patch. The module cache still supports
	// ordinary typing, marked text and PasteReport in headless builds.
	if native, ok := any(&input).(interface {
		SetTextSink(func(core.KeyEvent) bool, func(string, bool))
	}); ok {
		input.OnCompositionChange = func(c core.Composition) { composition(c.Text) }
		native.SetTextSink(key, commit)
	} else {
		fallback := textSinkFallback{composition: composition, commit: commit}
		input.Value = func() string { return "" }
		input.OnChange = fallback.changed
		input.OnCompositionChange = fallback.composed
		blur := input.OnBlur
		input.OnBlur = func() {
			fallback.composing, fallback.marked, fallback.pending = false, "", ""
			blur()
		}
		input.OnSubmit = func(string) {
			if !fallback.composing {
				key(core.KeyEvent{Key: string(KeyEnter)})
			}
		}
		input.OnKeyPress = func(name string) {
			if fallback.composing {
				return
			}
			switch name {
			case "Backspace":
				key(core.KeyEvent{Key: string(KeyBackspace)})
			case "Escape":
				key(core.KeyEvent{Key: string(KeyEscape)})
			}
		}
	}
	return input
}

// The unpatched SDK reports changes to the field's buffer. When it exposes
// marked text in that buffer, an unchanged mark is ambiguous at the end.
type textSinkFallback struct {
	composing   bool
	marked      string
	pending     string
	composition func(string)
	commit      func(string, bool)
}

func (s *textSinkFallback) changed(text string) {
	if s.composing {
		s.pending = text
		return
	}
	s.commit(text, false)
}

func (s *textSinkFallback) composed(c core.Composition) {
	if c.Composing {
		s.composing, s.marked = true, c.Text
		s.composition(c.Text)
		return
	}
	pending, marked := s.pending, s.marked
	s.composing, s.marked, s.pending = false, "", ""
	s.composition("")
	if pending != marked {
		s.commit(pending, true)
	}
}
