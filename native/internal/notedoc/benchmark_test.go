package notedoc

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	benchmarkBytes  = 64 * 1024
	benchmarkBlocks = 600
)

func benchmarkMarkdown() string {
	prefixes := [...]string{
		"# 标题 ", "- [ ] 任务 ", "  1. 列表 ", "**粗体** *斜体* ", "[链接](https://example.test) ",
		"`代码` ~~划掉~~ ", "段落 中文👩🏽‍💻和e\u0301 ",
	}
	blockBytes := (benchmarkBytes - benchmarkBlocks + 1) / benchmarkBlocks
	var text strings.Builder
	text.Grow(benchmarkBytes)
	for i := range benchmarkBlocks {
		if i != 0 {
			text.WriteByte('\n')
		}
		prefix := prefixes[i%len(prefixes)]
		text.WriteString(prefix)
		if i == benchmarkBlocks-1 {
			text.WriteString(strings.Repeat("x", benchmarkBytes-text.Len()))
		} else {
			text.WriteString(strings.Repeat("x", blockBytes-len(prefix)))
		}
	}
	return text.String()
}

func BenchmarkNote64KiB(b *testing.B) {
	markdown := benchmarkMarkdown()
	doc := Parse(markdown)
	if len(markdown) != benchmarkBytes || len(doc.Blocks) != benchmarkBlocks {
		b.Fatalf("unexpected benchmark fixture: %d bytes, %d blocks", len(markdown), len(doc.Blocks))
	}

	b.Run("InsertText", func(b *testing.B) {
		s := NewState(doc)
		states := make([]State, len(doc.Blocks))
		for i, block := range doc.Blocks {
			states[i] = s.WithSelection(caret(Pos{i, block.positionLen() / 2}))
		}
		var edited State
		var samples percentile
		i := 0
		b.ReportAllocs()
		for b.Loop() {
			start := time.Now()
			edited = states[i%len(states)].InsertText("字")
			samples.add(time.Since(start))
			i++
		}
		samples.report(b)
		if len(edited.Doc.PlainText()) != len(doc.PlainText())+len("字") {
			b.Fatal("typing did not add one character")
		}
	})

	b.Run("Markdown", func(b *testing.B) {
		var encoded string
		var samples percentile
		b.ReportAllocs()
		for b.Loop() {
			start := time.Now()
			encoded = doc.Markdown()
			samples.add(time.Since(start))
		}
		samples.report(b)
		if encoded != markdown {
			b.Fatal("encoded Markdown does not match the fixture")
		}
	})
}

// Keep a bounded sample for percentiles even when the benchmark runs for a
// long time. The sample includes operations across all 600 blocks.
type percentile struct {
	samples [4096]time.Duration
	count   int
}

func (p *percentile) add(elapsed time.Duration) {
	p.samples[p.count%len(p.samples)] = elapsed
	p.count++
}

func (p *percentile) report(b *testing.B) {
	samples := p.samples[:min(p.count, len(p.samples))]
	slices.Sort(samples)
	index := (95*len(samples)+99)/100 - 1
	b.ReportMetric(float64(samples[index])/float64(time.Millisecond), "p95-ms/op")
}
