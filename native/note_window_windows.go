package main

import (
	"sync"
	"syscall"
	"unsafe"

	"canvepp/native/internal/nsdesk"
	"golang.org/x/sys/windows"
)

var noteWindowSubclass = windows.NewLazySystemDLL("comctl32.dll")
var addNoteWindowSubclass = noteWindowSubclass.NewProc("SetWindowSubclass")
var removeNoteWindowSubclass = noteWindowSubclass.NewProc("RemoveWindowSubclass")
var defaultNoteWindowSubclass = noteWindowSubclass.NewProc("DefSubclassProc")
var noteWindowBlurHandlers sync.Map
var noteWindowSubclassCallback uintptr

func init() { noteWindowSubclassCallback = syscall.NewCallback(noteWindowMessage) }

func observeNoteWindowBlur(win *nsdesk.Window, fn func()) {
	win.WithNative(func(hwnd uintptr) {
		if hwnd != 0 {
			if ok, _, _ := addNoteWindowSubclass.Call(hwnd, noteWindowSubclassCallback, 1, 0); ok != 0 {
				noteWindowBlurHandlers.Store(hwnd, fn)
			}
		}
	})
}

func noteWindowMessage(hwnd, message, wParam, lParam, id, _ uintptr) uintptr {
	const (
		wmActivate  = 0x0006
		wmNCDestroy = 0x0082
	)
	if message == wmNCDestroy {
		noteWindowBlurHandlers.Delete(hwnd)
		removeNoteWindowSubclass.Call(hwnd, noteWindowSubclassCallback, id)
	}
	result, _, _ := defaultNoteWindowSubclass.Call(hwnd, message, wParam, lParam)
	if message == wmActivate && wParam&0xffff == 0 {
		if fn, ok := noteWindowBlurHandlers.Load(hwnd); ok {
			fn.(func())()
		}
	}
	return result
}

var noteWindowMemoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

func noteWindowResidentBytes() uint64 {
	// PROCESS_MEMORY_COUNTERS uses SIZE_T for all fields after PageFaultCount.
	var memory struct {
		size, pageFaultCount                                     uint32
		peakWorkingSet, workingSet, quotaPeakPaged, quotaPaged   uintptr
		quotaPeakNonPaged, quotaNonPaged, pagefile, peakPagefile uintptr
	}
	memory.size = uint32(unsafe.Sizeof(memory))
	result, _, _ := noteWindowMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&memory)), uintptr(memory.size))
	if result == 0 {
		return 0
	}
	return uint64(memory.workingSet)
}
