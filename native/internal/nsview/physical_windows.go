package nsview

import "golang.org/x/sys/windows"

var getAsyncKeyState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")

func physicalDown(key uintptr) bool {
	value, _, _ := getAsyncKeyState.Call(key)
	return value&0x8000 != 0
}
func spacePressed() bool  { return physicalDown(0x20) }
func middlePressed() bool { return physicalDown(0x04) }
