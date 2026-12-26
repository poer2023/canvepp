package main

import (
	"strings"
	"testing"
)

func TestCachedReadingPrefixes(t *testing.T) {
	for _, raw := range []string{"微信读书 Cover", "松 柏", "品牌色板\n灵感", "阿里巴巴、上海", "文档 - 飞书", "ASCII only"} {
		text := normalizeSearchText(raw)
		var prefixes readingPrefixes
		for _, term := range []string{"wx", "zzzzzz", "wxds", "weixindushu", "weiXduS", "ｗｘｄｓ Cover", "w", "sb", "ppseban", "linggan", "ali", "aLbb", "sh", "飞书文档", "ascii"} {
			q := parseLibraryQuery(term)
			if got, want := q.matchesNormalized(text, &prefixes), q.matches(raw); got != want {
				t.Errorf("cached %q in %q: got %v, want %v", term, raw, got, want)
			}
		}
		// Every two-letter prefix must agree with an uncached search, including
		// initials on either side of punctuation and one-letter syllables.
		for a := byte('a'); a <= 'z'; a++ {
			for b := byte('a'); b <= 'z'; b++ {
				q := libraryQuery{string([]byte{a, b})}
				if q.matchesNormalized(text, &prefixes) != q.matches(raw) {
					t.Fatalf("%q: prefix %q changed the result", raw, q[0])
				}
			}
		}
	}
}

func TestCanvasReadingPrefixesFollowEdits(t *testing.T) {
	_, e, note, _ := noteLinkFixture()
	if _, ok := e.matchCanvas(parseLibraryQuery("wxds")); ok {
		t.Fatal("unexpected match before editing")
	}
	updated := *e.Node(note.ID)
	updated.Config.Text = "微信读书"
	e.Edit(updated)
	if id, ok := e.matchCanvas(parseLibraryQuery("wxds")); !ok || id != note.ID {
		t.Fatal("cached miss survived an edit")
	}
	if _, ok := e.matchCanvas(parseLibraryQuery("ppseban")); ok {
		t.Fatal("old pinyin match survived an edit")
	}
}

func BenchmarkCanvasSearchFirstLatinQuery(b *testing.B) {
	e := newEditor(Project{ID: "bench", Name: "样本画布"}, nil, nil)
	body := strings.Repeat("段落品牌色板 check mockups and confirm the visual direction\n", 30)
	for range 300 {
		n := newNode(e.Project.ID, Point{})
		n.Kind, n.Config.Text = textNodeKind, body
		e.Project.Graph.Nodes = append(e.Project.Graph.Nodes, n)
	}
	e.reindex()
	q := parseLibraryQuery("missing")
	b.ReportAllocs()
	for b.Loop() {
		e.textSearch = canvasTextSearch{}
		if _, ok := e.matchCanvas(q); ok || len(e.textSearch.entries) != 300 {
			b.Fatal("unexpected match")
		}
	}
}
