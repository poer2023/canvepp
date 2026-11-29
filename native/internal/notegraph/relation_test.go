package notegraph

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
)

func TestExtractRelationRefs(t *testing.T) {
	doc := notedoc.Doc{Blocks: []notedoc.Block{
		{Kind: notedoc.Heading, Runs: []notedoc.Run{{Text: "[[ 封面  设计"}, {Text: "#章节|别名]]", Marks: notedoc.Bold}}},
		{Kind: notedoc.Bullet, Runs: []notedoc.Run{{Text: "#交付 #MiXeD #mixed #a x#ignored #版式_2"}}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "[[封面 设计^段落]] [[|无目标]] [[版本_2]]", Link: "https://example.test/#private"}}},
		{Kind: notedoc.Image, Image: &notedoc.ImageAttrs{Alt: "[[不收录图片说明]] #图片"}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "[[跨"}}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "块]] [[" + strings.Repeat("🚀", 33) + "]]"}}},
	}}
	want := []RelationRef{
		{Key: "wiki:封面 设计", Label: "封面 设计", Kind: RelationWiki},
		{Key: "wiki:版本_2", Label: "版本_2", Kind: RelationWiki},
		{Key: "tag:交付", Label: "#交付", Kind: RelationTag},
		{Key: "tag:mixed", Label: "#mixed", Kind: RelationTag},
		{Key: "tag:版式_2", Label: "#版式_2", Kind: RelationTag},
	}
	if got := ExtractRelationRefs(doc); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestBuildRelationGraph(t *testing.T) {
	notes := []Note{
		{ID: "a", Title: "首发", Doc: notedoc.FromPlainText("2026-10-09 [[B   ETA|别名]] [[待建]] #交付 [[首发]]\n2026-10-09 #交付")},
		{ID: "b", Title: "B ETA", Doc: notedoc.FromPlainText("2026-10-10 [[首发]] #交付")},
		{ID: "c", Title: "无日期", Doc: notedoc.FromPlainText("[[首发]]")},
	}
	entries := BuildCalendarEntries(notes)
	graph := BuildRelationGraph(notes, entries, "a", "2026-10-10")
	if len(graph.Nodes) != 6 || len(graph.Edges) != 6 {
		t.Fatalf("got %+v", graph)
	}
	nodes := make(map[string]RelationNode)
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
	}
	a, b := nodes["note:a"], nodes["note:b"]
	if !a.Selected || !a.Active || !b.Active || b.Selected || a.Degree != 4 || b.Degree != 3 ||
		math.Abs(a.Radius-(4.2+math.Sqrt(5)*1.85+6)) > 1e-9 {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
	if tag, wiki := nodes["term:tag:交付"], nodes["term:wiki:待建"]; tag.RefKind != RelationTag || wiki.RefKind != RelationWiki ||
		tag.Degree != 2 || !tag.Active || wiki.Degree != 1 || !wiki.Active {
		t.Fatalf("tag=%+v wiki=%+v", tag, wiki)
	}
	if _, ok := nodes["note:c"]; ok {
		t.Fatal("undated unselected note was included")
	}
	seen := make(map[[2]string]bool)
	for _, edge := range graph.Edges {
		pair := [2]string{min(edge.From, edge.To), max(edge.From, edge.To)}
		if seen[pair] || !edge.Active {
			t.Errorf("unexpected edge %+v", edge)
		}
		seen[pair] = true
		switch nodes[edge.To].Type {
		case RelationNote:
			if edge.Distance != 78 || edge.Strength != 0.19 {
				t.Errorf("note edge %+v", edge)
			}
		case RelationDate:
			if edge.Distance != 118 || edge.Strength != 0.055 {
				t.Errorf("date edge %+v", edge)
			}
		case RelationTerm:
			wantDistance, wantStrength := 92.0, 0.11
			if nodes[edge.To].RefKind == RelationTag {
				wantDistance, wantStrength = 72, 0.15
			}
			if edge.Distance != wantDistance || edge.Strength != wantStrength {
				t.Errorf("term edge %+v", edge)
			}
		}
	}
	connected := BuildRelationGraphConnectedSet(graph, "note:b")
	want := map[string]struct{}{"note:b": {}, "note:a": {}, "date:2026-10-10": {}, "term:tag:交付": {}}
	if !reflect.DeepEqual(connected, want) || len(BuildRelationGraphConnectedSet(graph, "")) != len(graph.Nodes) {
		t.Fatalf("unexpected connected set: %v", connected)
	}
	if got := BuildRelationGraph(notes, entries, "a", "2026-10-10"); !reflect.DeepEqual(got, graph) {
		t.Fatal("graph build is not deterministic")
	}

	graph = BuildRelationGraph(notes, entries, "c", "")
	if graph.Nodes[0].ID != "note:c" || !graph.Nodes[0].Selected || graph.Nodes[0].Degree != 1 {
		t.Fatalf("undated selected node: %+v", graph.Nodes[0])
	}
}

func TestBuildRelationGraphLimits(t *testing.T) {
	var notes []Note
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i := range 200 {
		key := DateKey(start.AddDate(0, 0, i))
		notes = append(notes, Note{ID: fmt.Sprintf("%03d", i), Doc: notedoc.FromPlainText(fmt.Sprintf("%s #tag%03d #common", key, i))})
	}
	graph := BuildRelationGraph(notes, BuildCalendarEntries(notes), "199", "2026-01-01")
	counts := make(map[RelationNodeType]int)
	nodes := make(map[string]RelationNode)
	for _, node := range graph.Nodes {
		counts[node.Type]++
		nodes[node.ID] = node
	}
	if counts[RelationNote] != MaxRelationNotes || counts[RelationDate] != MaxRelationDates || counts[RelationTerm] != MaxRelationTerms {
		t.Fatalf("bad limits: %v", counts)
	}
	for _, id := range []string{"note:199", "date:2026-01-01", "term:tag:tag199", "term:tag:common"} {
		if !nodes[id].Active {
			t.Errorf("priority node missing or inactive: %s", id)
		}
	}
	if _, ok := nodes["date:2026-01-02"]; ok {
		t.Error("date tie did not prefer later date")
	}
	degree := make(map[string]int)
	for _, edge := range graph.Edges {
		degree[edge.From]++
		degree[edge.To]++
	}
	for id, n := range degree {
		if node, ok := nodes[id]; !ok || node.Degree != n {
			t.Errorf("invalid endpoint or degree: %q, %d", id, n)
		}
	}
}

func TestFitAndHitTestRelationGraph(t *testing.T) {
	nodes := []RelationNode{{ID: "a", X: 100, Y: 80, Radius: 10}, {ID: "b", X: 200, Y: 80, Radius: 10}}
	transform := FitRelationGraphToCanvas(nodes, 240, 180, GraphTransform{}, false)
	if transform.Scale != 1 || transform.X != -30 || transform.Y != 10 {
		t.Fatalf("unexpected fit %+v", transform)
	}
	custom := GraphTransform{X: 12, Y: -5, Scale: 0.5}
	if got := FitRelationGraphToCanvas(nodes, 240, 180, custom, false); got != custom {
		t.Errorf("pan/zoom lost: %+v", got)
	}
	if got := FitRelationGraphToCanvas(nodes, 240, 180, custom, true); got != transform {
		t.Errorf("forced fit got %+v", got)
	}
	if got := FitRelationGraphToCanvas(nil, 240, 180, custom, false); got != (GraphTransform{Scale: 1}) {
		t.Errorf("empty graph fit: %+v", got)
	}
	if got, ok := HitTestRelationGraphNode(nodes, custom, 72, 35); !ok || got.ID != "a" {
		t.Errorf("node not hit near transformed edge: %+v", got)
	}
	if got, ok := HitTestRelationGraphNode(nodes, custom, 82, 35); ok {
		t.Errorf("hit outside: %+v", got)
	}
	nodes[1].X = 105
	if got, ok := HitTestRelationGraphNode(nodes, GraphTransform{}, 104, 80); !ok || got.ID != "b" {
		t.Errorf("did not pick nearest node: %+v", got)
	}
}
