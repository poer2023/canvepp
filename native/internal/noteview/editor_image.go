package noteview

import (
	"math"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

type editorImageResize struct {
	block      int
	startX     float32
	startWidth float32
	width      int
}

// SetImageActions connects the thumbnail to the host's original-file actions.
func (e *Editor) SetImageActions(open func(notedoc.ImageAttrs), menu func(*ui.Menu, notedoc.ImageAttrs)) {
	e.options.OnOpenImage, e.options.ImageMenu = open, menu
}

func (e *Editor) imageAt(point ui.Point) notedoc.ImageAttrs {
	if e.layout != nil && e.marked == "" && sameEditorDocument(e.layoutDoc, e.state.Doc) {
		if block, ok := e.layout.ImageAt(point); ok {
			return *e.state.Doc.Blocks[block].Image
		}
	}
	return notedoc.ImageAttrs{}
}

func (e *Editor) openImageAt(point ui.Point, clicks int) bool {
	open := e.options.OnOpenImage
	if open == nil || !(e.locked || e.options.KeepEditing && !e.bodyFocused || clicks >= 2) {
		return false
	}
	if attrs := e.imageAt(point); attrs.Src != "" {
		open(attrs)
		return true
	}
	return false
}

func (e *Editor) SelectedImage() (notedoc.ImageAttrs, bool) {
	start, end := e.state.Sel.Ordered()
	if start.Block == end.Block && start.Offset == 0 && end.Offset == 1 {
		if attrs := e.state.Doc.Blocks[start.Block].Image; attrs != nil {
			return *attrs, true
		}
	}
	return notedoc.ImageAttrs{}, false
}

func (e *Editor) AlignImage(align notedoc.ImageAlign) {
	if _, ok := e.SelectedImage(); ok {
		e.Edit(func(s notedoc.State) notedoc.State { return s.SetImageAlign(s.Sel.Head.Block, align) })
	}
}

func (e *Editor) DeleteImage() {
	if _, ok := e.SelectedImage(); ok {
		e.Edit(func(s notedoc.State) notedoc.State { return s.DeleteImage(s.Sel.Head.Block) })
	}
}

func (e *Editor) selectedImageHandle() (ui.Rect, bool) {
	if _, ok := e.SelectedImage(); !ok {
		return ui.Rect{}, false
	}
	return e.layout.ImageResizeHandle(e.state.Sel.Head.Block)
}

func (e *Editor) resizedImage() notedoc.State {
	s, r := e.state, e.resize
	if r == nil || r.width == 0 {
		return s
	}
	if s.Doc.Blocks[r.block].Image.Align == notedoc.AlignFull {
		s = s.SetImageAlign(r.block, notedoc.AlignLeft)
	}
	return s.SetImageWidth(r.block, r.width)
}

func (e *Editor) resizeImage(event ui.InputEvent, point ui.Point) bool {
	if e.resize == nil {
		if event.Kind != ui.InputPointerDown || event.Button != 0 || event.Clicks > 1 || e.options.KeepEditing && !e.bodyFocused {
			return false
		}
		handle, ok := e.selectedImageHandle()
		if !ok || !contains(handle, e.contentPoint(point)) {
			return false
		}
		block := e.state.Sel.Head.Block
		rect, _ := e.layout.ImageRect(block)
		e.resize = &editorImageResize{block: block, startX: point.X, startWidth: rect.W}
		e.Focus()
		return true
	}
	if event.Kind == ui.InputPointerMove || event.Kind == ui.InputPointerUp {
		r := e.resize
		delta := point.X - r.startX
		r.width = 0
		if delta != 0 {
			limit := min(1600, max(120, int(e.width)))
			r.width = min(limit, max(120, int(math.Round(float64(r.startWidth+delta)))))
		}
		if event.Kind == ui.InputPointerUp {
			next := e.resizedImage()
			e.resize = nil
			e.edit(next, notedoc.EditOther, event.Time)
		}
	}
	return true
}
