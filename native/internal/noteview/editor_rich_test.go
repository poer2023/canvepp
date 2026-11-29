package noteview

import (
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func TestEditorRichCommandsAndLinkSelection(t *testing.T) {
	var apply func(string)
	e := editorForTest(EditorOptions{
		Markdown: "样例", InsertLinkText: true,
		OnEditLink: func(_ string, set func(string)) { apply = set },
	})
	e.SelectAll()
	e.SetHighlight(notedoc.HighlightMint)
	_, _, _, color, _ := e.Format()
	if color != notedoc.HighlightMint {
		t.Fatal("selection did not report the applied highlight")
	}
	e.SetHighlight(notedoc.NoHighlight)
	if !editorKey(e, "h", ui.Cmd|ui.Shift) {
		t.Fatal("missing highlight shortcut")
	}
	requireEditorMarkdown(t, e, `<mark data-hl="mint">样例</mark>`)
	e.RequestLink()
	e.Edit(func(s notedoc.State) notedoc.State { return s.InsertText("change") })
	apply("https://example.com")
	if strings.Contains(e.Markdown(), "example") {
		t.Fatal("a stale popup edited the newer selection")
	}

	e.Reload("prefix ")
	e.RequestLink()
	apply("https://example.org")
	requireEditorMarkdown(t, e, "prefix [https://example.org](https://example.org)")
	e.RequestLink()
	apply("")
	requireEditorMarkdown(t, e, "prefix https://example.org")
}

func TestEditorImageSelectResizeUndoAndAlign(t *testing.T) {
	source := "note-asset:" + strings.Repeat("a", 64) + ".png"
	e := editorForTest(EditorOptions{Markdown: "before\n![sample](" + source + " \"w=180 align=left\")\nafter"})
	editorLayout(e, 380, 450)
	pointer := func(kind ui.InputKind, x, y float32) {
		t.Helper()
		if !e.pointer(ui.InputEvent{Kind: kind, X: x, Y: y, Time: time.Now()}) {
			t.Fatal("image event was not handled", kind)
		}
	}
	rect, _ := e.layout.ImageRect(1)
	pointer(ui.InputPointerDown, rect.X+20, rect.Y+20)
	if _, ok := e.SelectedImage(); !ok {
		t.Fatal("clicking the picture did not select the block")
	}
	handle, _ := e.selectedImageHandle()
	x, y := handle.X+handle.W-2, handle.Y+handle.H-2
	before := e.Markdown()
	pointer(ui.InputPointerDown, x, y)
	pointer(ui.InputPointerMove, x+60, y)
	editorLayout(e, 380, 450)
	resized, _ := e.layout.ImageRect(1)
	if resized.W != 240 || e.Markdown() != before {
		t.Fatal("drag did not preview without writing", resized.W, e.Markdown())
	}
	pointer(ui.InputPointerUp, x+450, y)
	if image, _ := e.SelectedImage(); image.Width != 380 {
		t.Fatal("resize did not clamp to the content width", image)
	}
	e.Undo()
	requireEditorMarkdown(t, e, before)
	e.AlignImage(notedoc.AlignRight)
	if image, _ := e.SelectedImage(); image.Align != notedoc.AlignRight {
		t.Fatal("right alignment was not applied", image)
	}
	editorLayout(e, 380, 450)
	handle, _ = e.selectedImageHandle()
	x, y = handle.X+2, handle.Y+2
	pointer(ui.InputPointerDown, x, y)
	pointer(ui.InputPointerMove, x-200, y)
	editorKey(e, ui.KeyEscape, 0)
	if image, _ := e.SelectedImage(); image.Width != 180 {
		t.Fatal("Escape persisted a resize", image)
	}
	e.DeleteImage()
	requireEditorMarkdown(t, e, "before\nafter")
	e.Undo()
	if _, ok := e.SelectedImage(); !ok {
		t.Fatal("undo did not restore the selected picture")
	}
}

func BenchmarkEditorImageResizePreview(b *testing.B) {
	source := "note-asset:" + strings.Repeat("a", 64) + ".png"
	e := editorForTest(EditorOptions{Markdown: strings.Repeat("便签正文\n", 200) + "![sample](" + source + ")"})
	editorLayout(e, 480, 400)
	e.resize = &editorImageResize{block: 200}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		e.resize.width = 300 + i%80
		editorLayout(e, 480, 400)
	}
}
