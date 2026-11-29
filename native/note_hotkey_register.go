//go:build !darwin || !canvepp_desktop

package main

import (
	"runtime"

	"github.com/nsgo-dev/nsgo/core"
)

func registerNoteHotkey(scope *core.Scope, key string, callback func()) *core.HotKey {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return scope.RegisterHotKey(key, callback)
	}
	return nil
}
