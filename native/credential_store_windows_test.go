package main

import (
	"runtime"
	"testing"
	"time"

	"canvepp/native/internal/nsdesk"
)

// The platform vault belongs to a running NSGo application. Mount the same
// store used by the desktop before exercising credentials across two processes.
func openTestCredentialStore(t *testing.T) {
	t.Helper()
	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		nsdesk.Run("canvepp-windows-credential-fixture", func() { close(ready) })
	}()
	select {
	case <-ready:
	case <-done:
		t.Fatal("the credential fixture exited before mounting the Windows vault")
	case <-time.After(5 * time.Second):
		t.Fatal("the credential fixture did not mount the Windows vault")
	}
	t.Cleanup(func() {
		nsdesk.ApplicationScope().Post(nsdesk.Quit)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the credential fixture did not exit")
		}
	})
}
