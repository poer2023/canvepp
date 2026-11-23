//go:build canvepp_desktop

package nsview

import "github.com/nsgo-dev/nsgo/core"

func bindDesktopDrop(view *core.View, get func() Element, invalidate func()) {
	view.DataDropAllowed = func() bool { return get().dataDrop != nil }
	view.OnDataDrop = func(event core.DataDropEvent) {
		if accept := get().dataDrop; accept != nil {
			accept(ExternalDrop{event.Formats, Point{float32(event.PagePosition.X), float32(event.PagePosition.Y)}})
			invalidate()
		}
	}
}
