package notedoc

import (
	"strings"
	"testing"
)

const testImageSource = "note-asset:" + testImageHash + ".png"

func TestRichMarkdown(t *testing.T) {
	image := `![图片 &amp; \[原图\]](` + testImageSource + ` "w=120 align=right")`
	text := `==**黄**==<mark data-hl="rose">[` + "`玫`瑰" + `](file-ref:file_local)</mark>`
	doc := Parse(text + "\n" + strings.Replace(image, "w=120", "width=48", 1))
	assertDoc(t, doc, Doc{Blocks: []Block{
		{Runs: []Run{
			{Text: "黄", Marks: Bold, Highlight: HighlightYellow},
			{Text: "玫", Marks: Code, Highlight: HighlightRose, Link: "file-ref:file_local"},
			{Text: "瑰", Highlight: HighlightRose, Link: "file-ref:file_local"},
		}},
		{Kind: Image, Image: &ImageAttrs{Src: testImageSource, Alt: "图片 & [原图]", Width: 120, Align: AlignRight}},
	}})
	if got := doc.Markdown(); got != `==**黄**==[<mark data-hl="rose">`+"\x60玫\x60瑰"+`</mark>](file-ref:file_local)`+"\n"+image {
		t.Fatalf("storage Markdown = %q", got)
	}
	if got := doc.ExportMarkdown(); got != "==**黄**==玫瑰\n\n"+image {
		t.Fatalf("export Markdown = %q", got)
	}
	if got := doc.PlainText(); got != "黄玫瑰\n图片 & [原图]" {
		t.Fatalf("plain text = %q", got)
	}
	for _, link := range []string{"file-ref:file_", "file-ref:file_../path", "FILE-REF:file_local", "file-ref:/Users/name"} {
		invalid := Parse("[文件](" + link + ")")
		if got := invalid.Blocks[0].Runs[0].Link; got != "#" {
			t.Errorf("invalid link %q normalized to %q", link, got)
		}
	}
	if got := Parse("![外部](file:///local/path)").Blocks[0].Kind; got == Image {
		t.Fatal("local filesystem path parsed as an image asset")
	}
	assertDoc(t, Parse(doc.Markdown()), doc)
	entityText := Parse("==&lt; &amp; &gt;==[PDF &amp; notes](file-ref:file_local)")
	if got := entityText.PlainText(); got != "< & >PDF & notes" {
		t.Errorf("legacy entities = %q", got)
	}
	assertDoc(t, Parse(entityText.Markdown()), entityText)
	assertDoc(t, Parse("===="), FromPlainText("===="))
	for _, dest := range []string{testImageSource, testImageSource + ` "align=full"`} {
		nearImage := Doc{Blocks: []Block{{Runs: []Run{{Text: "\u2003!"}, {Text: "图", Link: dest}}}}}
		assertDoc(t, Parse(nearImage.Markdown()), nearImage)
	}
	for _, input := range []string{image, "== literal ==", `<mark data-hl="mint">文字</mark>`, `a</mark>`} {
		literal := FromPlainText(input)
		assertDoc(t, Parse(literal.Markdown()), literal)
	}
}

func TestSetHighlightAndInsertFileLink(t *testing.T) {
	base := NewState(Parse("ab**中**\ncd"))
	sel := Selection{Anchor: Pos{1, 1}, Head: Pos{0, 1}}
	next := base.WithSelection(sel).SetHighlight(HighlightMint)
	if next.Sel != sel || next.Doc.Markdown() != `a<mark data-hl="mint">b**中**</mark>`+"\n"+`<mark data-hl="mint">c</mark>d` {
		t.Fatalf("highlight change = %q, selection %+v", next.Doc.Markdown(), next.Sel)
	}
	assertDoc(t, next.SetHighlight(NoHighlight).Doc, base.Doc)
	typed := base.SetHighlight(HighlightSky).ToggleMark(Italic).InsertText("x")
	if got := typed.Doc.Blocks[0].Runs[0]; got != (Run{Text: "x", Highlight: HighlightSky, Marks: Italic}) {
		t.Fatalf("typing style = %+v", got)
	}
	link := base.WithSelection(sel).InsertFileLink("file_2", "文档[1].pdf")
	if got := link.Doc.Blocks[0].Runs[1]; got.Text != "文档[1].pdf" || FileRefID(got.Link) != "file_2" {
		t.Fatalf("inserted file = %+v", got)
	}
	if got := link.Doc.PlainText(); got != "a文档[1].pdfd" {
		t.Fatalf("file label = %q", got)
	}
	assertDoc(t, link.InsertFileLink("/path", "无效").Doc, link.Doc)
	assertDoc(t, base.Doc, Parse("ab**中**\ncd"))
}

func TestImageEditing(t *testing.T) {
	attrs := ImageAttrs{Src: testImageSource, Alt: "长说明👋", Width: 320}
	base := NewState(Parse("**ab**")).WithSelection(caret(Pos{0, 1}))
	withImage := base.InsertImage(attrs)
	blocks := withImage.Doc.Blocks
	if len(blocks) != 3 || blocks[0].PlainText() != "a" || blocks[2].PlainText() != "b" ||
		blocks[1].Kind != Image || *blocks[1].Image != attrs || withImage.Sel.Head != (Pos{1, 1}) {
		t.Fatalf("inserted image = %q, selection %+v", withImage.Doc.Markdown(), withImage.Sel)
	}
	scaled := withImage.SetImageWidth(1, 2000).SetImageAlign(1, AlignFull)
	if img := scaled.Doc.Blocks[1].Image; img.Width != 1600 || img.Align != AlignFull || *blocks[1].Image != attrs {
		t.Fatalf("changed picture = %+v, original = %+v", *img, *blocks[1].Image)
	}
	if got := scaled.SetImageWidth(1, 0).Doc.Blocks[1].Image.Width; got != 0 {
		t.Fatalf("natural width = %d", got)
	}
	for _, op := range []func(State) State{State.DeleteBackward, State.DeleteForward} {
		selected := op(withImage)
		if selected.Sel != (Selection{Anchor: Pos{1, 0}, Head: Pos{1, 1}}) {
			t.Fatalf("selected = %+v", selected.Sel)
		}
		assertDoc(t, selected.SelectedDoc(), Doc{Blocks: blocks[1:2]})
		assertDoc(t, op(selected).Doc, Parse("**a**\n**b**"))
		paste := base.InsertFragment(selected.SelectedDoc())
		assertDoc(t, paste.Doc, withImage.Doc)
	}
	assertDoc(t, withImage.DeleteImage(1).Doc, Parse("**a**\n**b**"))
	assertDoc(t, NewState(Doc{}).InsertImage(attrs).DeleteImage(0).Doc, Parse(""))
	assertDoc(t, withImage.WithSelection(Selection{Anchor: Pos{0, 1}, Head: Pos{2, 0}}).DeleteSelection().Doc, base.Doc)
	assertDoc(t, withImage.WithSelection(caret(Pos{1, 0})).InsertText("先").Doc, Parse("**a**\n先\n"+Doc{Blocks: blocks[1:2]}.Markdown()+"\n**b**"))
	assertDoc(t, withImage.SetBlockKind(Heading, 1).Doc, withImage.Doc)
	for _, tc := range []struct {
		from Pos
		move Movement
		want Pos
	}{
		{Pos{0, 1}, GraphemeRight, Pos{1, 0}}, {Pos{1, 0}, GraphemeRight, Pos{1, 1}},
		{Pos{1, 1}, GraphemeRight, Pos{2, 0}}, {Pos{2, 0}, GraphemeLeft, Pos{1, 1}},
		{Pos{1, 1}, GraphemeLeft, Pos{1, 0}}, {Pos{1, 0}, GraphemeLeft, Pos{0, 1}},
		{Pos{0, 1}, WordEnd, Pos{1, 1}}, {Pos{2, 0}, WordStart, Pos{1, 0}},
	} {
		if got := withImage.WithSelection(caret(tc.from)).Move(tc.move, false).Sel.Head; got != tc.want {
			t.Errorf("%+v move %d = %+v, want %+v", tc.from, tc.move, got, tc.want)
		}
	}
}
