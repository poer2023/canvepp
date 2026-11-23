package nsdesk

import (
	"github.com/ebitengine/purego/objc"
)

func nativeWindow(title string) uintptr {
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	windows := app.Send(objc.RegisterName("windows"))
	count := objc.Send[uint](windows, objc.RegisterName("count"))
	for i := range count {
		window := windows.Send(objc.RegisterName("objectAtIndex:"), i)
		name := window.Send(objc.RegisterName("title"))
		if objc.Send[string](name, objc.RegisterName("UTF8String")) == title {
			return uintptr(window)
		}
	}
	return 0
}

func hasWindowFocus(title string) bool {
	window := objc.ID(nativeWindow(title))
	return window != 0 && objc.Send[bool](window, objc.RegisterName("isKeyWindow"))
}
func displayID(string) int64 { return 0 }
