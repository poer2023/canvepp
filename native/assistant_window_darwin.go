//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AppKit
#include <stdint.h>
void canveppPrepareAssistantWindow(uintptr_t handle);
*/
import "C"

import "canvepp/native/internal/nsdesk"

func prepareAssistantWindow(win *nsdesk.Window) {
	C.canveppPrepareAssistantWindow(C.uintptr_t(win.NativeHandle()))
}
