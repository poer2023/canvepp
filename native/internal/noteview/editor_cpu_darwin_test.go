package noteview

import (
	"fmt"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Separate top-level tests give each document its own fresh AppKit process.
func TestNativeEditorSingleKeyCPU64KiB(t *testing.T) {
	fixture := editorFixtures()[0]
	measureEditorKeyCPU(t, fixture.name, fixture.source)
}

func TestNativeEditorSingleKeyCPU8KiB(t *testing.T) {
	fixture := editorFixtures()[1]
	measureEditorKeyCPU(t, fixture.name, fixture.source)
}

// measureEditorKeyCPU follows the R-1 interval from a native key through
// view settlement, with document resets outside the samples.
func measureEditorKeyCPU(t *testing.T, name, source string) {
	t.Helper()
	requireNativeEditorHost(t)
	var draft atomic.Pointer[string]
	want := "q" + source
	e := NewEditor(EditorOptions{Markdown: source, InitialSelection: SelectStart,
		OnChange: func(text string) { draft.Store(&text) }})
	start := time.Now()
	app := startEditorHost(t, e, nsgotest.Measure())
	mount := time.Since(start)
	app.Post(e.Focus)
	app.Settle()
	var cpu, elapsed []time.Duration
	const warmup, samples = 5, 30
	for i := range warmup + samples {
		app.Post(func() {
			e.undo(false)
			e.redraw()
		})
		app.Settle()
		before := editorCPUTime(t)
		start := time.Now()
		app.Key("q")
		duration, cpuTime := time.Since(start), editorCPUTime(t)-before
		if got := draft.Load(); got == nil || *got != want {
			t.Fatal("the native key did not reach the draft callback")
		}
		if i >= warmup {
			cpu = append(cpu, cpuTime)
			elapsed = append(elapsed, duration)
		}
	}
	p95 := editorP95(cpu)
	app.Mark(fmt.Sprintf("%s keys=%d startup=%s cpu-p95=%s elapsed-p95=%s", name, len(cpu), mount, p95, editorP95(elapsed)))
	if p95 > 8*time.Millisecond {
		t.Fatalf("single-key CPU p95 = %s, want at most 8 ms", p95)
	}
}

func editorCPUTime(t *testing.T) time.Duration {
	t.Helper()
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		t.Fatal(err)
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}
