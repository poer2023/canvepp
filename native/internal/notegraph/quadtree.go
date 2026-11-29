package notegraph

import (
	"math"
	"slices"
)

type graphPoint struct{ x, y float64 }

type graphQuad struct {
	mid, center graphPoint
	half        float64
	weight      float64
	children    [4]int
	head        int // One-based node index, zero for an internal quad.
}

func (q *graphQuad) distanceSquared(p graphPoint) float64 {
	dx := max(0, math.Abs(p.x-q.mid.x)-q.half)
	dy := max(0, math.Abs(p.y-q.mid.y)-q.half)
	return dx*dx + dy*dy
}

func (q *graphQuad) quadrant(p graphPoint) int {
	i := 0
	if p.x >= q.mid.x {
		i++
	}
	if p.y >= q.mid.y {
		i += 2
	}
	return i
}

// graphTree reuses memory across ticks. Leaves keep a list for coincident
// points and for points too close to subdivide at the maximum depth.
type graphTree struct {
	quads  []graphQuad // Index zero is reserved. The root is at index one.
	next   []int
	points []graphPoint
}

func (t *graphTree) build(points []graphPoint) {
	t.points = points
	t.next = slices.Grow(t.next[:0], len(points))[:len(points)]
	lo, hi := points[0], points[0]
	for _, p := range points[1:] {
		lo.x, lo.y = min(lo.x, p.x), min(lo.y, p.y)
		hi.x, hi.y = max(hi.x, p.x), max(hi.y, p.y)
	}
	mid := graphPoint{lo.x/2 + hi.x/2, lo.y/2 + hi.y/2}
	half := max(1, hi.x/2-lo.x/2, hi.y/2-lo.y/2)
	t.quads = append(t.quads[:0], graphQuad{}, graphQuad{mid: mid, half: half})
	for i := range points {
		t.insert(i)
	}
}

func (t *graphTree) insert(i int) {
	p := t.points[i]
	index := 1
	for depth := 0; ; depth++ {
		q := t.quads[index]
		if q.head != 0 {
			old := t.points[q.head-1]
			if depth == 24 || old == p {
				t.next[i] = q.head
				t.quads[index].head = i + 1
				return
			}
			child := t.child(index, q.quadrant(old))
			t.quads[child].head = q.head
			t.quads[index].head = 0
		} else if q.children == [4]int{} {
			t.next[i] = 0
			t.quads[index].head = i + 1
			return
		}
		index = t.child(index, q.quadrant(p))
	}
}

func (t *graphTree) child(parent, quadrant int) int {
	q := &t.quads[parent]
	if child := q.children[quadrant]; child != 0 {
		return child
	}
	half := q.half / 2
	mid := q.mid
	if quadrant&1 == 0 {
		mid.x -= half
	} else {
		mid.x += half
	}
	if quadrant&2 == 0 {
		mid.y -= half
	} else {
		mid.y += half
	}
	child := len(t.quads)
	q.children[quadrant] = child
	t.quads = append(t.quads, graphQuad{mid: mid, half: half})
	return child
}

func (t *graphTree) aggregate(index int, weights []float64) {
	q := &t.quads[index]
	var x, y, total float64
	if q.head != 0 {
		for j := q.head; j != 0; j = t.next[j-1] {
			p, weight := t.points[j-1], weights[j-1]
			x, y = x+p.x*weight, y+p.y*weight
			total += weight
		}
	} else {
		for _, child := range q.children {
			if child == 0 {
				continue
			}
			t.aggregate(child, weights)
			c := t.quads[child]
			x, y = x+c.center.x*c.weight, y+c.center.y*c.weight
			total += c.weight
		}
	}
	q.center, q.weight = graphPoint{x / total, y / total}, total
}
