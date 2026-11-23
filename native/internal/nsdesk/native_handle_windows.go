package nsdesk

import (
	"os"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var user = windows.NewLazySystemDLL("user32.dll")
var enum = user.NewProc("EnumWindows")
var text = user.NewProc("GetWindowTextW")
var process = user.NewProc("GetWindowThreadProcessId")

// NSGo owns the HWND. Explorer's preview handler and the browser dock need
// it for parenting, so match the exact title and this process.
type windowLookup struct {
	title  string
	pid    uint32
	handle uintptr
}

var findOwnedWindow = syscall.NewCallback(func(hwnd, context uintptr) uintptr {
	lookup := (*windowLookup)(unsafe.Pointer(context))
	var owner uint32
	process.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
	if owner != lookup.pid {
		return 1
	}
	var buf [1024]uint16
	n, _, _ := text.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n > 0 && windows.UTF16ToString(buf[:n]) == lookup.title {
		lookup.handle = hwnd
		return 0
	}
	return 1
})

func nativeWindow(title string) uintptr {
	lookup := windowLookup{title: title, pid: uint32(os.Getpid())}
	enum.Call(findOwnedWindow, uintptr(unsafe.Pointer(&lookup)))
	runtime.KeepAlive(&lookup)
	return lookup.handle
}

func displayID(s string) int64 {
	value, _ := strconv.ParseInt(s, 0, 64)
	return value
}

func hasWindowFocus(title string) bool {
	window := nativeWindow(title)
	return window != 0 && uintptr(windows.GetForegroundWindow()) == window
}
