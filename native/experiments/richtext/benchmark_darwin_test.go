package richtext

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	rich "github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const noteBytes = 64 << 10

var fixtures64KiB = []struct{ name, separator string }{{"single-paragraph", " "}, {"many-paragraphs", "\n\n"}}

func source64KiB(separator string) string {
	// Finish with content so the fixture is exactly 64 KiB.
	chunk := "中文画布 text edits glyphs and selection. " + strings.Repeat("note ", 15) + "text" + separator
	count := (noteBytes - 1) / len(chunk)
	return strings.Repeat(chunk, count) + strings.Repeat("x", noteBytes-count*len(chunk))
}

func Benchmark64KiB(b *testing.B) {
	for _, fixture := range fixtures64KiB {
		source := source64KiB(fixture.separator)
		if len(source) != noteBytes {
			b.Fatal("incorrect fixture length")
		}
		b.Run(fixture.name+"/transaction", func(b *testing.B) {
			session, err := newSession(source, nil)
			if err != nil {
				b.Fatal(err)
			}
			original := session.State().Doc
			measure(b, nil, func(insert bool) {
				tr := session.State().Tr()
				if insert {
					tr.InsertText("q", 1, 1)
				} else {
					tr.Delete(1, 2)
				}
				if err := session.Apply(tr); err != nil {
					b.Fatal(err)
				}
			})
			if b.N%2 != 0 && session.State().Doc.FirstChild().TextContent()[0] != 'q' || b.N%2 == 0 && !session.State().Doc.Eq(original) {
				b.Fatal("transaction was not applied")
			}
		})
		b.Run(fixture.name+"/headless-key", func(b *testing.B) {
			app, session, _ := startProbe(b, source, 1000, 680, core.OSMacOS, false, nil)
			app.Focus(field)
			app.Settle()
			size := session.State().Doc.Content.Size
			prepare := func() { resetFirstCharacter(app, session, size) }
			measure(b, prepare, func(bool) { app.Key("q") })
			if got := session.State().Doc.Content.Size; got != size+1 {
				b.Fatalf("keyboard edit did not reach the document: size=%d want=%d", got, size+1)
			}
		})
	}
}

// TestNativeKeyCPU measures the process, including AppKit's text layout and
// drawing. The endpoint is the target harness's settle after a single key.
func TestNativeKeyCPU(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit rendering")
	}
	type fixture struct{ name, source string }
	fixtures := []fixture{{"short-control", "中文画布 text edits glyphs and selection."}}
	for _, shape := range fixtures64KiB {
		fixtures = append(fixtures, fixture{shape.name, source64KiB(shape.separator)})
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			app, session, _ := startProbe(t, fixture.source, 1000, 680, core.OSMacOS, false, nil, nsgotest.Measure())
			app.Focus(field)
			var size int
			app.Post(func() { size = session.State().Doc.Content.Size })
			app.Settle()
			var cpu, elapsed []time.Duration
			for i := range 35 {
				resetFirstCharacter(app, session, size)
				before := processCPU(t)
				start := time.Now()
				app.Key("q")
				duration, cpuTime := time.Since(start), processCPU(t)-before
				var edited int
				app.Post(func() { edited = session.State().Doc.Content.Size })
				app.Settle()
				if edited != size+1 {
					t.Fatalf("native key did not update the document: size=%d want=%d", edited, size+1)
				}
				if i >= 5 {
					cpu = append(cpu, cpuTime)
					elapsed = append(elapsed, duration)
				}
			}
			app.Mark(fmt.Sprintf("%s keys=%d cpu-p95-ms/key=%.3f elapsed-p95-ms/key=%.3f", fixture.name, len(cpu), p95ms(cpu), p95ms(elapsed)))
		})
	}
}

func resetFirstCharacter(app *nsgotest.App, session *rich.Session, size int) {
	app.Post(func() {
		state := session.State()
		tr := state.Tr()
		if state.Doc.Content.Size == size+1 {
			tr.Delete(1, 2)
		}
		tr.SetSelection(rich.TextSelectionAt(tr.Doc, 1, 1))
		session.Dispatch(tr)
	})
	app.Settle()
}

func measure(b *testing.B, prepare func(), key func(insert bool)) {
	for range 5 {
		if prepare == nil {
			key(true)
			key(false)
		} else {
			prepare()
			key(true)
		}
	}
	var cpu, elapsed []time.Duration
	for i := 0; b.Loop(); i++ {
		if prepare != nil {
			b.StopTimer()
			prepare()
			b.StartTimer()
		}
		before := processCPU(b)
		start := time.Now()
		key(i%2 == 0)
		elapsed = append(elapsed, time.Since(start))
		cpu = append(cpu, processCPU(b)-before)
	}
	b.ReportMetric(p95ms(cpu), "cpu-p95-ms/key")
	b.ReportMetric(p95ms(elapsed), "elapsed-p95-ms/key")
}

func p95ms(samples []time.Duration) float64 {
	slices.Sort(samples)
	return float64(samples[(95*len(samples)+99)/100-1]) / float64(time.Millisecond)
}

func processCPU(b testing.TB) time.Duration {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		b.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}
