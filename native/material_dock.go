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
	box.OnDataDrop(func(drop ui.ExternalDrop) {
		r := box.Bounds()
		at := e.World(Point{float64(drop.At.X - r.X), float64(drop.At.Y - r.Y)})
		if m := a.materials; a.dockVisible() && a.dock.active == dockPinterest && m != nil && !m.showNativePins && m.web != nil {
			if pin, ok := pinFromNavigation(m.web.currentURL, drop.Formats["text/plain"], true); ok {
				a.importPinInto(e, at, pin.Image, pin.Pin, pin.Name)
				return
			}
		}
		a.importBrowserPin(e, at, browserPin(drop.Formats))
	})
}
