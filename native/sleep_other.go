//go:build !darwin && !windows

package main

func beginPreventSleep() {}
func endPreventSleep()   {}
