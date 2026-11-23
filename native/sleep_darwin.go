//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#import <IOKit/pwr_mgt/IOPMLib.h>

static IOPMAssertionID canveppAssertion = 0;

static void canveppPreventSleep() {
	IOPMAssertionCreateWithName(CFSTR("PreventUserIdleSystemSleep"), kIOPMAssertionLevelOn, CFSTR("Canvepp 生成任务进行中"), &canveppAssertion);
}
static void canveppAllowSleep() {
	if (canveppAssertion) {
		IOPMAssertionRelease(canveppAssertion);
		canveppAssertion = 0;
	}
}
*/
import "C"

func beginPreventSleep() { C.canveppPreventSleep() }
func endPreventSleep()   { C.canveppAllowSleep() }
