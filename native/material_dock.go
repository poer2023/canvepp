package main

import (
	ui "canvepp/native/internal/nsview"
)

// A typed, same-window transfer keeps the original material and the read
// operation together. The receiver chooses the destination when released.
type materialDrag struct{ place func(*Editor, Point) }

func (a *desktop) canvasMaterialDrop(c *ui.Context, box ui.Element, e *Editor) {
	if value, ok := ui.Drop[materialDrag](box); ok {
		x, y, _ := box.PointerPosition()
		value.place(e, e.World(Point{float64(x), float64(y)}))
	}
	if _, ok := ui.DragOver[materialDrag](box); ok {
		box.Border(1, c.Theme().TextMuted)
	}
	m := a.materials
	if m == nil || a.dock.active != dockPinterest || m.showNativePins || m.web == nil {
		return
	}
	box.OnDataDrop(func(drop ui.ExternalDrop) {
		r := box.Bounds()
		at := e.World(Point{float64(drop.At.X - r.X), float64(drop.At.Y - r.Y)})
		if pin, ok := pinFromNavigation(m.web.currentURL, drop.Formats["text/plain"], true); ok {
			a.importPinInto(e, at, pin.Image, pin.Pin, pin.Name)
			return
		}
		data := make(map[string][]byte, len(drop.Formats))
		for format, content := range drop.Formats {
			data[format] = []byte(content)
		}
		a.importBrowserPin(e, at, browserPin(data))
	})
}
