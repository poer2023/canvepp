package nsdesk

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	openClipboard           = user.NewProc("OpenClipboard")
	closeClipboard          = user.NewProc("CloseClipboard")
	emptyClipboard          = user.NewProc("EmptyClipboard")
	clipboardSequence       = user.NewProc("GetClipboardSequenceNumber")
	registerClipboardFormat = user.NewProc("RegisterClipboardFormatW")
	setClipboardData        = user.NewProc("SetClipboardData")
	getClipboardData        = user.NewProc("GetClipboardData")
	getActiveWindow         = user.NewProc("GetActiveWindow")
	kernel                  = windows.NewLazySystemDLL("kernel32.dll")
	globalAlloc             = kernel.NewProc("GlobalAlloc")
	globalLock              = kernel.NewProc("GlobalLock")
	globalUnlock            = kernel.NewProc("GlobalUnlock")
	globalSize              = kernel.NewProc("GlobalSize")
	globalFree              = kernel.NewProc("GlobalFree")
)

func clipFormat(value string) uintptr {
	valuePtr, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return 0
	}
	id, _, _ := registerClipboardFormat.Call(uintptr(unsafe.Pointer(valuePtr)))
	return id
}

func readCards() []byte {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if ok, _, _ := openClipboard.Call(0); ok == 0 {
		return nil
	}
	defer closeClipboard.Call()
	handle, _, _ := getClipboardData.Call(clipFormat(cardClipboardType))
	if handle == 0 {
		return nil
	}
	size, _, _ := globalSize.Call(handle)
	if size == 0 || size >= 4<<20 {
		return nil
	}
	ptr, _, _ := globalLock.Call(handle)
	if ptr == 0 {
		return nil
	}
	defer globalUnlock.Call(handle)
	// Portable data in a registered format can have allocator padding.
	raw := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(size))
	end := len(raw)
	for end > 0 && raw[end-1] == 0 {
		end--
	}
	return slices.Clone(raw[:end])
}

func writeCards(item CardClipboard, previous uint64) (uint64, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var owner uintptr
	if workspace != nil {
		owner = workspace.NativeHandle()
	}
	if owner == 0 {
		owner, _, _ = getActiveWindow.Call()
	}
	fail := errors.New("无法写入系统剪贴板")
	if owner == 0 {
		return 0, fail
	}
	if ok, _, _ := openClipboard.Call(owner); ok == 0 {
		return 0, fail
	}
	defer closeClipboard.Call()
	count, _, _ := clipboardSequence.Call()
	if previous != 0 && uint64(count) != previous {
		return 0, nil
	}
	if ok, _, _ := emptyClipboard.Call(); ok == 0 {
		return 0, fail
	}
	wide, _ := windows.UTF16FromString(strings.ReplaceAll(item.Text, "\x00", "\ufffd"))
	const unicodeText = 13
	if !writeClipFormat(unicodeText, unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(wide))), 2*len(wide))) ||
		!writeClipFormat(clipFormat(cardClipboardType), item.Graph) ||
		!writeClipFormat(clipFormat("PNG"), item.Image) {
		return 0, fail
	}
	count, _, _ = clipboardSequence.Call()
	return uint64(count), nil
}

func writeClipFormat(format uintptr, data []byte) bool {
	if len(data) == 0 {
		return true
	}
	if format == 0 {
		return false
	}
	const movableZeroed = 0x0042
	handle, _, _ := globalAlloc.Call(movableZeroed, uintptr(len(data)))
	if handle == 0 {
		return false
	}
	ptr, _, _ := globalLock.Call(handle)
	if ptr == 0 {
		globalFree.Call(handle)
		return false
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data)), data)
	globalUnlock.Call(handle)
	if ok, _, _ := setClipboardData.Call(format, handle); ok == 0 {
		globalFree.Call(handle)
		return false
	}
	return true
}
