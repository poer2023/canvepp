package noteview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
)

func editorFixtures() []struct{ name, source string } {
	const phrase = "中文画布 mixed Latin text and selection. note editor wraps this line. "
	var many strings.Builder
	for i := range 600 {
		if i > 0 {
			many.WriteByte('\n')
		}
		fmt.Fprintf(&many, "%03d %s", i, phrase)
		// Account for the block separator in the fixture size.
		end := ((i + 1) * (64 << 10)) / 600
		many.WriteString(strings.Repeat("x", end-many.Len()))
	}
	long := strings.Repeat(phrase, (8<<10)/len(phrase))
	long += strings.Repeat("x", (8<<10)-len(long))
	return []struct{ name, source string }{{"64KiB-600-blocks", many.String()}, {"8KiB-single-block", long}}
}

func editorP95(samples []time.Duration) time.Duration {
	slices.Sort(samples)
	return samples[(95*len(samples)+99)/100-1]
}

func BenchmarkEditorSingleKey(b *testing.B) {
	for _, fixture := range editorFixtures() {
		b.Run(fixture.name, func(b *testing.B) {
			var draft string
			e := editorForTest(EditorOptions{Markdown: fixture.source, InitialSelection: SelectStart,
				OnChange: func(text string) { draft = text }})
			style := DefaultStyle(ui.LightTheme())
			reflow := func() { e.reflow(320, 250, style, layoutTestWidth) }
			reflow()
			at := time.Unix(1, 0)
			var samples [4096]time.Duration
			for i := 0; b.Loop(); i++ {
				b.StopTimer()
				e.undo(false)
				reflow()
				b.StartTimer()
				start := time.Now()
				e.typeText("q", false, at)
				reflow()
				_ = e.plain()
				samples[i%len(samples)] = time.Since(start)
			}
			if draft != "q"+fixture.source {
				b.Fatal("the single key did not reach the draft callback")
			}
			b.ReportMetric(float64(editorP95(samples[:min(b.N, len(samples))]))/float64(time.Millisecond), "p95-ms/key")
		})
	}
}
