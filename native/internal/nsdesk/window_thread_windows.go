//go:build windows && canvepp_desktop

package nsdesk

func (w *Window) WithNative(fn func(uintptr)) { w.window.WithNative(fn) }
