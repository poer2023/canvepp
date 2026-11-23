//go:build (!darwin || !cgo) && !windows

package main

func beginPreventSleep() {}
func endPreventSleep()   {}
