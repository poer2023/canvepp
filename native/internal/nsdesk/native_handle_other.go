//go:build !windows && !darwin

package nsdesk

func nativeWindow(string) uintptr { return 0 }
func hasWindowFocus(string) bool  { return false }
func displayID(string) int64      { return 0 }
