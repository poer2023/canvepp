//go:build darwin && cgo

package nsdesk

/*
#cgo LDFLAGS: -framework AppKit
#include <stdint.h>
#include <stdlib.h>
uint64_t canveppClipboardWrite(const char *, int, const void *, int, const void *, int, uint64_t);
void *canveppClipboardRead(int *);
*/
import "C"

import (
	"errors"
	"unsafe"
)

func writeCards(item CardClipboard, previous uint64) (uint64, error) {
	text := []byte(item.Text)
	count := C.canveppClipboardWrite(
		(*C.char)(unsafe.Pointer(unsafe.SliceData(text))), C.int(len(text)),
		unsafe.Pointer(unsafe.SliceData(item.Graph)), C.int(len(item.Graph)),
		unsafe.Pointer(unsafe.SliceData(item.Image)), C.int(len(item.Image)), C.uint64_t(previous),
	)
	if count == 0 && previous == 0 {
		return 0, errors.New("无法写入系统剪贴板")
	}
	return uint64(count), nil
}

func readCards() []byte {
	var n C.int
	data := C.canveppClipboardRead(&n)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, n)
}
