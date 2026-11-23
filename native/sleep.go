package main

import "sync/atomic"

// preventSleep keeps the machine awake while at least one holder is active.
// The returned release function is idempotent.
var sleepHolders atomic.Int32

func preventSleep() func() {
	if sleepHolders.Add(1) == 1 {
		beginPreventSleep()
	}
	var released atomic.Bool
	return func() {
		if released.CompareAndSwap(false, true) && sleepHolders.Add(-1) == 0 {
			endPreventSleep()
		}
	}
}
