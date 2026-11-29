package notegraph

import (
	"math"
	"slices"
)

const (
	alphaMin            = 0.003
	alphaDecay          = 0.018
	velocityRetention   = 0.66
	centerStrength      = 0.026
	activeCenter        = 0.022
	passiveCenter       = 0.004
	collisionPadding    = 11
	collisionStrength   = 0.76
	collisionIterations = 2
	chargeDistanceMin   = 18
	chargeDistanceMax   = 520
	barnesHutTheta      = 0.9
)

type simulationLink struct {
	from, to       int
	distance       float64
	strength, bias float64
}

// Simulation advances the layout one tick at a time. The caller owns the
// tick loop and uses the simulation from one goroutine.
type Simulation struct {
	graph         RelationGraph
	index         map[string]int
	links         []simulationLink
	charges       []float64
	positions     []graphPoint
	tree          graphTree
	width, height float64
	alpha         float64
	random        uint32
}

// NewSimulation copies the input graph and starts at alpha 1.
func NewSimulation(graph RelationGraph, width, height float64) *Simulation {
	s := &Simulation{width: viewportSize(width), height: viewportSize(height), alpha: 1, random: 1}
	s.Update(graph)
	return s
}

// Graph returns an independent snapshot of the current graph.
func (s *Simulation) Graph() RelationGraph {
	return RelationGraph{Nodes: slices.Clone(s.graph.Nodes), Edges: slices.Clone(s.graph.Edges)}
}

// Update replaces the topology while retaining positions, velocity and
// pinning by ID. New nodes with existing neighbors start near a neighbor.
func (s *Simulation) Update(graph RelationGraph) {
	previous, previousIndex := s.graph.Nodes, s.index
	s.index = make(map[string]int, len(graph.Nodes))
	nodes := slices.Clone(graph.Nodes)
	for i, node := range nodes {
		s.index[node.ID] = i
	}

	edges := make([]RelationEdge, 0, len(graph.Edges))
	neighbors := make(map[string]int)
	allDegrees := make([]int, len(nodes))
	s.links = s.links[:0]
	for _, edge := range graph.Edges {
		from, hasFrom := s.index[edge.From]
		to, hasTo := s.index[edge.To]
		if !hasFrom || !hasTo || from == to || !finite(edge.Distance) || !finite(edge.Strength) {
			continue
		}
		allDegrees[from]++
		allDegrees[to]++
		edges = append(edges, edge)
		s.links = append(s.links, simulationLink{from: from, to: to, distance: edge.Distance, strength: edge.Strength})
		if old, ok := previousIndex[edge.From]; ok {
			if _, exists := neighbors[edge.To]; !exists {
				neighbors[edge.To] = old
			}
		}
		if old, ok := previousIndex[edge.To]; ok {
			if _, exists := neighbors[edge.From]; !exists {
				neighbors[edge.From] = old
			}
		}
	}
	for i := range s.links {
		link := &s.links[i]
		link.bias = float64(allDegrees[link.from]) / float64(allDegrees[link.from]+allDegrees[link.to])
	}

	s.charges = slices.Grow(s.charges[:0], len(nodes))[:len(nodes)]
	s.positions = slices.Grow(s.positions[:0], len(nodes))[:len(nodes)]
	for i := range nodes {
		node := &nodes[i]
		if old, ok := previousIndex[node.ID]; ok {
			p := previous[old]
			node.X, node.Y, node.VX, node.VY, node.Pinned = p.X, p.Y, p.VX, p.VY, p.Pinned
		} else if j, ok := neighbors[node.ID]; ok && !node.Pinned {
			hash := stableGraphHash(node.ID)
			sin, cos := math.Sincos(float64(hash%360) * math.Pi / 180)
			distance := float64(26 + hash%24)
			p := previous[j]
			node.X, node.Y = p.X+cos*distance, p.Y+sin*distance
			node.VX, node.VY = p.VX*0.24, p.VY*0.24
		} else if !finite(node.X) || !finite(node.Y) {
			node.X, node.Y = relationSeedPoint(node.ID, i, len(nodes), s.width, s.height)
		}
		if node.Pinned || !finite(node.VX) || !finite(node.VY) {
			node.VX, node.VY = 0, 0
		}
		if !finite(node.Radius) || node.Radius < 0 {
			node.Radius = 0
		}
		node.Degree = allDegrees[i]
		s.charges[i] = 118 + float64(node.Degree)*13 + node.Radius*4.5
	}
	s.graph = RelationGraph{Nodes: nodes, Edges: edges}
	s.Reheat(0.35)
}

// Resize updates the world-space target center without changing positions.
func (s *Simulation) Resize(width, height float64) {
	width, height = viewportSize(width), viewportSize(height)
	if width != s.width || height != s.height {
		s.width, s.height = width, height
		s.Reheat(0.25)
	}
}

func viewportSize(size float64) float64 {
	if !finite(size) {
		return 1
	}
	return max(1, size)
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

// Alpha reports the current temperature.
func (s *Simulation) Alpha() float64 { return s.alpha }

// Reheat raises the temperature to at least alpha (clamped to 1).
func (s *Simulation) Reheat(alpha float64) {
	if finite(alpha) {
		s.alpha = max(s.alpha, min(1, alpha))
	}
}

// Pin moves a node to a fixed world-space position. Call it again to drag.
func (s *Simulation) Pin(id string, x, y float64) bool {
	i, ok := s.index[id]
	if !ok || !finite(x) || !finite(y) {
		return false
	}
	node := &s.graph.Nodes[i]
	node.X, node.Y, node.VX, node.VY, node.Pinned = x, y, 0, 0, true
	s.Reheat(0.22)
	return true
}

// Unpin releases a fixed node.
func (s *Simulation) Unpin(id string) bool {
	i, ok := s.index[id]
	if !ok || !s.graph.Nodes[i].Pinned {
		return false
	}
	s.graph.Nodes[i].Pinned = false
	s.Reheat(0.22)
	return true
}

// Step advances by one tick and reports whether a tick ran. A cooled or
// empty simulation is idle until it receives a change or is reheated.
func (s *Simulation) Step() bool {
	nodes := s.graph.Nodes
	if len(nodes) == 0 || s.alpha < alphaMin {
		return false
	}
	s.alpha *= 1 - alphaDecay
	s.applyLinks(nodes)
	for i, node := range nodes {
		s.positions[i] = graphPoint{node.X, node.Y}
	}
	s.tree.build(s.positions)
	s.tree.aggregate(1, s.charges)
	for i := range nodes {
		if !nodes[i].Pinned {
			s.applyCharge(&nodes[i], i, 1)
		}
	}
	s.applyCenter(nodes)
	maxRadius := 0.0
	for _, node := range nodes {
		maxRadius = max(maxRadius, node.Radius)
	}
	for range collisionIterations {
		for i, node := range nodes {
			s.positions[i] = graphPoint{node.X + node.VX, node.Y + node.VY}
		}
		s.tree.build(s.positions)
		for i := range nodes {
			reach := nodes[i].Radius + maxRadius + 2*collisionPadding
			s.applyCollisions(nodes, i, 1, reach*reach)
		}
	}
	for i := range nodes {
		node := &nodes[i]
		node.VX *= velocityRetention
		node.VY *= velocityRetention
		node.X += node.VX
		node.Y += node.VY
	}
	return true
}

func (s *Simulation) applyLinks(nodes []RelationNode) {
	for _, link := range s.links {
		a, b := &nodes[link.from], &nodes[link.to]
		if a.Pinned && b.Pinned {
			continue
		}
		dx := b.X + b.VX - a.X - a.VX
		dy := b.Y + b.VY - a.Y - a.VY
		dx, dy = s.separate(dx, dy)
		distance := math.Hypot(dx, dy)
		force := (distance - link.distance) / distance * s.alpha * link.strength
		if !a.Pinned {
			a.VX += dx * force * (1 - link.bias)
			a.VY += dy * force * (1 - link.bias)
		}
		if !b.Pinned {
			b.VX -= dx * force * link.bias
			b.VY -= dy * force * link.bias
		}
	}
}

func (s *Simulation) applyCenter(nodes []RelationNode) {
	x, y := s.width/2, s.height/2
	var sumX, sumY float64
	for _, node := range nodes {
		sumX += node.X
		sumY += node.Y
	}
	dx := (sumX/float64(len(nodes)) - x) * centerStrength
	dy := (sumY/float64(len(nodes)) - y) * centerStrength
	for i := range nodes {
		node := &nodes[i]
		if node.Pinned {
			continue
		}
		node.X -= dx
		node.Y -= dy
		strength := passiveCenter
		if node.Active || node.Selected {
			strength = activeCenter
		}
		node.VX += (x - node.X) * s.alpha * strength
		node.VY += (y - node.Y) * s.alpha * strength
	}
}

func (s *Simulation) applyCharge(node *RelationNode, i, index int) {
	quad := &s.tree.quads[index]
	p := s.positions[i]
	maxDistanceSq := float64(chargeDistanceMax * chargeDistanceMax)
	boundsDistanceSq := quad.distanceSquared(p)
	if boundsDistanceSq >= maxDistanceSq {
		return
	}
	if quad.head != 0 {
		for j := quad.head; j != 0; j = s.tree.next[j-1] {
			if j-1 != i {
				s.repel(node, p, s.positions[j-1], s.charges[j-1])
			}
		}
		return
	}
	dx, dy := p.x-quad.center.x, p.y-quad.center.y
	distanceSq := dx*dx + dy*dy
	width := quad.half * 2
	// A cell containing this node must be opened to avoid self-repulsion.
	if boundsDistanceSq > 0 && width*width < distanceSq*barnesHutTheta*barnesHutTheta && distanceSq < maxDistanceSq {
		s.repel(node, p, quad.center, quad.weight)
		return
	}
	for _, child := range quad.children {
		if child != 0 {
			s.applyCharge(node, i, child)
		}
	}
}

func (s *Simulation) repel(node *RelationNode, p, other graphPoint, charge float64) {
	dx, dy := p.x-other.x, p.y-other.y
	distanceSq := dx*dx + dy*dy
	if distanceSq >= chargeDistanceMax*chargeDistanceMax {
		return
	}
	dx, dy = s.separate(dx, dy)
	if distanceSq < chargeDistanceMin*chargeDistanceMin {
		distanceSq = chargeDistanceMin * math.Hypot(dx, dy)
	}
	force := s.alpha * charge / distanceSq
	node.VX += dx * force
	node.VY += dy * force
}

func (s *Simulation) applyCollisions(nodes []RelationNode, i, index int, reachSquared float64) {
	quad := &s.tree.quads[index]
	if quad.distanceSquared(s.positions[i]) >= reachSquared {
		return
	}
	if quad.head != 0 {
		for j := quad.head; j != 0; j = s.tree.next[j-1] {
			if j-1 > i {
				s.collide(&nodes[i], &nodes[j-1])
			}
		}
		return
	}
	for _, child := range quad.children {
		if child != 0 {
			s.applyCollisions(nodes, i, child, reachSquared)
		}
	}
}

func (s *Simulation) collide(a, b *RelationNode) {
	if a.Pinned && b.Pinned {
		return
	}
	dx := a.X + a.VX - b.X - b.VX
	dy := a.Y + a.VY - b.Y - b.VY
	ra, rb := a.Radius+collisionPadding, b.Radius+collisionPadding
	radius := ra + rb
	if dx*dx+dy*dy >= radius*radius {
		return
	}
	dx, dy = s.separate(dx, dy)
	distance := math.Hypot(dx, dy)
	force := (radius - distance) / distance * collisionStrength
	aShare := rb * rb / (ra*ra + rb*rb)
	switch {
	case a.Pinned:
		aShare = 0
	case b.Pinned:
		aShare = 1
	}
	a.VX += dx * force * aShare
	a.VY += dy * force * aShare
	b.VX -= dx * force * (1 - aShare)
	b.VY -= dy * force * (1 - aShare)
}

// separate breaks exact overlaps with the simulation's repeatable seed.
func (s *Simulation) separate(dx, dy float64) (float64, float64) {
	if dx == 0 && dy == 0 {
		s.random = 1664525*s.random + 1013904223
		angle := float64(s.random) * (2 * math.Pi / (1 << 32))
		sin, cos := math.Sincos(angle)
		return cos * 1e-6, sin * 1e-6
	}
	return dx, dy
}
