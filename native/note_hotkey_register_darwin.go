//go:build canvepp_desktop

package main

import "github.com/nsgo-dev/nsgo/core"

func registerNoteHotkey(scope *core.Scope, key string, callback func()) *core.HotKey {
	return scope.RegisterExclusiveHotKey(key, callback)
}
