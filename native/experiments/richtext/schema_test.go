package richtext

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	rich "github.com/nsgo-dev/nsgo/base/richeditor"
)

func TestSchemaSubset(t *testing.T) {
	s, err := newSession("开头", nil)
	if err != nil {
		t.Fatal(err)
	}
	schema := s.State().Schema
	wantNodes := strings.Fields("bulletList doc heading listItem orderedList paragraph taskItem taskList text")
	wantMarks := strings.Fields("bold code italic link strike")
	if nodes, marks := slices.Sorted(maps.Keys(schema.Nodes)), slices.Sorted(maps.Keys(schema.Marks)); !slices.Equal(nodes, wantNodes) || !slices.Equal(marks, wantMarks) {
		t.Fatalf("nodes=%v marks=%v", nodes, marks)
	}
	for _, source := range []string{"#### 超出标题级别\n", "- 一\n  - 二\n    - 三\n"} {
		if _, err := parseNote(schema, source); err == nil {
			t.Fatalf("accepted out-of-scope document %q", source)
		}
	}
	s.RunNamed("setHeading", rich.Attrs{"level": 4})
	if got := s.State().Doc.FirstChild().Type.Name; got != "paragraph" {
		t.Fatalf("heading command bypassed validation: %s", got)
	}
	if !s.HandleKey("Alt-Mod-3") || s.State().Doc.FirstChild().AttrNum("level") != 3 {
		t.Fatal("H3 shortcut did not apply")
	}
	if s.HandleKey("Alt-Mod-4") {
		t.Fatal("H4 shortcut is active")
	}
	doc, err := parseNote(schema, "- 一\n  - 二\n  - 三\n")
	if err != nil {
		t.Fatal(err)
	}
	s.SetContent(doc)
	var pos int
	s.State().Doc.Descendants(func(node *rich.Node, at int, _ *rich.Node, _ int) bool {
		if node.Type.Name == "paragraph" && node.TextContent() == "三" {
			pos = at + 1
		}
		return true
	})
	s.Dispatch(s.State().Tr().SetSelection(rich.TextSelectionAt(s.State().Doc, pos, pos)))
	var proposed *rich.Transaction
	s.DispatchTransaction = func(tr *rich.Transaction) { proposed = tr }
	if !s.HandleKey("Tab") || proposed == nil || withinListDepth(proposed.Doc, 0) {
		t.Fatal("Tab did not propose the third level")
	}
	if err := s.Apply(proposed); err != nil || !s.State().Doc.Eq(doc) {
		t.Fatalf("third-level transaction was not filtered: %s, err=%v", s.Markdown(), err)
	}
	t.Logf("nodes=%v marks=%v; H4 import/command and third-level import/Tab rejected", wantNodes, wantMarks)
}

type markdownCase struct{ name, source, expected string }

type markdownResult struct{ stable, preserved, semantic bool }

func generatedMarkdown(index int, rng *rand.Rand) markdownCase {
	words := []string{"画布", "丰收", "hello", "mañana", "e\u0301", "𠮷", "🌱", "42"}
	word := func() string { return words[rng.IntN(len(words))] + fmt.Sprint(rng.IntN(10000)) }
	first, second, third := word(), word(), word()
	switch index % 10 {
	case 0:
		return markdownCase{"heading", strings.Repeat("#", rng.IntN(3)+1) + " " + first + "\n\n" + second, first + "\n\n" + second}
	case 1:
		return markdownCase{"marks", "**" + first + "** *" + second + "* ~~" + third + "~~", first + " " + second + " " + third}
	case 2:
		return markdownCase{"nested-bullet", "- " + first + "\n  - " + second + "\n- " + third, first + "\n" + second + "\n" + third}
	case 3:
		return markdownCase{"nested-ordered", "9. " + first + "\n   1. " + second + "\n10. " + third, first + "\n" + second + "\n" + third}
	case 4:
		return markdownCase{"nested-task", "- [x] " + first + "\n  - [ ] " + second + "\n- [ ] " + third, first + "\n" + second + "\n" + third}
	case 5:
		return markdownCase{"mixed-task-ordered", "- [x] " + first + "\n  1. " + second + "\n- [ ] " + third, first + "\n" + second + "\n" + third}
	case 6:
		return markdownCase{"code", "`" + first + "`", first}
	case 7:
		return markdownCase{"code-with-backtick", "`` " + first + "`" + second + " ``", first + "`" + second}
	case 8:
		return markdownCase{"link", "[" + first + "](https://example.com/" + fmt.Sprint(rng.IntN(100)) + ")", first}
	default:
		return markdownCase{"link-with-unbalanced-paren", "[" + first + "](<https://example.com/" + fmt.Sprint(rng.IntN(100)) + ")>)", first}
	}
}

func rounds(t *testing.T, schema *rich.Schema, example markdownCase) (markdownResult, string) {
	t.Helper()
	original, err := parseNote(schema, example.source)
	if err != nil {
		t.Fatal(err)
	}
	first := rich.WriteMarkdown(original)
	a, err := parseNote(schema, first)
	if err != nil {
		t.Fatalf("first round %q: %v", first, err)
	}
	second := rich.WriteMarkdown(a)
	b, err := parseNote(schema, second)
	if err != nil {
		t.Fatalf("second round %q: %v", second, err)
	}
	result := markdownResult{
		stable:    first == second,
		preserved: rich.PlainText(original) == example.expected && rich.PlainText(a) == example.expected && rich.PlainText(b) == example.expected,
		semantic:  original.Eq(a) && a.Eq(b),
	}
	return result, fmt.Sprintf("source=%q first=%q second=%q text=[%q %q %q]", example.source, first, second, rich.PlainText(original), rich.PlainText(a), rich.PlainText(b))
}

func TestMarkdown1000(t *testing.T) {
	built, err := rich.Build(noteExtensions()...)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(52, 229))
	type totals struct{ stable, preserved, semantic int }
	byCase := map[string]totals{}
	var all totals
	for i := range 1000 {
		example := generatedMarkdown(i, rng)
		result, details := rounds(t, built.Schema, example)
		count := byCase[example.name]
		if result.stable {
			count.stable++
			all.stable++
		}
		if result.preserved {
			count.preserved++
			all.preserved++
		}
		if result.semantic {
			count.semantic++
			all.semantic++
		}
		byCase[example.name] = count
		if i < 10 && result != (markdownResult{true, true, true}) {
			t.Logf("%s sample %d: %s", example.name, i, details)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(byCase)) {
		count := byCase[name]
		t.Logf("%s: stable=%d/100 text=%d/100 tree=%d/100", name, count.stable, count.preserved, count.semantic)
	}
	t.Logf("PCG(52,229): stable=%d/1000 text=%d/1000 tree=%d/1000", all.stable, all.preserved, all.semantic)
	if want := (totals{stable: 700, preserved: 600, semantic: 600}); all != want {
		t.Fatalf("pinned SDK result changed: got %+v want %+v", all, want)
	}
}

func TestEditorProducedMarkdown(t *testing.T) {
	for _, example := range []struct{ name, plaintext, restored, nodeType string }{
		{"thematic-break", "---", "", "paragraph"},
		{"literal-heading", "# 标题", "标题", "heading"},
		{"literal-html", "<b>丢字</b>", "丢字", "paragraph"},
		{"literal-number", "1. 数字", "数字", "orderedList"},
		{"literal-quote", "> 引用正文", "", "paragraph"},
	} {
		t.Run(example.name, func(t *testing.T) {
			s, err := newSession("", nil)
			if err != nil {
				t.Fatal(err)
			}
			s.TypeText(example.plaintext, nil)
			if got := s.Text(); got != example.plaintext || s.State().Doc.FirstChild().Type.Name != "paragraph" {
				t.Fatalf("expected a legal paragraph, got %q (%s)", got, s.State().Doc)
			}
			doc, err := parseNote(s.State().Schema, s.Markdown())
			if err != nil {
				t.Fatal(err)
			}
			restored, nodeType := rich.PlainText(doc), doc.FirstChild().Type.Name
			t.Logf("typed=%q serialized=%q restored=%q type=%s", s.Text(), s.Markdown(), restored, nodeType)
			if restored != example.restored || nodeType != example.nodeType {
				t.Fatalf("pinned-SDK result changed: want text %q with %s", example.restored, example.nodeType)
			}
		})
	}
}
