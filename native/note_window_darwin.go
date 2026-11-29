//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AppKit
#include <stdint.h>
uintptr_t canveppObserveNoteWindowBlur(uintptr_t window, uintptr_t callback);
void canveppStopObservingNoteWindowBlur(uintptr_t observer);
uint64_t canveppNoteWindowResidentBytes(void);
*/
import "C"

import (
	"runtime/cgo"

	"canvepp/native/internal/nsdesk"
)

func observeNoteWindowBlur(win *nsdesk.Window, fn func()) {
	window := win.NativeHandle()
	if window == 0 {
		return
	}
	handle := cgo.NewHandle(fn)
	observer := C.canveppObserveNoteWindowBlur(C.uintptr_t(window), C.uintptr_t(handle))
	win.OnClosed(func() {
		C.canveppStopObservingNoteWindowBlur(observer)
		handle.Delete()
	})
}

//export canveppNoteWindowBlur
func canveppNoteWindowBlur(handle C.uintptr_t) {
	cgo.Handle(handle).Value().(func())()
}

func noteWindowResidentBytes() uint64 {
	return uint64(C.canveppNoteWindowResidentBytes())
}
