package notegraph

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

func TestSimulationDeterminismAndConvergence(t *testing.T) {
	graph := RelationGraph{
		Nodes: []RelationNode{
			{ID: "a", X: 360, Y: 240, Radius: 6},
			{ID: "b", X: 360, Y: 240, Radius: 6},
			{ID: "c", X: 360, Y: 240, Radius: 6},
		},
		Edges: []RelationEdge{{ID: "ab", From: "a", To: "b", Distance: 78, Strength: 0.19}},
	}
	a := NewSimulation(graph, 720, 480)
	b := NewSimulation(graph, 720, 480)
	var maxFinalSpeed float64
	ticks := 0
	for a.Step() {
		if !b.Step() || !reflect.DeepEqual(a.Graph(), b.Graph()) {
			t.Fatalf("fixed-seed layouts diverged at step %d", ticks)
		}
		if ticks++; ticks > 400 {
			t.Fatal("simulation did not cool")
		}
	}
	if b.Step() || ticks < 300 || a.Alpha() >= alphaMin {
		t.Fatalf("cooled after %d steps with alpha %f", ticks, a.Alpha())
	}
	nodes := a.Graph().Nodes
	for i, node := range nodes {
		maxFinalSpeed = max(maxFinalSpeed, math.Hypot(node.VX, node.VY))
		if !finite(node.X) || !finite(node.Y) {
			t.Fatalf("nonfinite node: %+v", node)
		}
		for _, other := range nodes[:i] {
			if distance := math.Hypot(node.X-other.X, node.Y-other.Y); distance < node.Radius+other.Radius+2*collisionPadding-0.1 {
				t.Fatalf("overlapping nodes %s and %s at distance %.4f", node.ID, other.ID, distance)
			}
		}
	}
	if maxFinalSpeed > 0.1 {
		t.Fatalf("layout cooled while still moving at %.4f", maxFinalSpeed)
	}
	ab := math.Hypot(nodes[0].X-nodes[1].X, nodes[0].Y-nodes[1].Y)
	ac := math.Hypot(nodes[0].X-nodes[2].X, nodes[0].Y-nodes[2].Y)
	if ab >= ac {
		t.Fatalf("linked nodes did not stay closer than unlinked ones: ab=%f ac=%f", ab, ac)
	}
	frozen := a.Graph()
	if a.Step() || !reflect.DeepEqual(a.Graph(), frozen) {
		t.Fatal("idle step changed the graph")
	}
	if !reflect.DeepEqual(graph.Nodes[0], RelationNode{ID: "a", X: 360, Y: 240, Radius: 6}) {
		t.Fatal("input graph was mutated")
	}
}

func TestSimulationUpdateAndDrag(t *testing.T) {
	initial := RelationGraph{Nodes: []RelationNode{
		{ID: "card", X: 360, Y: 240, Radius: 7},
		{ID: "keep", X: 220, Y: 200, Radius: 12},
		{ID: "drop", X: 90, Y: 60, Radius: 10},
	}}
	s := NewSimulation(initial, 720, 480)
	if !s.Pin("card", 600, 520) || !s.Pin("card", 580, 510) || s.Pin("card", math.NaN(), 0) || s.Pin("missing", 0, 0) {
		t.Fatal("unexpected pin result")
	}
	for range 12 {
		s.Step()
	}
	before := s.Graph()
	if node := before.Nodes[0]; node.X != 580 || node.Y != 510 || node.VX != 0 || node.VY != 0 || !node.Pinned {
		t.Fatalf("fixed node moved: %+v", node)
	}
	s.Update(RelationGraph{
		Nodes: []RelationNode{{ID: "keep", Label: "更新", Radius: 5}, {ID: "new", Radius: 5}, {ID: "card", Radius: 9}},
		Edges: []RelationEdge{
			{From: "new", To: "card", Distance: 78, Strength: 0.19},
			{From: "new", To: "drop", Distance: 78, Strength: 0.19},
		},
	})
	after := s.Graph()
	keep, newNode, card := after.Nodes[0], after.Nodes[1], after.Nodes[2]
	if keep.X != before.Nodes[1].X || keep.Y != before.Nodes[1].Y || keep.VX != before.Nodes[1].VX ||
		keep.VY != before.Nodes[1].VY || keep.Label != "更新" || keep.Radius != 5 {
		t.Fatalf("existing node lost position, velocity or new metadata: %+v", keep)
	}
	if card.X != 580 || card.Y != 510 || !card.Pinned || len(after.Edges) != 1 || s.Pin("drop", 0, 0) {
		t.Fatalf("unexpected update: %+v", after)
	}
	if distance := math.Hypot(newNode.X-card.X, newNode.Y-card.Y); distance < 25.999 || distance > 49.001 {
		t.Fatalf("new node at distance %.3f from retained neighbor", distance)
	}
	after.Nodes[2].X = 0
	after.Edges[0].To = "drop"
	s.Resize(880, 640)
	s.Step()
	if graph := s.Graph(); graph.Nodes[2].X != 580 || graph.Edges[0].To != "card" {
		t.Fatalf("fixed node moved or snapshot aliases state: %+v", graph)
	}
	if !s.Unpin("card") || s.Unpin("card") || !s.Step() || s.Graph().Nodes[2].X == 580 {
		t.Fatal("released node did not rejoin simulation")
	}
	s.Update(RelationGraph{})
	if s.Step() || len(s.Graph().Nodes) != 0 {
		t.Fatal("empty simulation is not idle")
	}
}

func TestSimulationCollidesWithPinnedNode(t *testing.T) {
	s := NewSimulation(RelationGraph{Nodes: []RelationNode{
		{ID: "fixed", X: 360, Y: 240, Radius: 16, Pinned: true},
		{ID: "free", X: 360, Y: 240, Radius: 8},
	}}, 720, 480)
	for s.Step() {
	}
	fixed, free := s.Graph().Nodes[0], s.Graph().Nodes[1]
	if fixed.X != 360 || fixed.Y != 240 {
		t.Fatalf("fixed node moved: %+v", fixed)
	}
	// Centering is still applied during the final tick, leaving up to half a
	// point of residual overlap in the padded radii.
	if distance := math.Hypot(fixed.X-free.X, fixed.Y-free.Y); distance < 45.5 {
		t.Fatalf("overlap after cooling: distance %.4f", distance)
	}
}

func BenchmarkSimulationStep300Notes1000Edges(b *testing.B) {
	const notes, edges = 300, 1000
	graph := RelationGraph{
		Nodes: make([]RelationNode, notes),
		Edges: make([]RelationEdge, 0, edges),
	}
	for i := range graph.Nodes {
		id := fmt.Sprintf("note:%d", i)
		x, y := relationSeedPoint(id, i, notes, 720, 480)
		graph.Nodes[i] = RelationNode{ID: id, Type: RelationNote, X: x, Y: y, Radius: 8}
	}
	// Distinct undirected links with three complete rings and one partial ring.
	for gap := 1; len(graph.Edges) < edges; gap++ {
		for i := 0; i < notes && len(graph.Edges) < edges; i++ {
			j := (i + gap) % notes
			graph.Edges = append(graph.Edges, RelationEdge{
				From: graph.Nodes[i].ID, To: graph.Nodes[j].ID, Distance: 78, Strength: 0.19,
			})
		}
	}
	s := NewSimulation(graph, 720, 480)
	b.ReportAllocs()
	for b.Loop() {
		if s.Alpha() < alphaMin {
			s.Reheat(1)
		}
		s.Step()
	}
}
