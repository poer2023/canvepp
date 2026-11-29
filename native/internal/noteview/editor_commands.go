package noteview

import (
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

// Format reports the block and inline style at the current selection.
func (e *Editor) Format() (notedoc.BlockKind, int, notedoc.Marks, notedoc.Highlight, string) {
	block := e.state.Doc.Blocks[e.state.Sel.Head.Block]
	marks, link := e.state.InlineStyle()
	return block.Kind, block.Level, marks, e.state.InlineHighlight(), link
}

// Edit applies a toolbar command as a separate undo step.
func (e *Editor) Edit(command func(notedoc.State) notedoc.State) {
	if e.locked || e.marked != "" || e.resize != nil {
		return
	}
	e.edit(command(e.state), notedoc.EditOther, time.Now())
	if e.redraw != nil {
		e.redraw()
	}
}

// AtSelection captures the current insertion target for an asynchronous input.
func (e *Editor) AtSelection() func(func(notedoc.State) notedoc.State) bool {
	doc, sel, epoch := e.state.Doc, e.state.Sel, e.selectionEpoch
	return func(command func(notedoc.State) notedoc.State) bool {
		if e.locked || e.marked != "" || e.resize != nil || e.selectionEpoch != epoch ||
			e.state.Sel != sel || !sameEditorDocument(doc, e.state.Doc) {
			return false
		}
		e.Edit(command)
		return true
	}
}

func (e *Editor) SetHighlight(color notedoc.Highlight) {
	if color != notedoc.NoHighlight && !e.locked && e.marked == "" {
		e.lastHighlight = color
	}
	e.Edit(func(s notedoc.State) notedoc.State { return s.SetHighlight(color) })
}

// RequestLink opens the same input as the keyboard shortcut.
func (e *Editor) RequestLink() { e.requestLink() }

// LinkAt maps viewport points, including the scroll offset, to a link.
func (e *Editor) LinkAt(x, y float32) string {
	if e.layout == nil || x < 0 || y < 0 || x >= e.width*e.zoom || y >= e.height*e.zoom {
		return ""
	}
	return e.layout.LinkAt(e.contentPoint(ui.Point{X: x / e.zoom, Y: y / e.zoom}))
}

// SetFocusScope gives editor tools the same focus session as the text sink.
// A temporary native dialog may also keep that session open.
func (e *Editor) SetFocusScope(group ui.Element, keepFocus func() bool) {
	e.focusGroup, e.keepFocus = group, keepFocus
}

func (e *Editor) CheckBlur(c *ui.Context) {
	if !e.focusGroup.Valid() {
		e.finish(CommitBlur)
		return
	}
	scope := c.DesktopScope()
	c.DesktopScope().Post(func() {
		if e.focusGroup.FocusWithin() || e.keepFocus != nil && e.keepFocus() {
			return
		}
		finish := func() {
			if !e.focusGroup.FocusWithin() && (e.keepFocus == nil || !e.keepFocus()) {
				e.finish(CommitBlur)
				c.Invalidate()
			}
		}
		// Desktop drivers may report loss before reporting the next
		// element's focus in the same pointer or Tab transition.
		if core.FocusedRef(scope) == nil {
			scope.AfterFunc(40*time.Millisecond, finish)
		} else {
			finish()
		}
	})
}

// Images returns the image attributes used by the current layout, including a
// resize preview. Returned attributes are copies of the document values.
func (e *Editor) Images() []notedoc.ImageAttrs {
	var images []notedoc.ImageAttrs
	for i, block := range e.state.Doc.Blocks {
		if block.Image != nil {
			image := *block.Image
			if r := e.resize; r != nil && i == r.block && r.width != 0 {
				image.Width = r.width
				if image.Align == notedoc.AlignFull {
					image.Align = notedoc.AlignLeft
				}
			}
			images = append(images, image)
		}
	}
	return images
}
