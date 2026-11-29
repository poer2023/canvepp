package nsview

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
	"github.com/nsgo-dev/nsgo/core"
)

// legacyShapeText retains the original first-overflow and legal-break rules.
func legacyShapeText(text string, font Font, wrap float32, measure func(string, core.Font) core.TextMetrics) *TextLayout {
	layout := &TextLayout{font: font.native(), advance: font.Size * font.LineHeight}
	if layout.advance <= 0 {
		layout.advance = measure("", layout.font).LineHeight
	}
	width := func(s string) float32 { return measure(s, layout.font).Width }
	var seg segmenter.Segmenter
	for _, line := range strings.Split(hardLineBreaks.Replace(text), "\n") {
		w := width(line)
		if wrap <= 0 || w <= wrap || seg.InitWithString(line) != nil {
			layout.addLine(line, w)
			continue
		}
		type boundary struct {
			offset int
			legal  bool
		}
		breaks := []boundary{{}}
		words, clusters := seg.LineIterator(), seg.GraphemeIterator()
		legal := 0
		for clusters.Next() {
			g := clusters.Grapheme()
			end := g.OffsetInBytes + g.LengthInBytes
			for legal < end && words.Next() {
				part := words.Line()
				legal = part.OffsetInBytes + part.LengthInBytes
			}
			breaks = append(breaks, boundary{end, end == legal})
		}
		for start, last := 0, len(breaks)-1; start < last; {
			fit, word := start, start
			offset := breaks[start].offset
			for end := start + 1; end <= last; end++ {
				if width(line[offset:breaks[end].offset]) > wrap && fit > start {
					break
				}
				fit = end
				if breaks[end].legal {
					word = end
				}
			}
			if fit < last && word > start {
				fit = word
			}
			part := line[offset:breaks[fit].offset]
			layout.addLine(part, width(part))
			start = fit
		}
	}
	return layout
}

func TestShapeTextMatchesLegacyWrapping(t *testing.T) {
	root := core.NewRoot(core.RootOptions{})
	core.NewTree(root, core.ApproxTextEngine{})
	contextual := func(s string, font core.Font) core.TextMetrics {
		width := float32(utf8.RuneCountInString(s)) * float32(font.Size) * .6
		// Model expansions and ligatures that can hide an earlier overflow.
		width += float32(strings.Count(s, "AV")) * 12
		width -= float32(strings.Count(s, "AVa")) * 24
		width -= float32(strings.Count(s, "ffi")) * 3
		return core.TextMetrics{Width: width, LineHeight: 24}
	}
	texts := map[string]string{
		"CJK":          "混合标点：中文「你好」，继续测试。世界你好！漢字仮名交じり文。",
		"long word":    "first extraordinarilylongwordwithoutanyspaces office affirmation AVa AVA",
		"emoji":        "👨‍👩‍👧‍👦👍🏽🇨🇳👩🏽‍💻 组合 e\u0301 ☃️ 再来一次🙂",
		"mixed":        "\r\n中文 office\tAVa \u00a0 效果 👩🏽‍💻   test\u2028مرحبا بالعالم\r\n\n",
		"space":        "    a      b\t\t  ",
		"overflow":     "toAVaffi",
		"invalid UTF8": "a\xff中文\xfe",
		"empty":        "",
	}
	sizes := []float32{0, 13.7, 21}
	wraps := []float32{0, 1, 12.6, 25.2, 38, 50.4, 64, 79, 100, 272}
	for name, value := range texts {
		t.Run(name, func(t *testing.T) {
			for _, size := range sizes {
				font := Font{Size: size, LineHeight: 1.4}
				for _, wrap := range wraps {
					var drawing core.Drawing
					checkTextLayout(t, name, wrap, ShapeText(value, font, wrap), legacyShapeText(value, font, wrap, drawing.TextMetrics))
					for _, measure := range []func(string, core.Font) core.TextMetrics{root.MeasureText, contextual} {
						checkTextLayout(t, name, wrap, shapeText(value, font, wrap, measure), legacyShapeText(value, font, wrap, measure))
					}
				}
			}
		})
	}
}

func checkTextLayout(t testing.TB, name string, wrap float32, got, want *TextLayout) {
	t.Helper()
	if !slices.Equal(got.lines, want.lines) || got.width != want.width || got.advance != want.advance {
		t.Fatalf("%s at width %g: got %q (width %g, advance %g), want %q (width %g, advance %g)",
			name, wrap, got.lines, got.width, got.advance, want.lines, want.width, want.advance)
	}
}

func TestTextLayoutCacheReusesParagraphs(t *testing.T) {
	var cache TextLayoutCache
	font := Font{Size: 21, LineHeight: 1.4}
	const wrap = 76
	var shaped []string
	shape := func(text string, font Font, wrap float32) *TextLayout {
		shaped = append(shaped, text)
		return ShapeText(text, font, wrap)
	}
	const original = "首段\r\nsecond paragraph\u2028首段\n"
	initial := cache.Layout(original, font, wrap, shape)
	checkTextLayout(t, "original", wrap, initial, ShapeText(original, font, wrap))
	if !slices.Equal(shaped, []string{"首段", "second paragraph", ""}) {
		t.Fatalf("shaped %q on the first layout", shaped)
	}
	shaped = nil
	if cache.Layout(original, font, wrap, shape) != initial || len(shaped) != 0 {
		t.Fatal("unchanged text did not reuse the entire layout")
	}

	const edited = "修改第二段\r\n首段\n\n首段"
	checkTextLayout(t, "edited", wrap, cache.Layout(edited, font, wrap, shape), ShapeText(edited, font, wrap))
	if !slices.Equal(shaped, []string{"修改第二段"}) {
		t.Fatalf("reordering and editing shaped %q", shaped)
	}
	shaped = nil
	checkTextLayout(t, "width", 30, cache.Layout(edited, font, 30, shape), ShapeText(edited, font, 30))
	if len(shaped) != 3 {
		t.Fatalf("width change shaped %q", shaped)
	}
	shaped = nil
	font.Size = 17
	checkTextLayout(t, "size", 30, cache.Layout(edited, font, 30, shape), ShapeText(edited, font, 30))
	if len(shaped) != 3 {
		t.Fatalf("size change shaped %q", shaped)
	}
}

func BenchmarkShapeTextChinese2000(b *testing.B) {
	const passage = "清晨山间薄雾沿着石径缓慢舒展，远处的溪流穿过村庄，路旁的松树和竹林刚被夜雨洗过。" +
		"院里传来翻动书页的声音，几个孩子在檐下望着雨后的燕子，等太阳照亮河对岸的田野。" +
		"过了木桥再往西走便能看见老茶馆，门前晾着一把旧伞，炉上的水已经烧开。有人从集市回来，" +
		"篮中放着豆腐、青菜和刚出锅的米糕；船夫把竹篙靠在墙边，给自己的杯里添了一点热茶。" +
		"午后云层渐薄，白鹭飞过草坡，沿着湖岸寻找栖身的浅滩。游人把相机收进行囊，抬头辨认路标，" +
		"选择绕过山脚，在天黑前抵达有灯火的车站。"
	value := string([]rune(strings.Repeat(passage, 16))[:2000])
	font := Font{Size: 21, LineHeight: 1.4}
	const wrap = 272
	root := core.NewRoot(core.RootOptions{})
	core.NewTree(root, core.ApproxTextEngine{})
	var drawing core.Drawing
	checkTextLayout(b, "engine", wrap, shapeText(value, font, wrap, root.MeasureText), legacyShapeText(value, font, wrap, root.MeasureText))
	checkTextLayout(b, "additive", wrap, ShapeText(value, font, wrap), legacyShapeText(value, font, wrap, drawing.TextMetrics))
	b.Run("engine/legacy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			legacyShapeText(value, font, wrap, root.MeasureText)
		}
	})
	b.Run("engine/current", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			shapeText(value, font, wrap, root.MeasureText)
		}
	})
	b.Run("additive/legacy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var drawing core.Drawing
			legacyShapeText(value, font, wrap, drawing.TextMetrics)
		}
	})
	b.Run("additive/current", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ShapeText(value, font, wrap)
		}
	})
}

func TestPreparedTextRunMatchesCanvas(t *testing.T) {
	const text = "Canvas 便签"
	const x, y = 13, 21
	color := Hex("#202020")
	for _, font := range []Font{{}, {Size: 14, Weight: 700}, {Size: 16, Family: "monospace", Italic: true}} {
		var expected, actual core.Drawing
		expected.SetTextBaseline(core.BaselineTop).SetFillColor(color.native()).FillText(text, x, y, font.native())
		p := Painter{drawing: &actual}
		p.DrawTextRun(x, y, p.PrepareTextRun(text, font), color)
		want := expected.Ops[1:]
		if !slices.EqualFunc(actual.Ops, want, core.DrawOp.Equal) {
			t.Fatalf("font %+v: got %+v, want %+v", font, actual.Ops, want)
		}
	}
}
