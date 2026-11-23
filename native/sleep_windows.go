package main

import "golang.org/x/sys/windows"

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")
var setThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")

const (
	esContinuous       = 0x80000000
	esSystemRequired   = 0x00000001
	esDisplayRequired  = 0x00000002
)

func beginPreventSleep() {
	setThreadExecutionState.Call(esContinuous | esSystemRequired | esDisplayRequired)
}

func endPreventSleep() {
	setThreadExecutionState.Call(esContinuous)
}
