package notedoc

import (
	"crypto/sha256"
	"encoding/binary"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestMarkdownDialect(t *testing.T) {
	src := "# 标题\n## 二级\n### 三级\n\n- 项\n  1. 第一项\n- [ ] 待办\n  - [x] 完成\n**粗体** *斜体* ~~删除~~ `代码` [站点](https://site.test/a(b))"
	doc := Parse(src)
	want := Doc{Blocks: []Block{
		{Kind: Heading, Level: 1, Runs: []Run{{Text: "标题"}}},
		{Kind: Heading, Level: 2, Runs: []Run{{Text: "二级"}}},
		{Kind: Heading, Level: 3, Runs: []Run{{Text: "三级"}}},
		{},
		{Kind: Bullet, Runs: []Run{{Text: "项"}}},
		{Kind: Ordered, Level: 1, Runs: []Run{{Text: "第一项"}}},
		{Kind: Task, Runs: []Run{{Text: "待办"}}},
		{Kind: Task, Level: 1, Checked: true, Runs: []Run{{Text: "完成"}}},
		{Runs: []Run{
			{Text: "粗体", Marks: Bold}, {Text: " "},
			{Text: "斜体", Marks: Italic}, {Text: " "},
			{Text: "删除", Marks: Strike}, {Text: " "},
			{Text: "代码", Marks: Code}, {Text: " "},
			{Text: "站点", Link: "https://site.test/a(b)"},
		}},
	}}
	assertDoc(t, doc, want)
	wantMarkdown := strings.ReplaceAll(src, "a(b)", "a\\(b\\)")
	if got := doc.Markdown(); got != wantMarkdown {
		t.Fatalf("storage Markdown = %q, want %q", got, wantMarkdown)
	}
	if got := doc.PlainText(); got != "标题\n二级\n三级\n\n项\n第一项\n待办\n完成\n粗体 斜体 删除 代码 站点" {
		t.Fatalf("plain text = %q", got)
	}
	assertDoc(t, Parse("a\r\n\rb\r"), FromPlainText("a\n\nb\n"))
}

func TestMarkdownLiteralText(t *testing.T) {
	for _, text := range []string{
		"", "\n", "中文👩🏽‍💻e\u0301", "> 引用", "---", "# 标题", "## 标题", "### 标题", "1. 数字",
		"- [ ] 字面任务", "  - [x] 字面任务", "  1. 字面数字", "- 字面列表", "<b>HTML</b>",
		"`反引号` 和 ``", "不配对的 ( ] 和 *", "** ~~ [a](b) \\(**) \\",
		"bad UTF-8 \xff\x80", "- [ ] \n1. \n# \n\n",
	} {
		t.Run(text, func(t *testing.T) {
			doc := FromPlainText(text)
			got := Parse(doc.Markdown())
			assertDoc(t, got, doc)
			if got.PlainText() != text {
				t.Fatalf("plain text = %q, want %q", got.PlainText(), text)
			}
		})
	}
	for _, text := range []string{"*开头", "结尾**", "~~", "`", "[文字](地址", "[]()", "\\q", "****很多星号****"} {
		if got := Parse(text).PlainText(); got != text {
			t.Errorf("Parse(%q).PlainText() = %q", text, got)
		}
	}
}

func TestMarkdownOverlappingMarksAndLinks(t *testing.T) {
	doc := Doc{Blocks: []Block{{Runs: []Run{
		{Text: "*粗体*", Marks: Bold},
		{Text: "重叠 * ", Marks: Bold | Italic | Strike},
		{Text: "下一段", Marks: Italic},
		{Text: " x]y `z` \\", Marks: Code | Italic, Link: "h(t)t]ps://\n\\n\r"},
		{Text: "结束", Marks: Strike | Code, Link: "h(t)t]ps://\n\\n\r"},
		{Text: "链接后", Marks: Strike},
	}}}}
	assertDoc(t, Parse(doc.Markdown()), doc)
	assertDoc(t, Parse("**前[斜*体*](a(b)c)后**"), Doc{Blocks: []Block{{Runs: []Run{
		{Text: "前", Marks: Bold}, {Text: "斜", Marks: Bold, Link: "a(b)c"},
		{Text: "体", Marks: Bold | Italic, Link: "a(b)c"}, {Text: "后", Marks: Bold},
	}}}})
}

func TestNormalize(t *testing.T) {
	d := Doc{Blocks: []Block{
		{Kind: Heading, Level: 5, Checked: true, Runs: []Run{
			{Text: "a", Marks: Bold}, {Text: "b\r", Marks: Bold | 0xf0},
			{}, {Text: "\n后\n", Marks: Italic, Link: "地址"},
		}},
		{Kind: Task, Level: 8, Checked: true},
		{Kind: BlockKind(99), Level: -1, Runs: []Run{{}, {Text: "d"}}},
	}}
	want := Doc{Blocks: []Block{
		{Kind: Heading, Level: 3, Runs: []Run{{Text: "ab", Marks: Bold}}},
		{Kind: Heading, Level: 3, Runs: []Run{{Text: "后", Marks: Italic, Link: "地址"}}},
		{Kind: Heading, Level: 3},
		{Kind: Task, Level: 1, Checked: true},
		{Runs: []Run{{Text: "d"}}},
	}}
	assertDoc(t, d.Normalize(), want)
	assertDoc(t, Parse(d.Markdown()), want)
	assertDoc(t, Doc{}.Normalize(), Doc{Blocks: []Block{{}}})
	assertDoc(t, Parse(Doc{}.Markdown()), Doc{Blocks: []Block{{}}})
}

func TestExportMarkdown(t *testing.T) {
	doc := Parse("# 标题\n**粗体** [站点](a b)\n- [x] 任务")
	if got, want := doc.ExportMarkdown(), "# 标题\n\n**粗体** [站点](a%20b)\n\n- [x] 任务"; got != want {
		t.Fatalf("export = %q, want %q", got, want)
	}
	literal := FromPlainText("> 引用\n---\n<b>标签</b>\n1. 数字")
	if got, want := literal.ExportMarkdown(), "\\> 引用\n\n\\-\\-\\-\n\n\\<b\\>标签\\</b\\>\n\n1\\. 数字"; got != want {
		t.Fatalf("literal export = %q, want %q", got, want)
	}
	code := Doc{Blocks: []Block{{Runs: []Run{{Text: "`a`` ", Marks: Code}}}}}
	if got, want := code.ExportMarkdown(), "``` `a``  ```"; got != want {
		t.Fatalf("code export = %q, want %q", got, want)
	}
	nested := Parse("1. 父项\n  - 子项")
	if got, want := nested.ExportMarkdown(), "1. 父项\n\n   - 子项"; got != want {
		t.Fatalf("nested list export = %q, want %q", got, want)
	}
	overlap := Parse("**甲~~乙**丙~~")
	if got, want := overlap.ExportMarkdown(), "<strong>甲</strong><strong><del>乙</del></strong><del>丙</del>"; got != want {
		t.Fatalf("overlapping marks export = %q, want %q", got, want)
	}
}

var markdownSamples = []string{
	"中文", "👩🏽‍💻", "🇨🇳", "e\u0301", "क्‍ष", "aZ012", "> 引用", "---", "# 标题",
	"1. 数字", "<b>", "`反引号``", "(", ")", "[", "]", "*", "**", "***", "~~",
	"_", "\\", "  ", "\t", "\n", "\r", "\r\n", "\x00", "\x80\xff",
}

var richMarkdownSamples = append(append([]string(nil), markdownSamples...),
	"==", "==黄==", `<mark data-hl="rose">玫瑰</mark>`, "</mark>", "![图](note-asset:"+testImageHash+".png)",
	"[文件](file-ref:file_a-Z_1)", "[坏链接](file-ref:../../secret)",
	"====", "&amp; &lt; > \u2003",
)

const testImageHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func randomMarkdownText(r *rand.Rand, maxParts int, samples []string) string {
	var text strings.Builder
	for range r.IntN(maxParts + 1) {
		text.WriteString(samples[r.IntN(len(samples))])
	}
	return text.String()
}

func randomDoc(r *rand.Rand, extra string) Doc {
	var doc Doc
	for range r.IntN(7) {
		block := Block{Kind: BlockKind(r.IntN(7)), Level: r.IntN(6) - 1, Checked: r.IntN(2) == 0}
		for range r.IntN(9) {
			run := Run{Text: randomMarkdownText(r, 10, markdownSamples), Marks: Marks(r.IntN(32))}
			if r.IntN(4) == 0 {
				run.Text += extra
			}
			switch r.IntN(4) {
			case 0:
				run.Link = "https://example.test/a(b)\\c[d]`e"
			case 1:
				run.Link = randomMarkdownText(r, 4, markdownSamples) + extra
			}
			block.Runs = append(block.Runs, run)
		}
		doc.Blocks = append(doc.Blocks, block)
	}
	return doc
}

func randomRichDoc(r *rand.Rand, extra string) Doc {
	doc := randomDoc(r, extra)
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.Kind == Image {
			block.Image = &ImageAttrs{
				Src: testImageSource, Alt: randomMarkdownText(r, 10, richMarkdownSamples) + extra,
				Width: r.IntN(2000) - 10, Align: ImageAlign(r.IntN(6)),
			}
		}
		for j := range block.Runs {
			run := &block.Runs[j]
			run.Highlight = Highlight(r.IntN(9))
			if r.IntN(3) == 0 {
				run.Text += randomMarkdownText(r, 4, richMarkdownSamples)
			}
			switch r.IntN(6) {
			case 0:
				run.Link = "file-ref:file_a-Z_1"
			case 1:
				run.Link = "file-ref:" + extra
			}
		}
	}
	return doc
}

func TestMarkdownRoundTrip10000(t *testing.T) {
	r := rand.New(rand.NewPCG(52, 229))
	for i := range 10_000 {
		assertRoundTrip(t, i, randomDoc(r, ""), randomMarkdownText(r, 60, markdownSamples))
	}
	r = rand.New(rand.NewPCG(52, 229))
	for i := range 10_000 {
		assertRoundTrip(t, i, randomRichDoc(r, ""), randomMarkdownText(r, 60, richMarkdownSamples))
	}
}

func assertRoundTrip(t *testing.T, i int, doc Doc, src string) {
	t.Helper()
	wantDoc := doc.Normalize()
	if got := Parse(doc.Markdown()); !reflect.DeepEqual(got, wantDoc) {
		t.Fatalf("sample %d, generated document %#v, Markdown %q: got %#v, want %#v",
			i, doc, doc.Markdown(), got, wantDoc)
	}
	parsed := Parse(src)
	if got := Parse(parsed.Markdown()); !reflect.DeepEqual(got, parsed) {
		t.Fatalf("sample %d, source %q, Markdown %q: got %#v, want %#v",
			i, src, parsed.Markdown(), got, parsed)
	}
}

func FuzzMarkdownSource(f *testing.F) {
	for _, seed := range append([]string{"", "before **bold *italic*** after", "- [x] [`x]y`](a(b)c)"}, richMarkdownSamples...) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		parsed := Parse(src)
		assertDoc(t, Parse(parsed.Markdown()), parsed)
	})
}

func FuzzMarkdownDocument(f *testing.F) {
	for _, seed := range append([]string{"", "[]() `**` **a*~~x***~~ ", "` ends in `"}, richMarkdownSamples...) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4096 {
			t.Skip()
		}
		seed := sha256.Sum256([]byte(text))
		r := rand.New(rand.NewPCG(52, binary.LittleEndian.Uint64(seed[:])))
		doc := randomRichDoc(r, text)
		assertDoc(t, Parse(doc.Markdown()), doc.Normalize())
	})
}

func assertDoc(t *testing.T, got, want Doc) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got Markdown %q, want %q\ngot %#v\nwant %#v", got.Markdown(), want.Markdown(), got, want)
	}
}

func TestPlainTextCapacityIncludesImageAltAndNewlines(t *testing.T) {
	text := Block{Runs: []Run{{Text: "中文"}, {Text: " & *", Marks: Bold}}}
	image := Block{Kind: Image, Image: &ImageAttrs{Alt: "图🦊"}}
	for _, tc := range []struct {
		blocks []Block
		want   string
	}{
		{nil, ""},
		{[]Block{{}}, ""},
		{[]Block{text}, "中文 & *"},
		{[]Block{image}, "图🦊"},
		{[]Block{text, {}, image, {}}, "中文 & *\n\n图🦊\n"},
	} {
		doc := Doc{Blocks: tc.blocks}
		if got := doc.PlainText(); got != tc.want || doc.plainTextBytes() != len(tc.want) {
			t.Fatalf("got %q (%d bytes), want %q", got, doc.plainTextBytes(), tc.want)
		}
	}
}
