package noteview

import (
	"strings"
	"time"

	ui "canvepp/native/internal/nsview"
)

const editorLabel = "便签正文"

// View mounts the editor in the current parent. Width and height are the
// visible content size in points, after scaling and excluding host padding.
// Set Style.Scale to the zoom and keep the Context key stable between frames.
func (e *Editor) View(c *ui.Context, width, height float32, style Style) ui.Element {
	if e.redraw == nil {
		e.redraw = c.Invalidate
	}
	e.reflow(width, height, style, c.TextWidth)
	if e.drag != nil && e.drag.outside(e.height) {
		e.dragTo(e.drag.point)
		if e.canDragScroll(e.drag.point.Y) {
			c.After(time.Second / 60)
		}
	}
	layout, scroll, zoom := e.layout, e.scrollY, e.zoom
	selection, caret, marked := e.state.Sel, e.head(), len(e.marked)
	var options PaintOptions
	if e.focused {
		if !selection.Collapsed() && marked == 0 {
			options.Selection = &selection
		} else {
			options.Caret = &caret
			if marked > 0 {
				options.CompositionCaret = &marked
			}
		}
	}
	caretRect := e.caretInViewport()
	caretFrame := ui.Rect{X: caretRect.X * zoom, Y: caretRect.Y * zoom, W: caretRect.W * zoom, H: caretRect.H * zoom}
	// A private input element must remain mounted and focused while the user
	// scrolls. Park it at the nearest edge when the real caret is offscreen.
	caretFrame.X = min(max(0, width-caretFrame.W), max(0, caretFrame.X))
	caretFrame.Y = min(max(0, height-caretFrame.H), max(0, caretFrame.Y))

	handle, showHandle := e.selectedImageHandle()
	box := ui.Box(c).Size(width, height).Shrink(0).Clip().
		Cursor(ui.CursorPointer).HandleInput(func(event ui.InputEvent) bool {
		local := e.contentPoint(ui.Point{X: event.X / zoom, Y: event.Y / zoom})
		if event.Kind == ui.InputPointerDown && event.Button == 1 {
			e.contextImage = e.imageAt(local)
			return false
		}
		if !e.locked {
			return e.pointer(event)
		}
		return event.Kind == ui.InputPointerDown && event.Button == 0 &&
			(e.openImageAt(local, event.Clicks) || e.options.ReadOnlyReferences && e.openLinkAt(local, true))
	}).Draw(func(p *ui.Painter, bounds ui.Rect) {
		p.ClipScale(bounds, zoom, func() {
			layout.paint(p, ui.Point{Y: -scroll}, options, scroll, scroll+bounds.H/zoom,
				func(x, y float32, text string, font ui.Font, color ui.Color) {
					e.paintText(p, x, y, text, font, color)
				})
			if showHandle {
				size := min(7/zoom, handle.W, handle.H)
				x, y := handle.X+handle.W-size, handle.Y+handle.H-size-scroll
				p.Fill(ui.Rect{X: x, Y: y, W: size, H: size}, style.Colors.Caret, 1)
			}
		})
	})
	if menu := e.options.ImageMenu; menu != nil {
		box.ContextMenu(func(m *ui.Menu) {
			if attrs := e.contextImage; attrs.Src != "" {
				menu(m, attrs)
			}
		})
	}
	if x, y, over := box.PointerPosition(); e.resize != nil || showHandle && over && contains(handle, e.contentPoint(ui.Point{X: x / zoom, Y: y / zoom})) {
		box.Cursor(ui.CursorNwseResize)
	}
	return box.Children(func() {
		var pasteImage func([]byte)
		if e.options.OnPasteImage != nil {
			pasteImage = func(data []byte) {
				if !e.locked && e.marked == "" && e.resize == nil {
					e.options.OnPasteImage(data)
				}
			}
		}
		ui.TextSink(c.Key("input"), &e.sink, caretFrame, ui.TextSinkCallbacks{
			OnCommit: func(text string, fromIME bool) {
				if !e.locked && e.resize == nil {
					e.typeText(text, fromIME, time.Now())
				}
			},
			OnComposition: func(text string) {
				if !e.locked {
					e.compose(text)
				}
			},
			OnPaste: func(text string) {
				if !e.locked && e.resize == nil {
					e.pasteText(text, time.Now())
				}
			},
			OnPasteImage: pasteImage,
			OnKey: func(key ui.TextKey) bool {
				return e.locked || e.key(key, time.Now(), c.WriteClipboard, isWindowsEditor())
			},
			OnFocus: e.onFocus,
			OnBlur: func() {
				e.bodyFocused = false
				e.CheckBlur(c)
			},
		}).Label(editorLabel).Description("富文本便签的正文").
			AccessibilityText(e.plain())
	})
}

func (e *Editor) paintText(p *ui.Painter, x, y float32, text string, font ui.Font, color ui.Color) {
	key := measureKey{text, font}
	ascent, found := e.ascent[key]
	if !found {
		ascent = p.TextAscent(text, font)
		if e.ascent == nil {
			e.ascent = make(map[measureKey]float32)
		}
		if len(e.ascent) >= 512 {
			clear(e.ascent)
		}
		// A visible line can be a slice of a large paragraph.
		key.text = strings.Clone(text)
		e.ascent[key] = ascent
	}
	p.TextFontBaseline(x, y+ascent, text, font, color)
}

func (e *Editor) reflow(width, height float32, style Style, measure MeasureFunc) {
	// Measure and draw with the original fonts, as the read-only note does.
	// Measuring independently resized native fonts can change the line breaks
	// and baselines at the same canvas position.
	e.zoom = style.Scale
	if e.zoom <= 0 {
		e.zoom = 1
	}
	width, height = max(0, width)/e.zoom, max(0, height)/e.zoom
	style.Scale = 1
	if height != e.height {
		e.reveal = true
	}
	e.height = height
	mark := Composition{Text: e.marked}
	if e.marked != "" {
		mark.At, _ = e.state.Sel.Ordered()
	}
	previewWidth := 0
	if e.resize != nil {
		previewWidth = e.resize.width
	}
	if e.layout == nil || width != e.width || style != e.style || previewWidth != e.layoutResize ||
		!sameEditorDocument(e.layoutDoc, e.state.Doc) || mark != e.layoutMark {
		visible := e.resizedImage().Doc
		e.layoutResize = previewWidth
		if mark.Text != "" && !e.state.Sel.Collapsed() {
			visible = e.state.DeleteSelection().Doc
		}
		e.layout = e.cache.Layout(visible, width, style, &mark, measure)
		e.layoutDoc, e.layoutMark, e.width, e.style = e.state.Doc, mark, width, style
		if point := e.options.InitialPoint; point != nil {
			e.selectCaret(e.layout.HitTest(*point), false)
			e.options.InitialPoint = nil
		}
		e.reveal = e.resize == nil
	}
	if e.reveal {
		if e.focused {
			e.revealCaret()
		} else {
			e.scrollY = min(e.maxScroll(), e.scrollY)
		}
		e.reveal = false
	}
}

func (e *Editor) contentCaret() ui.Rect {
	if rect, ok := e.layout.CompositionRect(len(e.marked)); ok {
		return rect
	}
	return e.layout.CaretRect(e.head())
}

func (e *Editor) caretInViewport() ui.Rect {
	rect := e.contentCaret()
	rect.Y -= e.scrollY
	return rect
}

func (e *Editor) maxScroll() float32 { return max(0, e.layout.Height()-e.height) }

func (e *Editor) revealCaret() {
	rect := e.contentCaret()
	if rect.Y < e.scrollY || rect.H > e.height {
		e.scrollY = rect.Y
	} else if rect.Y+rect.H > e.scrollY+e.height {
		e.scrollY = rect.Y + rect.H - e.height
	}
	e.scrollY = min(e.maxScroll(), max(0, e.scrollY))
}

func (e *Editor) scrollBy(delta float32) {
	e.scrollY = min(e.maxScroll(), max(0, e.scrollY+delta))
}
