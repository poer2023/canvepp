//go:build windows && !canvepp_desktop

package nsdesk

func (w *Window) WithNative(fn func(uintptr)) { fn(w.NativeHandle()) }
