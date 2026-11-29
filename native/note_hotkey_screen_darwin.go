package main

import (
	"math"

	"canvepp/native/internal/nsdesk"
	"github.com/ebitengine/purego/objc"
)

func quickNoteWorkArea() nsdesk.Rectangle {
	type point struct{ X, Y float64 }
	type rect struct{ Origin, Size point }
	screens := objc.ID(objc.GetClass("NSScreen")).Send(objc.RegisterName("screens"))
	if objc.Send[uint](screens, objc.RegisterName("count")) == 0 {
		return nsdesk.Screen.PrimaryDisplay().WorkArea
	}
	primary := screens.Send(objc.RegisterName("objectAtIndex:"), uint(0))
	frame := objc.Send[rect](primary, objc.RegisterName("frame"))
	mouse := objc.Send[point](objc.ID(objc.GetClass("NSEvent")), objc.RegisterName("mouseLocation"))
	return nsdesk.Screen.DisplayMatching(nsdesk.Rectangle{
		X: int(math.Floor(mouse.X - frame.Origin.X)), Y: int(math.Floor(frame.Origin.Y + frame.Size.Y - mouse.Y)),
		Width: 1, Height: 1,
	}).WorkArea
}

func (a *desktop) keepQuickNoteWorkspaceHidden() {
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	if a.win != nil && a.win.IsVisible() && objc.Send[bool](app, objc.RegisterName("isHidden")) {
		// NSGo unhides the application when focusing an ordinary window.
		a.win.Hide()
	}
}
