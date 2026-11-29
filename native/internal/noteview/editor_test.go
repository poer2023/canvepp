package noteview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func editorForTest(options EditorOptions) *Editor {
	e := NewEditor(options)
	e.onFocus()
	return e
}

func editorLayout(e *Editor, width, height float32) {
	e.reflow(width, height, layoutTestStyle(), layoutTestWidth)
}

func editorKey(e *Editor, key ui.Key, mods ui.Modifiers) bool {
	return e.key(ui.TextKey{Key: key, Mods: mods}, time.Unix(1, 0), func(string) {}, false)
}

func requireEditorMarkdown(t *testing.T, e *Editor, want string) {
	t.Helper()
	if got := e.Markdown(); got != want {
		t.Fatalf("Markdown = %q, want %q", got, want)
	}
}

func TestEditorLifecycleAndUndoGrouping(t *testing.T) {
	var drafts []string
	var reasons []CommitReason
	e := editorForTest(EditorOptions{
		Markdown: "初始",
		OnChange: func(text string) { drafts = append(drafts, text) },
		OnCommit: func(reason CommitReason) { reasons = append(reasons, reason) },
	})
	if e.Dirty() || e.state.Sel.Head.Offset != len("初始") {
		t.Fatal("new note starts clean with the caret at the end")
	}
	at := time.Unix(1, 0)
	e.typeText("a", false, at)
	e.typeText("b", false, at.Add(100*time.Millisecond))
	e.compose("ni")
	e.compose("")
	e.typeText("你", true, at.Add(200*time.Millisecond))
	e.typeText("c", false, at.Add(300*time.Millisecond))
	for _, text := range []string{"初始ab你", "初始ab", "初始"} {
		editorKey(e, ui.KeyZ, ui.Cmd)
		requireEditorMarkdown(t, e, text)
	}
	if e.Dirty() {
		t.Fatal("undo to the initial document should be clean")
	}
	editorKey(e, ui.KeyZ, ui.Cmd|ui.Shift)
	requireEditorMarkdown(t, e, "初始ab")
	saved := e.Markdown()
	e.typeText("d", false, at)
	e.MarkCommitted(saved)
	if !e.Dirty() {
		t.Fatal("an asynchronous save should acknowledge only the saved snapshot")
	}
	editorKey(e, ui.KeyEscape, 0)
	e.finish(CommitBlur)
	if !e.Dirty() {
		t.Fatal("ending the focus session should preserve dirty state")
	}
	e.onFocus()
	editorKey(e, ui.KeyEnter, ui.Cmd)
	e.onFocus()
	e.finish(CommitBlur)
	if !slices.Equal(reasons, []CommitReason{CommitEscape, CommitShortcut, CommitBlur}) {
		t.Fatalf("commit reasons = %v", reasons)
	}
	wantDrafts := []string{"初始a", "初始ab", "初始ab你", "初始ab你c", "初始ab你", "初始ab", "初始", "初始ab", "初始abd"}
	if !slices.Equal(drafts, wantDrafts) {
		t.Fatalf("drafts = %q, want %q", drafts, wantDrafts)
	}
	e.MarkCommitted(e.Markdown())
	if e.Dirty() {
		t.Fatal("current saved snapshot should be clean")
	}
}

func TestEditorTypingRulesAndFormatKeys(t *testing.T) {
	e := editorForTest(EditorOptions{})
	for _, char := range "- [ ] " {
		e.typeText(string(char), false, time.Unix(1, 0))
	}
	e.typeText("事项", false, time.Unix(1, 0))
	requireEditorMarkdown(t, e, "- [ ] 事项")
	editorKey(e, ui.KeyTab, 0)
	requireEditorMarkdown(t, e, "  - [ ] 事项")
	editorKey(e, ui.KeyTab, ui.Shift)
	requireEditorMarkdown(t, e, "- [ ] 事项")
	editorKey(e, ui.KeyEnter, 0)
	requireEditorMarkdown(t, e, "- [ ] 事项\n- [ ] ")
	editorKey(e, ui.KeyBackspace, 0)
	requireEditorMarkdown(t, e, "- [ ] 事项\n")

	for _, format := range []struct {
		key  ui.Key
		mods ui.Modifiers
		mark notedoc.Marks
	}{{"b", ui.Cmd, notedoc.Bold}, {"i", ui.Cmd, notedoc.Italic}, {"e", ui.Cmd, notedoc.Code}, {"x", ui.Cmd | ui.Shift, notedoc.Strike}} {
		t.Run(string(format.key), func(t *testing.T) {
			e := editorForTest(EditorOptions{Markdown: "一二", InitialSelection: SelectAll})
			editorKey(e, format.key, format.mods)
			if run := e.state.Doc.Blocks[0].Runs[0]; run.Text != "一二" || run.Marks != format.mark {
				t.Fatalf("formatted run = %+v", run)
			}
			editorKey(e, ui.KeyZ, ui.Cmd)
			requireEditorMarkdown(t, e, "一二")
		})
	}
	at := time.Unix(1, 0)
	e = editorForTest(EditorOptions{Markdown: "abc"})
	editorKey(e, "b", ui.Cmd)
	e.typeText("q", false, at)
	requireEditorMarkdown(t, e, "abc**q**")
}

func TestEditorLinksAndPointerSelection(t *testing.T) {
	var apply func(string)
	var opened, current string
	e := editorForTest(EditorOptions{
		Markdown:         "one two\n- [ ] task\n[site](https://example.com)",
		InitialSelection: SelectStart,
		OnEditLink:       func(old string, set func(string)) { current, apply = old, set },
		OnOpenLink:       func(destination string) { opened = destination },
	})
	editorLayout(e, 300, 200)
	press := func(kind ui.InputKind, x, y float32, clicks int, mods ui.Modifiers) {
		t.Helper()
		if !e.pointer(ui.InputEvent{Kind: kind, X: x, Y: y, Clicks: clicks, Mods: mods}) {
			t.Fatalf("unhandled pointer event %v", kind)
		}
	}
	selected := func(want string) {
		t.Helper()
		if got := e.state.SelectedDoc().PlainText(); got != want {
			t.Fatalf("selected %q, want %q", got, want)
		}
	}
	press(ui.InputPointerDown, 33, 5, 2, 0)
	press(ui.InputPointerUp, 33, 5, 2, 0)
	selected("two")
	editorKey(e, "k", ui.Cmd)
	if current != "" || apply == nil {
		t.Fatal("link request did not carry the current selection")
	}
	apply("https://example.org")
	requireEditorMarkdown(t, e, "one [two](https://example.org)\n- [ ] task\n[site](https://example.com)")
	editorLayout(e, 300, 200)
	press(ui.InputPointerDown, 1, 5, 3, 0)
	press(ui.InputPointerUp, 1, 5, 3, 0)
	selected("one two")

	press(ui.InputPointerDown, 5, 5, 1, 0)
	press(ui.InputPointerMove, 25, 5, 0, 0)
	press(ui.InputPointerUp, 30, 5, 1, 0)
	selected("ne tw")
	task := e.layout.blocks[1]
	press(ui.InputPointerDown, task.checkbox.X+1, task.y+task.checkbox.Y+1, 1, 0)
	if !e.state.Doc.Blocks[1].Checked {
		t.Fatal("task did not toggle")
	}
	editorKey(e, ui.KeyZ, ui.Cmd)
	if e.state.Doc.Blocks[1].Checked {
		t.Fatal("undo did not restore the task")
	}
	editorLayout(e, 300, 200)
	press(ui.InputPointerDown, 3, e.layout.blocks[2].y+2, 1, ui.Cmd)
	if opened != "https://example.com" {
		t.Fatalf("open destination = %q", opened)
	}
	apply("https://example.net")
	requireEditorMarkdown(t, e, "one [two](https://example.org)\n- [ ] task\n[site](https://example.com)")
}

func TestEditorClipboard(t *testing.T) {
	source := editorForTest(EditorOptions{Markdown: "# 标题\n- [x] **task**", InitialSelection: SelectAll})
	var text string
	write := func(value string) { text = value }
	key := ui.TextKey{Key: ui.KeyC, Mods: ui.Cmd}
	at := time.Unix(1, 0)
	source.key(key, at, write, false)
	if text != source.state.Doc.ExportMarkdown() {
		t.Fatalf("copied %q, want standard Markdown %q", text, source.state.Doc.ExportMarkdown())
	}
	target := editorForTest(EditorOptions{})
	if editorKey(target, ui.KeyV, ui.Cmd) {
		t.Fatal("native paste must retain its separate TextSink callback")
	}
	target.pasteText(text, at)
	requireEditorMarkdown(t, target, source.Markdown())
	target.pasteText("\r\n# 外部\r\n**字面**", at)
	if got := target.plain(); got != "标题\ntask\n# 外部\n**字面**" {
		t.Fatalf("external paste changed the plain text: %q", got)
	}
	key.Key = "x"
	source.key(key, at, write, false)
	if got := source.plain(); got != "" {
		t.Fatalf("cut left text %q", got)
	}
	editorKey(source, ui.KeyZ, ui.Cmd)
	requireEditorMarkdown(t, source, "# 标题\n- [x] **task**")
}

func TestEditorNavigationAndScroll(t *testing.T) {
	e := editorForTest(EditorOptions{Markdown: "abcdefghi\nx\nabcdefghi", InitialSelection: SelectStart})
	editorLayout(e, 300, 26)
	require := func(block, offset int) {
		t.Helper()
		if want := (notedoc.Pos{Block: block, Offset: offset}); e.head().Pos != want {
			t.Fatalf("caret = %+v, want %+v", e.head(), want)
		}
	}
	editorKey(e, ui.KeyEnd, 0)
	require(0, 9)
	editorKey(e, ui.KeyDown, 0)
	require(1, 1)
	editorLayout(e, 300, 26)
	if caret := e.caretInViewport(); caret.Y < 0 || caret.Y+caret.H > e.height {
		t.Fatalf("caret outside the scrolled viewport: %+v", caret)
	}
	editorKey(e, ui.KeyDown, ui.Shift)
	require(2, 9)
	if e.state.Sel.Anchor != (notedoc.Pos{Block: 1, Offset: 1}) {
		t.Fatal("shift navigation lost its anchor")
	}
	editorKey(e, ui.KeyUp, 0)
	require(1, 1)
	editorKey(e, ui.KeyUp, 0)
	require(0, 9)
	editorKey(e, ui.KeyUp, ui.Cmd)
	require(0, 0)
	editorKey(e, ui.KeyPageDown, 0)
	require(1, 0)
	editorKey(e, ui.KeyPageUp, 0)
	require(0, 0)

	e = editorForTest(EditorOptions{Markdown: "one two", InitialSelection: SelectStart})
	editorLayout(e, 300, 26)
	e.key(ui.TextKey{Key: ui.KeyRight, Mods: ui.Cmd}, time.Time{}, nil, true)
	require(0, 3)
	editorKey(e, ui.KeyRight, ui.Alt|ui.Shift)
	require(0, 7)
	if got := e.state.SelectedDoc().PlainText(); got != " two" {
		t.Fatalf("word selection = %q", got)
	}
	editorKey(e, ui.KeyA, ui.Cmd)
	if e.state.Sel.Anchor.Offset != 0 || e.state.Sel.Head.Offset != 7 {
		t.Fatal("select all failed")
	}
}

func TestEditorWrapZoomAndComposition(t *testing.T) {
	e := editorForTest(EditorOptions{Markdown: "one two\n最后一行"})
	for _, scale := range []float32{.25, .5, 1, 2, 4} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			style := layoutTestStyle()
			style.Scale = scale
			e.reflow(160*scale, 36*scale, style, layoutTestWidth)
			caret := e.caretInViewport()
			if point := (ui.Point{X: caret.X, Y: caret.Y + caret.H/2}); e.layout.HitTest(e.contentPoint(point)) != e.head() {
				t.Fatalf("caret and hit testing disagree at zoom %v", scale)
			}
			if caret.Y < 0 || caret.Y+caret.H > e.height {
				t.Fatalf("caret is outside the viewport: %+v", caret)
			}
		})
	}
	e.SelectAll()
	e.compose("ni")
	editorLayout(e, 40, 30)
	requireEditorMarkdown(t, e, "one two\n最后一行")
	if e.layout.compositionBlock != 0 || len(e.layout.blocks) != 1 {
		t.Fatal("preedit should replace the selection in the display only")
	}
	e.compose("")
	e.typeText("你", true, time.Unix(1, 0))
	requireEditorMarkdown(t, e, "你")
	editorKey(e, ui.KeyZ, ui.Cmd)
	requireEditorMarkdown(t, e, "one two\n最后一行")

	e = editorForTest(EditorOptions{Markdown: "abcdefghi", InitialSelection: SelectStart})
	editorLayout(e, 21, 100)
	editorKey(e, ui.KeyRight, ui.Cmd)
	if e.head() != (Caret{Pos: notedoc.Pos{Offset: 4}, Upstream: true}) {
		t.Fatalf("line end = %+v", e.head())
	}
	editorKey(e, ui.KeyHome, 0)
	if e.head().Pos.Offset != 0 {
		t.Fatalf("Home after wrapped End = %+v", e.head())
	}
}

func TestEditorKeepsLayoutAcrossFocusAndScroll(t *testing.T) {
	e := NewEditor(EditorOptions{Markdown: strings.Repeat("测试\n", 100)})
	style := layoutTestStyle()
	measurements := 0
	measure := func(text string, font ui.Font) float32 {
		measurements++
		return layoutTestWidth(text, font)
	}
	e.reflow(300, 100, style, measure)
	first, count := e.layout, measurements
	e.onFocus()
	e.reflow(300, 100, style, measure)
	e.pointer(ui.InputEvent{Kind: ui.InputScroll, DY: -50})
	scroll := e.scrollY
	e.reflow(300, 100, style, measure)
	if e.layout != first || measurements != count || scroll != e.scrollY || scroll >= e.maxScroll() {
		t.Fatal("focus or scrolling caused a new layout or lost the user's scroll position")
	}
	editorKey(e, ui.KeyUp, 0)
	e.reflow(300, 100, style, measure)
	if rect := e.caretInViewport(); rect.Y < 0 || rect.Y+rect.H > e.height {
		t.Fatalf("keyboard movement did not reveal its caret: %+v", rect)
	}
}

func TestEditorReflowKeepsEarlierLayoutSnapshot(t *testing.T) {
	e := NewEditor(EditorOptions{Markdown: strings.Repeat("abc 中文 👩‍💻 ", 540), InitialSelection: SelectStart})
	editorLayout(e, 320, 200)
	old := e.layout
	end := e.state.Move(notedoc.DocumentEnd, false).Sel.Head
	at := Caret{Pos: end}
	want := old.CaretRect(at)
	e.typeText("q", false, time.Unix(1, 0))
	editorLayout(e, 310, 200)
	if e.layout.Height() == old.Height() || old.CaretRect(at) != want {
		t.Fatal("reusing segmentation scratch changed a previously returned layout")
	}
}
