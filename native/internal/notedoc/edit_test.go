package notedoc

import (
	"reflect"
	"strings"
	"testing"
)

func selection(a, b Pos) Selection { return Selection{Anchor: a, Head: b} }

func at(markdown string, pos Pos) State {
	return NewState(Parse(markdown)).WithSelection(caret(pos))
}

func requireCaret(t *testing.T, s State, want Pos) {
	t.Helper()
	if s.Sel != caret(want) {
		t.Fatalf("selection = %+v, want caret %+v", s.Sel, want)
	}
}

func TestInsertText(t *testing.T) {
	original := at("首行\n**ab**尾\n末行", Pos{1, 1})
	got := original.InsertText("中")
	assertDoc(t, got.Doc, Parse("首行\n**a中b**尾\n末行"))
	requireCaret(t, got, Pos{1, 4})
	assertDoc(t, original.Doc, Parse("首行\n**ab**尾\n末行"))
	requireCaret(t, original, Pos{1, 1})
	if &original.Doc.Blocks[0].Runs[0] != &got.Doc.Blocks[0].Runs[0] ||
		&original.Doc.Blocks[2].Runs[0] != &got.Doc.Blocks[2].Runs[0] {
		t.Fatal("an insertion copied an unmodified block's runs")
	}

	got = original.WithSelection(selection(Pos{2, len("末")}, Pos{1, 1})).InsertText("字\r\n形")
	assertDoc(t, got.Doc, Parse("首行\n**a字**\n**形**行"))
	requireCaret(t, got, Pos{2, len("形")})
	assertDoc(t, State{}.InsertText("").Doc, Parse(""))
}

func TestTypedPrefixes(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		kind   BlockKind
		level  int
	}{
		{"- ", Bullet, 0}, {"1. ", Ordered, 0}, {"[] ", Task, 0},
		{"- [ ] ", Task, 0}, {"# ", Heading, 1}, {"## ", Heading, 2}, {"### ", Heading, 3},
	} {
		for _, incremental := range []bool{false, true} {
			s := at("后", Pos{})
			if incremental {
				for _, r := range tc.prefix {
					s = s.InsertText(string(r))
				}
			} else {
				s = s.InsertText(tc.prefix)
			}
			want := Doc{Blocks: []Block{{Kind: tc.kind, Level: tc.level, Runs: []Run{{Text: "后"}}}}}
			assertDoc(t, s.Doc, want)
			requireCaret(t, s, Pos{})
		}
	}

	s := at("在这里", Pos{0, len("在这")}).InsertText("- ")
	if got := s.Doc.PlainText(); got != "在这- 里" || s.Doc.Blocks[0].Kind != Paragraph {
		t.Fatalf("middle-of-line insertion changed the block: %s", s.Doc.Markdown())
	}
	s = State{}.InsertFragment(FromPlainText("- [ ] "))
	assertDoc(t, s.Doc, FromPlainText("- [ ] "))
	s = at("  - ", Pos{}).InsertText("[ ] ")
	assertDoc(t, s.Doc, Parse("  - [ ] "))
}

func clusterDoc() Doc {
	return Doc{Blocks: []Block{{Runs: []Run{
		{Text: "xe", Marks: Bold},
		{Text: "\u0301", Marks: Italic},
		{Text: "👩🏽‍", Marks: Code},
		{Text: "💻z"},
	}}}}
}

func TestDeleteGraphemeAcrossRuns(t *testing.T) {
	const accentEnd = len("xe\u0301")
	const emojiEnd = len("xe\u0301👩🏽‍💻")
	original := NewState(clusterDoc())

	for _, tc := range []struct {
		name   string
		pos    int
		edit   func(State) State
		want   string
		offset int
	}{
		{"backspace accent", accentEnd, State.DeleteBackward, "x👩🏽‍💻z", 1},
		{"delete accent", 1, State.DeleteForward, "x👩🏽‍💻z", 1},
		{"backspace ZWJ emoji", emojiEnd, State.DeleteBackward, "xe\u0301z", accentEnd},
		{"delete ZWJ emoji from interior", accentEnd + len("👩"), State.DeleteForward, "xe\u0301z", accentEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.edit(original.WithSelection(caret(Pos{0, tc.pos})))
			if text := got.Doc.PlainText(); text != tc.want {
				t.Fatalf("text after delete = %q, want %q", text, tc.want)
			}
			requireCaret(t, got, Pos{0, tc.offset})
			assertDoc(t, original.Doc, clusterDoc())
			assertDoc(t, Parse(got.Doc.Markdown()), got.Doc)
		})
	}

	// Even a range supplied inside two clusters expands to both clusters.
	got := original.WithSelection(selection(Pos{0, 2}, Pos{0, emojiEnd - 1})).DeleteSelection()
	assertDoc(t, got.Doc, Parse("**x**z"))
	requireCaret(t, got, Pos{0, 1})

	// Inserting a base before an existing combining mark leaves the caret
	// after the combined grapheme.
	got = at("\u0301z", Pos{}).InsertText("e")
	assertDoc(t, got.Doc, Parse("e\u0301z"))
	requireCaret(t, got, Pos{0, len("e\u0301")})
}

func TestDeleteSelectionAcrossBlocks(t *testing.T) {
	original := at("# **ab**cd\n- [x] 中间\n*ef*gh", Pos{})
	sel := selection(Pos{2, 1}, Pos{0, 1})
	got := original.WithSelection(sel).DeleteSelection()
	assertDoc(t, got.Doc, Parse("# **a***f*gh"))
	requireCaret(t, got, Pos{0, 1})
	assertDoc(t, original.WithSelection(sel).DeleteBackward().Doc, got.Doc)
	assertDoc(t, original.WithSelection(sel).DeleteForward().Doc, got.Doc)
	assertDoc(t, original.Doc, Parse("# **ab**cd\n- [x] 中间\n*ef*gh"))
}

func TestBlockBreaks(t *testing.T) {
	t.Run("backspace clears kind before merging", func(t *testing.T) {
		s := at("前\n  - [x] **后**", Pos{1, 0})
		s = s.DeleteBackward()
		assertDoc(t, s.Doc, Parse("前\n**后**"))
		requireCaret(t, s, Pos{1, 0})
		s = s.DeleteBackward()
		assertDoc(t, s.Doc, Parse("前**后**"))
		requireCaret(t, s, Pos{0, len("前")})
	})
	t.Run("delete forward and explicit merge", func(t *testing.T) {
		s := at("# 标题\n- 内容\n末", Pos{0, len("标题")})
		want := Parse("# 标题内容\n末")
		assertDoc(t, s.DeleteForward().Doc, want)
		s = s.WithSelection(caret(Pos{})).MergeWithNext()
		assertDoc(t, s.Doc, want)
		requireCaret(t, s, Pos{0, len("标题")})
		last := s.Move(DocumentEnd, false)
		if !reflect.DeepEqual(last, last.DeleteForward()) || !reflect.DeepEqual(last, last.MergeWithNext()) {
			t.Fatal("deleting beyond the end changed the state")
		}
	})
	t.Run("enter splits and continues a task", func(t *testing.T) {
		s := at("  - [x] **ab**尾", Pos{0, 1}).Enter()
		assertDoc(t, s.Doc, Parse("  - [x] **a**\n  - [ ] **b**尾"))
		requireCaret(t, s, Pos{1, 0})
	})
	t.Run("enter on empty lists", func(t *testing.T) {
		for _, prefix := range []string{"- ", "  1. ", "- [x] "} {
			s := at(prefix, Pos{}).Enter()
			assertDoc(t, s.Doc, Parse(""))
			requireCaret(t, s, Pos{})
		}
	})
	t.Run("enter deletes selection then splits", func(t *testing.T) {
		s := at("- ab\n包含\ncd", Pos{}).WithSelection(selection(Pos{0, 1}, Pos{2, 1})).Enter()
		assertDoc(t, s.Doc, Parse("- a\n- d"))
		requireCaret(t, s, Pos{1, 0})
	})
	t.Run("enter at heading end makes a paragraph", func(t *testing.T) {
		s := at("## 标题", Pos{0, len("标题")}).Enter()
		assertDoc(t, s.Doc, Parse("## 标题\n"))
		requireCaret(t, s, Pos{1, 0})
	})
}

func TestToggleMark(t *testing.T) {
	sel := selection(Pos{1, 1}, Pos{0, 1})
	original := at("**ab**cd\ne*f*", Pos{}).WithSelection(sel)
	s := original.ToggleMark(Bold)
	assertDoc(t, s.Doc, Parse("**abcd**\n**e***f*"))
	if s.Sel != sel {
		t.Fatalf("formatting moved the selection: %+v", s.Sel)
	}
	s = s.ToggleMark(Bold)
	assertDoc(t, s.Doc, Parse("**a**bcd\ne*f*"))

	s = State{}.ToggleMark(Bold | Strike)
	marks, link := s.InlineStyle()
	if marks != Bold|Strike || link != "" {
		t.Fatalf("pending inline style = %v, %q", marks, link)
	}
	s = s.InsertText("a").ToggleMark(Bold).InsertText("b")
	assertDoc(t, s.Doc, Doc{Blocks: []Block{{Runs: []Run{
		{Text: "a", Marks: Bold | Strike}, {Text: "b", Marks: Strike},
	}}}})
	s = s.Move(DocumentStart, false).InsertText("前")
	assertDoc(t, s.Doc, Doc{Blocks: []Block{{Runs: []Run{
		{Text: "前a", Marks: Bold | Strike}, {Text: "b", Marks: Strike},
	}}}})
}

func TestSetAndClearLink(t *testing.T) {
	original := at("a**bc**d\n*ef*", Pos{}).WithSelection(selection(Pos{0, 2}, Pos{1, 1}))
	s := original.SetLink("u(r)l")
	assertDoc(t, s.Doc, Parse("a**b**[**c**d](u(r)l)\n[*e*](u(r)l)*f*"))
	if s.Sel != original.Sel {
		t.Fatal("setting a link moved the selection")
	}
	assertDoc(t, s.SetLink("").Doc, original.Doc)
	s = s.WithSelection(caret(Pos{0, 3})).SetLink("new")
	assertDoc(t, s.Doc, Parse("a**b**[**c**d](new)\n[*e*](u(r)l)*f*"))
	requireCaret(t, s, Pos{0, 3})
	s = s.SetLink("")
	assertDoc(t, s.Doc, Parse("a**bc**d\n[*e*](u(r)l)*f*"))
	s = State{}.SetLink("url").InsertText("站点")
	assertDoc(t, s.Doc, Parse("[站点](url)"))
}

func TestBlockFormatting(t *testing.T) {
	original := at("普通\n- [x] 任务\n  1. 有序\n# 标题", Pos{}).
		WithSelection(selection(Pos{0, 0}, Pos{3, 0}))
	s := original.Indent()
	assertDoc(t, s.Doc, Parse("普通\n  - [x] 任务\n  1. 有序\n# 标题"))
	if !reflect.DeepEqual(s, s.Indent()) {
		t.Fatal("indent exceeded level one")
	}
	s = s.Outdent()
	assertDoc(t, s.Doc, Parse("普通\n- [x] 任务\n1. 有序\n# 标题"))
	assertDoc(t, s.Outdent().Doc, s.Doc)
	s = s.SetBlockKind(Task, 1)
	assertDoc(t, s.Doc, Parse("  - [ ] 普通\n  - [x] 任务\n  - [ ] 有序\n# 标题"))
	s = s.ToggleTask(0).ToggleTask(1).ToggleTask(3).ToggleTask(99).ToggleTask(-1)
	assertDoc(t, s.Doc, Parse("  - [x] 普通\n  - [ ] 任务\n  - [ ] 有序\n# 标题"))
	if s.Sel != original.Sel {
		t.Fatalf("block formatting moved the selection: %+v", s.Sel)
	}
}

func TestSelectedDocAndInsertFragment(t *testing.T) {
	original := at("**ab**c\n  - [x] 中\n# 后续", Pos{})
	selected := original.WithSelection(selection(Pos{2, len("后")}, Pos{0, 1})).SelectedDoc()
	assertDoc(t, selected, Parse("**b**c\n  - [x] 中\n# 后"))
	assertDoc(t, original.SelectedDoc(), Parse(""))
	s := at("原文", Pos{0, len("原")}).InsertFragment(selected)
	assertDoc(t, s.Doc, Parse("原**b**c\n  - [x] 中\n# 后文"))
	requireCaret(t, s, Pos{2, len("后")})
	assertDoc(t, selected, Parse("**b**c\n  - [x] 中\n# 后"))
	assertDoc(t, original.Doc, Parse("**ab**c\n  - [x] 中\n# 后续"))

	s = at("旧尾\n行末", Pos{}).WithSelection(selection(Pos{}, Pos{1, len("行")}))
	s = s.InsertFragment(Parse("  - [x] 新\n"))
	assertDoc(t, s.Doc, Parse("  - [x] 新\n末"))
	requireCaret(t, s, Pos{1, 0})
	s = s.InsertFragment(FromPlainText("### 字面标题"))
	if !strings.Contains(s.Doc.PlainText(), "### 字面标题") || s.Doc.Blocks[1].Kind != Paragraph {
		t.Fatalf("literal paste changed the block kind: %q", s.Doc.Markdown())
	}
}

func TestCaretMovement(t *testing.T) {
	s := NewState(clusterDoc()).WithSelection(caret(Pos{0, 1}))
	s = s.Move(GraphemeRight, true)
	if want := selection(Pos{0, 1}, Pos{0, len("xe\u0301")}); s.Sel != want {
		t.Fatalf("grapheme selection = %+v, want %+v", s.Sel, want)
	}
	s = s.Move(GraphemeRight, true)
	if want := selection(Pos{0, 1}, Pos{0, len("xe\u0301👩🏽‍💻")}); s.Sel != want {
		t.Fatalf("grapheme selection = %+v, want %+v", s.Sel, want)
	}
	requireCaret(t, s.Move(GraphemeLeft, false), Pos{0, 1})
	requireCaret(t, s.Move(GraphemeRight, false), s.Sel.Head)
	s = s.Move(GraphemeLeft, true)
	if want := selection(Pos{0, 1}, Pos{0, len("xe\u0301")}); s.Sel != want {
		t.Fatalf("shortened selection = %+v, want %+v", s.Sel, want)
	}

	s = at("e\u0301\n\n👩🏽‍💻", Pos{0, len("e\u0301")})
	requireCaret(t, s.Move(GraphemeRight, false), Pos{1, 0})
	requireCaret(t, s.Move(DocumentEnd, false).Move(BlockStart, false).Move(GraphemeLeft, false), Pos{1, 0})
	requireCaret(t, s.Move(DocumentEnd, false), Pos{2, len("👩🏽‍💻")})
	requireCaret(t, s.Move(BlockStart, false), Pos{})
	requireCaret(t, s.Move(BlockEnd, false), s.Sel.Head)
	requireCaret(t, s.Move(DocumentEnd, false).Move(DocumentStart, false), Pos{})
	requireCaret(t, s.WithSelection(caret(Pos{-5, 1})), Pos{})
	requireCaret(t, s.WithSelection(caret(Pos{5, 1})), Pos{2, len("👩🏽‍💻")})
}

func TestWordMovement(t *testing.T) {
	s := at("  café, two\n\n中文 end", Pos{})
	for _, want := range []Pos{
		{0, len("  café")}, {0, len("  café, two")}, {2, len("中")}, {2, len("中文")}, {2, len("中文 end")},
	} {
		s = s.Move(WordEnd, false)
		requireCaret(t, s, want)
	}
	for _, want := range []Pos{
		{2, len("中文 ")}, {2, len("中")}, {2, 0}, {0, len("  café, ")}, {0, len("  ")}, {},
	} {
		s = s.Move(WordStart, false)
		requireCaret(t, s, want)
	}
	s = s.Move(WordEnd, true)
	if s.Sel != selection(Pos{}, Pos{0, len("  café")}) {
		t.Fatalf("word selection = %+v", s.Sel)
	}
	s = at("don't👩🏽‍💻停", Pos{}).Move(WordEnd, false)
	requireCaret(t, s, Pos{0, len("don't")})
	s = s.Move(WordEnd, false)
	requireCaret(t, s, Pos{0, len("don't👩🏽‍💻")})
}
