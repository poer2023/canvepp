package noteview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func layoutTestStyle() Style {
	style := DefaultStyle(ui.LightTheme())
	style.Body = ui.Font{Family: "test", Size: 10, LineHeight: 2, Weight: 400}
	style.HeadingSizes = [3]float32{20, 16, 12}
	return style
}

func layoutTestWidth(text string, font ui.Font) float32 {
	return float32(utf8.RuneCountInString(text)) * font.Size / 2
}

func layoutTestParagraph(text string) notedoc.Block {
	return notedoc.Block{Runs: []notedoc.Run{{Text: text}}}
}

func layoutTestRows(block *blockLayout) []string {
	out := make([]string, 0, len(block.rows))
	for _, row := range block.rows {
		var text strings.Builder
		for _, part := range row.fragments {
			text.WriteString(part.text)
		}
		out = append(out, text.String())
	}
	return out
}

func TestLayoutSnapshot(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{
		{Kind: notedoc.Heading, Level: 1, Runs: []notedoc.Run{{Text: "H1"}}},
		{Kind: notedoc.Heading, Level: 2, Runs: []notedoc.Run{{Text: "H2"}}},
		{Kind: notedoc.Heading, Level: 3, Runs: []notedoc.Run{{Text: "H3"}}},
		{Kind: notedoc.Ordered, Runs: []notedoc.Run{{Text: "one"}}},
		{Kind: notedoc.Ordered, Level: 1, Runs: []notedoc.Run{{Text: "nested"}}},
		{Kind: notedoc.Ordered, Level: 1, Runs: []notedoc.Run{{Text: "again"}}},
		{Kind: notedoc.Ordered, Runs: []notedoc.Run{{Text: "two"}}},
		{Kind: notedoc.Bullet, Level: 1, Runs: []notedoc.Run{{Text: "bullet"}}},
		{Kind: notedoc.Task, Level: 1, Checked: true, Runs: []notedoc.Run{{Text: "done"}}},
		{Kind: notedoc.Task, Runs: []notedoc.Run{{Text: "open"}}},
		{},
		{Kind: notedoc.Ordered, Runs: []notedoc.Run{{Text: "reset"}}},
		{Runs: []notedoc.Run{
			{Text: "a "},
			{Text: "b ", Marks: notedoc.Bold},
			{Text: "i ", Marks: notedoc.Italic},
			{Text: "s ", Marks: notedoc.Strike},
			{Text: "code ", Marks: notedoc.Code},
			{Text: "link", Marks: notedoc.Bold | notedoc.Italic, Link: "https://example.test"},
		}},
	}}
	l := new(Cache).Layout(doc, 120, layoutTestStyle(), nil, layoutTestWidth)
	var got strings.Builder
	for _, block := range l.blocks {
		fmt.Fprintf(&got, "y=%g h=%g", block.y, block.lineHeight)
		if block.marker.text != "" {
			fmt.Fprintf(&got, " marker=%s@%g", block.marker.text, block.marker.x)
		}
		if block.checkbox.W > 0 {
			fmt.Fprintf(&got, " task=%v, %v", block.checkbox, block.checked)
		}
		for _, row := range block.rows {
			fmt.Fprintf(&got, "\n  x=%g", row.stops[0].x)
			for _, part := range row.fragments {
				fmt.Fprintf(&got, " %q@%g/%g", part.text, part.x, part.font.Size)
				if part.font.Weight >= 700 {
					got.WriteByte('B')
				}
				if part.font.Italic {
					got.WriteByte('I')
				}
				if part.marks&notedoc.Strike != 0 {
					got.WriteByte('S')
				}
				if part.font.Family == "monospace" {
					got.WriteByte('M')
				}
				if part.link != "" {
					fmt.Fprintf(&got, ":%s", part.link)
				}
			}
		}
		got.WriteByte('\n')
	}
	want := `y=0 h=40
  x=0 "H1"@0/20B
y=44 h=32
  x=0 "H2"@0/16B
y=80 h=24
  x=0 "H3"@0/12B
y=108 h=20 marker=1.@0
  x=16 "one"@16/10
y=132 h=20 marker=1.@16
  x=32 "nested"@32/10
y=156 h=20 marker=2.@16
  x=32 "again"@32/10
y=180 h=20 marker=2.@0
  x=16 "two"@16/10
y=204 h=20 marker=•@16
  x=27 "bullet"@27/10
y=228 h=20 task={16 4 12 12}, true
  x=34 "done"@34/10
y=252 h=20 task={0 4 12 12}, false
  x=18 "open"@18/10
y=276 h=20
  x=0
y=300 h=20 marker=1.@0
  x=16 "reset"@16/10
y=324 h=20
  x=0 "a "@0/10 "b "@10/10B "i "@20/10I "s "@30/10S "code "@40/10M "link"@65/10BI:https://example.test
`
	if got.String() != want || l.Height() != 344 {
		t.Fatalf("height %g, snapshot:\n%s", l.Height(), got.String())
	}
}

func TestWrap(t *testing.T) {
	for _, test := range []struct {
		name  string
		width float32
		runs  []notedoc.Run
		want  []string
	}{
		{"Chinese", 15, []notedoc.Run{{Text: "你好，世界！"}}, []string{"你好，", "世界！"}},
		{"EmojiAndCombining", 10, []notedoc.Run{{Text: "👩‍💻e\u0301🇨🇳"}}, []string{"👩‍💻", "e\u0301", "🇨🇳"}},
		{"GraphemeSpansMarks", 5, []notedoc.Run{{Text: "e"}, {Text: "\u0301", Marks: notedoc.Italic}, {Text: "x"}}, []string{"e\u0301", "x"}},
		{"LongWord", 15, []notedoc.Run{{Text: "abcdefghij"}}, []string{"abc", "def", "ghi", "j"}},
		{"WordSpansMarks", 30, []notedoc.Run{{Text: "cat do"}, {Text: "gs", Marks: notedoc.Bold}}, []string{"cat ", "dogs"}},
		{"ZeroWidth", 0, []notedoc.Run{{Text: "ab"}}, []string{"a", "b"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			l := new(Cache).Layout(notedoc.Doc{Blocks: []notedoc.Block{{Runs: test.runs}}}, test.width, layoutTestStyle(), nil, layoutTestWidth)
			got := layoutTestRows(l.blocks[0].blockLayout)
			if !slices.Equal(got, test.want) {
				t.Fatalf("lines %q, want %q", got, test.want)
			}
		})
	}
}

func TestWrapMeasuresMixedFontsAndKeepsFirstOverflow(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{{Runs: []notedoc.Run{{Text: "abc"}, {Text: "xy", Marks: notedoc.Bold}}}}}
	measure := func(text string, font ui.Font) float32 {
		switch text {
		case "ab":
			return 20
		case "abc":
			return 9
		}
		width := layoutTestWidth(text, font)
		if font.Weight >= 700 {
			width *= 2
		}
		return width
	}
	l := new(Cache).Layout(doc, 19, layoutTestStyle(), nil, measure)
	got := layoutTestRows(l.blocks[0].blockLayout)
	if want := []string{"a", "bc", "x", "y"}; !slices.Equal(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
}

func TestCacheKeepsExactPrefixWidthsAcrossSingleCharacterEdits(t *testing.T) {
	var cache Cache
	style := layoutTestStyle()
	initial := notedoc.Doc{Blocks: []notedoc.Block{layoutTestParagraph("abcd"), layoutTestParagraph("other")}}
	cache.Layout(initial, 20, style, nil, layoutTestWidth)
	edited := notedoc.Doc{Blocks: []notedoc.Block{layoutTestParagraph("abcx"), layoutTestParagraph("other")}}
	var measured []string
	measure := func(text string, font ui.Font) float32 {
		measured = append(measured, text)
		return layoutTestWidth(text, font)
	}
	l := cache.Layout(edited, 20, style, nil, measure)
	if !slices.Equal(measured, []string{"abcx"}) || l.CaretRect(Caret{Pos: layoutTestPos(0, 4)}).X != 20 {
		t.Fatalf("edited block measured %q, want only the new prefix", measured)
	}
}

func TestCacheReusesBlocksAndRepositionsFollowingGeometry(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{layoutTestParagraph("abc"), layoutTestParagraph("def"), layoutTestParagraph("ghi")}}
	style := layoutTestStyle()
	var measured []string
	measure := func(text string, font ui.Font) float32 {
		measured = append(measured, text)
		return layoutTestWidth(text, font)
	}
	var cache Cache
	first := cache.Layout(doc, 20, style, nil, measure)
	measured = nil
	doc.Blocks[1].Runs[0].Text = "123456789"
	edited := cache.Layout(doc, 20, style, nil, measure)
	for _, text := range measured {
		if strings.ContainsAny(text, "abcdefghi") {
			t.Fatalf("remeasured unchanged %q", text)
		}
	}
	if edited.blocks[0].blockLayout != first.blocks[0].blockLayout || edited.blocks[2].blockLayout != first.blocks[2].blockLayout {
		t.Fatal("layout of an unchanged block was replaced")
	}
	if edited.Height()-first.Height() != 40 || edited.blocks[2].y-first.blocks[2].y != 40 {
		t.Fatalf("height and downstream geometry should advance by two rows: %g %g", edited.Height(), edited.blocks[2].y)
	}
	measured = nil
	if repeated := cache.Layout(doc, 20, style, nil, measure); repeated != edited || len(measured) != 0 {
		t.Fatal("repeat layout should reuse measurements and geometry")
	}
	doc.Blocks = slices.Insert(doc.Blocks, 1, notedoc.Block{})
	inserted := cache.Layout(doc, 20, style, nil, measure)
	if inserted.blocks[3].blockLayout != edited.blocks[2].blockLayout || len(measured) != 0 {
		t.Fatal("shifting blocks should reuse their measurements")
	}
	style.Colors = DefaultStyle(ui.DarkTheme()).Colors
	dark := cache.Layout(doc, 20, style, nil, measure)
	if dark.colors == inserted.colors || dark.blocks[3].blockLayout != inserted.blocks[3].blockLayout || len(measured) != 0 {
		t.Fatal("changing palette should recolor the snapshot without reflow")
	}
	style.Scale = 2
	scaled := cache.Layout(doc, 40, style, nil, measure)
	if scaled.Height() != 2*dark.Height() || scaled.caretWidth != 2*dark.caretWidth || len(measured) == 0 {
		t.Fatal("scaling width and style together should scale geometry and remeasure text")
	}
}

func benchmarkDocument() notedoc.Doc {
	var doc notedoc.Doc
	for i := range 600 {
		text := fmt.Sprintf("Block %03d 北京 👩‍💻 %s", i, strings.Repeat("wrap word ", 10))
		length := 65536 / 600
		if i < 65536%600 {
			length++
		}
		doc.Blocks = append(doc.Blocks, notedoc.Block{Runs: []notedoc.Run{
			{Text: text[:16], Marks: notedoc.Bold},
			{Text: text[16 : length-12]},
			{Text: text[length-12 : length], Marks: notedoc.Italic | notedoc.Code},
		}})
	}
	return doc
}

func BenchmarkLayout64KiB(b *testing.B) {
	for _, incremental := range []bool{false, true} {
		name := "Initial"
		if incremental {
			name = "OneBlockChanged"
		}
		b.Run(name, func(b *testing.B) {
			doc := benchmarkDocument()
			style := DefaultStyle(ui.LightTheme())
			var cache Cache
			run := &doc.Blocks[len(doc.Blocks)/2].Runs[1]
			before, after := run.Text, strings.Repeat("w", len(run.Text))
			if incremental {
				cache.Layout(doc, 320, style, nil, layoutTestWidth)
			}
			var samples []time.Duration
			b.ReportAllocs()
			for b.Loop() {
				if incremental {
					if run.Text == before {
						run.Text = after
					} else {
						run.Text = before
					}
				} else {
					cache = Cache{}
				}
				start := time.Now()
				cache.Layout(doc, 320, style, nil, layoutTestWidth)
				samples = append(samples, time.Since(start))
			}
			slices.Sort(samples)
			b.ReportMetric(float64(samples[(len(samples)-1)*95/100].Nanoseconds())/1e6, "ms/p95")
		})
	}
}
