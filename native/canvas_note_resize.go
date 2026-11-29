package main

import ui "canvepp/native/internal/nsview"

const (
	canvasNoteResizeGesture = "resize-note"
	canvasNoteHandleMinPx   = 48
	canvasNoteResizeHint    = "拖动调整大小"
	canvasNoteMinWidth      = 160
	canvasNoteMaxWidth      = 720
	canvasNoteMinHeight     = 120
	canvasNoteMaxHeight     = 960
)

type canvasNoteHandle struct {
	x, y          float32
	w, h          float32
	hitW, hitH    float32
	cursor        ui.Cursor
	width, height bool
}

// The corner wins ties where the fixed screen-space hit targets overlap.
var canvasNoteHandles = [...]canvasNoteHandle{
	{x: 1, y: 1, w: 8, h: 8, hitW: 16, hitH: 16, cursor: ui.CursorNwseResize, width: true, height: true},
	{x: 1, y: .5, w: 5, h: 14, hitW: 14, hitH: 22, cursor: ui.CursorColResize, width: true},
	{x: .5, y: 1, w: 14, h: 5, hitW: 22, hitH: 14, cursor: ui.CursorRowResize, height: true},
}

func (h canvasNoteHandle) rect(r ui.Rect, w, height float32) ui.Rect {
	return ui.Rect{X: r.X + r.W*h.x - w/2, Y: r.Y + r.H*h.y - height/2, W: w, H: height}
}

func (e *Editor) canvasNoteResizeRect(pixelRatio float32) (*Node, ui.Rect) {
	if len(e.Selection) != 1 {
		return nil, ui.Rect{}
	}
	for id := range e.Selection {
		n := e.Node(id)
		if n == nil || !n.isNote() || e.positionLocked(n) {
			break
		}
		q := nodeRect(*n, e.Assets)
		z := float32(e.View.Zoom)
		r := ui.Rect{X: float32(e.View.X) + float32(q.X)*z, Y: float32(e.View.Y) + float32(q.Y)*z, W: float32(q.W) * z, H: float32(q.H) * z}
		if min(r.W, r.H)*max(1, pixelRatio) >= canvasNoteHandleMinPx {
			return n, r
		}
	}
	return nil, ui.Rect{}
}

func (a *desktop) hitCanvasNoteHandle(p Point) (*Node, *canvasNoteHandle) {
	n, r := a.editor.canvasNoteResizeRect(a.pixelRatio)
	if n == nil {
		return nil, nil
	}
	var closest *canvasNoteHandle
	var nearest float32
	x, y := float32(p.X), float32(p.Y)
	for i := range canvasNoteHandles {
		handle := &canvasNoteHandles[i]
		dx, dy := x-(r.X+r.W*handle.x), y-(r.Y+r.H*handle.y)
		if dx < -handle.hitW/2 || dx > handle.hitW/2 || dy < -handle.hitH/2 || dy > handle.hitH/2 {
			continue
		}
		if distance := dx*dx + dy*dy; closest == nil || distance < nearest {
			closest, nearest = handle, distance
		}
	}
	return n, closest
}

func (a *desktop) canvasNoteResizeCursor(box ui.Element) (*canvasNoteHandle, bool) {
	if e := a.noteResizeEditor; e != nil {
		return e.noteResize.handle, false
	}
	if a.gesture == "" && !a.space && !a.textPlacing {
		if x, y, hovered := box.PointerPosition(); hovered {
			_, handle := a.hitCanvasNoteHandle(Point{float64(x), float64(y)})
			return handle, handle != nil
		}
	}
	return nil, false
}

func (e *Editor) paintCanvasNoteHandles(p *ui.Painter, canvas ui.Rect) {
	n, r := e.canvasNoteResizeRect(p.Scale())
	if n == nil {
		return
	}
	r.X, r.Y = r.X+canvas.X, r.Y+canvas.Y
	t := p.Theme()
	for _, handle := range canvasNoteHandles {
		rect := handle.rect(r, handle.w, handle.h)
		p.Fill(rect, t.Background, 1)
		p.Stroke(rect, t.Text, 1, 1)
	}
}

type canvasNoteResize struct {
	id              string
	handle          *canvasNoteHandle
	original, start Point
	zoom            float64
}

func (a *desktop) beginCanvasNoteResize(p Point) bool {
	n, handle := a.hitCanvasNoteHandle(p)
	if handle == nil {
		return false
	}
	e := a.editor
	q := nodeRect(*n, e.Assets)
	e.noteResize = canvasNoteResize{id: n.ID, handle: handle, original: n.NoteSize, start: Point{q.W, q.H}, zoom: e.View.Zoom}
	a.noteResizeEditor, a.gesture = e, canvasNoteResizeGesture
	return true
}

func (a *desktop) resizeCanvasNoteInput(ev ui.InputEvent, p Point) bool {
	switch ev.Kind {
	case ui.InputPointerMove:
		a.pointer = p
		e := a.noteResizeEditor
		r := e.noteResize
		n := e.Node(r.id)
		if n == nil || !n.isNote() || e.positionLocked(n) {
			a.endCanvasNoteResize(false)
			return true
		}
		size := r.original
		if dx := p.X - a.start.X; r.handle.width && dx != 0 {
			size.X = min(canvasNoteMaxWidth, max(canvasNoteMinWidth, r.start.X+dx/r.zoom))
		}
		if dy := p.Y - a.start.Y; r.handle.height && dy != 0 {
			size.Y = min(canvasNoteMaxHeight, max(canvasNoteMinHeight, r.start.Y+dy/r.zoom))
		}
		n.NoteSize = size
	case ui.InputPointerUp:
		if ev.Button == 0 {
			a.pointer = p
			a.endCanvasNoteResize(true)
		}
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape {
			a.endCanvasNoteResize(false)
		}
	}
	return true
}

func (a *desktop) endCanvasNoteResize(commit bool) {
	e := a.noteResizeEditor
	a.noteResizeEditor, a.gesture = nil, ""
	r := e.noteResize
	e.noteResize = canvasNoteResize{}
	n := e.Node(r.id)
	if n == nil || !n.isNote() {
		return
	}
	updated := *n
	n.NoteSize = r.original
	if commit && !e.positionLocked(n) && updated.NoteSize != r.original {
		if err := e.Edit(updated); err != nil {
			a.message(err.Error())
		}
	}
}

// Saves triggered by other canvas activity must capture the committed size.
func (e *Editor) canvasGraphSnapshot() Graph {
	g := cloneGraph(e.Project.Graph)
	g.View = e.View
	if i, ok := e.index[e.noteResize.id]; e.noteResize.handle != nil && ok {
		g.Nodes[i].NoteSize = e.noteResize.original
	}
	return g
}
