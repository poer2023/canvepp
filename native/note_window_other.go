//go:build (!darwin || !cgo) && !windows

package main

import "canvepp/native/internal/nsdesk"

func observeNoteWindowBlur(*nsdesk.Window, func()) {}
func noteWindowResidentBytes() uint64              { return 0 }
