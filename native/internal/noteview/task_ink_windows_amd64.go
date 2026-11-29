package noteview

import (
	"math"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	ui "canvepp/native/internal/nsview"
	"golang.org/x/sys/windows"
)

var taskTextFactory = sync.OnceValue(func() *taskTextObject {
	iid := windows.GUID{Data1: 0xb859ee5a, Data2: 0xd838, Data3: 0x4b5b, Data4: [8]byte{0xa2, 0xe8, 0x1a, 0xdc, 0x7d, 0x93, 0xdb, 0x48}}
	var factory *taskTextObject
	hr, _, _ := windows.NewLazySystemDLL("dwrite.dll").NewProc("DWriteCreateFactory").Call(0,
		uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 {
		return nil
	}
	return factory
})

type taskTextObject struct{ vtable *[64]uintptr }

//go:uintptrescapes
func (o *taskTextObject) call(method int, args ...uintptr) bool {
	hr, _, _ := syscall.SyscallN(o.vtable[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(hr) >= 0
}

func taskInkBounds(text string, font ui.Font) (float32, float32, bool) {
	factory := taskTextFactory()
	if factory == nil {
		return 0, 0, false
	}
	name := font.Family
	switch name {
	case "":
		name = "Segoe UI"
	case "monospace":
		name = "Consolas"
	}
	// Match the application's normal one-line DirectWrite layout.
	family, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, 0, false
	}
	weight := font.Weight
	if weight == 0 {
		weight = 400
	}
	var italic uintptr
	if font.Italic {
		italic = 2 // DWRITE_FONT_STYLE_ITALIC
	}
	locale := uint16(0)
	var format *taskTextObject
	const createTextFormat, createTextLayout = 15, 18
	if !factory.call(createTextFormat, uintptr(unsafe.Pointer(family)), 0, uintptr(weight),
		italic, 5, uintptr(math.Float32bits(font.Size)), uintptr(unsafe.Pointer(&locale)), uintptr(unsafe.Pointer(&format))) {
		return 0, 0, false
	}
	runtime.KeepAlive(family)
	defer format.call(2) // Release
	format.call(5, 1)    // SetWordWrapping(DWRITE_WORD_WRAPPING_NO_WRAP)
	units := utf16.Encode([]rune(text))
	const extent = float32(4096)
	var layout *taskTextObject
	if !factory.call(createTextLayout, uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)),
		uintptr(unsafe.Pointer(format)), uintptr(math.Float32bits(extent)), uintptr(math.Float32bits(extent)), uintptr(unsafe.Pointer(&layout))) {
		return 0, 0, false
	}
	defer layout.call(2)
	var ink struct{ left, top, right, bottom float32 }
	const getOverhangMetrics = 61
	if !layout.call(getOverhangMetrics, uintptr(unsafe.Pointer(&ink))) {
		return 0, 0, false
	}
	top, bottom := -ink.top, extent+ink.bottom
	return top, bottom, bottom > top && bottom <= font.Size*2
}
