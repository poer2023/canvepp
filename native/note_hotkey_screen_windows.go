package main

import (
	"unsafe"

	"canvepp/native/internal/nsdesk"
	"golang.org/x/sys/windows"
)

var noteHotkeyUser32 = windows.NewLazySystemDLL("user32.dll")
var noteHotkeyCursor = noteHotkeyUser32.NewProc("GetCursorPos")
var noteHotkeyMonitor = noteHotkeyUser32.NewProc("MonitorFromRect")
var noteHotkeyMonitorInfo = noteHotkeyUser32.NewProc("GetMonitorInfoW")

func quickNoteWorkArea() nsdesk.Rectangle {
	type coords struct{ Left, Top, Right, Bottom int32 }
	var pointer struct{ X, Y int32 }
	if ok, _, _ := noteHotkeyCursor.Call(uintptr(unsafe.Pointer(&pointer))); ok != 0 {
		r := coords{pointer.X, pointer.Y, pointer.X + 1, pointer.Y + 1}
		monitor, _, _ := noteHotkeyMonitor.Call(uintptr(unsafe.Pointer(&r)), 2)
		var info struct {
			Size          uint32
			Monitor, Work coords
			Flags         uint32
			Device        [32]uint16
		}
		info.Size = uint32(unsafe.Sizeof(info))
		if ok, _, _ := noteHotkeyMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			id := windows.UTF16ToString(info.Device[:])
			for _, d := range nsdesk.ApplicationScope().Env().Displays() {
				if id == d.ID {
					f := d.VisibleFrame
					return nsdesk.Rectangle{X: int(f.Origin.X), Y: int(f.Origin.Y),
						Width: int(f.Size.Width), Height: int(f.Size.Height)}
				}
			}
		}
	}
	return nsdesk.Screen.PrimaryDisplay().WorkArea
}
