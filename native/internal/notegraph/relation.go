package notegraph

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"canvepp/native/internal/notedoc"
)

const (
	MaxRelationNotes = 180
	MaxRelationDates = 90
	MaxRelationTerms = 90
)

type RelationNodeType string

const (
	RelationNote RelationNodeType = "note"
	RelationDate RelationNodeType = "date"
	RelationTerm RelationNodeType = "term"
)

type RelationRefKind string

const (
	RelationWiki RelationRefKind = "wiki"
	RelationTag  RelationRefKind = "tag"
)

type RelationRef struct {
	Key, Label string
	Kind       RelationRefKind
}

type RelationNode struct {
	ID               string
	Type             RelationNodeType
	Label            string
	NoteID, DateKey  string
	RefKind          RelationRefKind // Set for term nodes.
	X, Y, VX, VY     float64
	Degree           int
	Radius           float64
	Active, Selected bool
	Pinned           bool
}

type RelationEdge struct {
	ID, From, To       string
	Active             bool
	Distance, Strength float64
}

type RelationGraph struct {
	Nodes []RelationNode
	Edges []RelationEdge
}

var (
	wikiPattern = regexp.MustCompile(`\[\[([^\]\r\n]{1,64})\]\]`)
	tagPattern  = regexp.MustCompile(`(?:^|[\s\p{Z}\v\x{FEFF}])#([\p{L}\p{N}_-]{2,32})`)
)

// NormalizeWikiLinkLabel returns the target before an alias, heading or block anchor.
func NormalizeWikiLinkLabel(value string) string {
	if i := strings.IndexAny(value, "|#^"); i >= 0 {
		value = value[:i]
	}
	return strings.Join(strings.Fields(value), " ")
}

// NormalizeRelationTarget is the lookup key for a note title or wiki target.
func NormalizeRelationTarget(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

// ExtractRelationRefs reads visible run text, with wiki references first and
// tags second. Each normalized key appears once, with its last spelling.
func ExtractRelationRefs(doc notedoc.Doc) []RelationRef {
	var refs []RelationRef
	index := make(map[string]int)
	record := func(label string, kind RelationRefKind) {
		key := string(kind) + ":" + NormalizeRelationTarget(label)
		if kind == RelationTag {
			label = "#" + label
		}
		ref := RelationRef{Key: key, Label: label, Kind: kind}
		if i, ok := index[key]; ok {
			refs[i] = ref
		} else {
			index[key] = len(refs)
			refs = append(refs, ref)
		}
	}

	VisitRelationSpans(relationText(doc), func(span RelationSpan) {
		record(span.Label, span.Kind)
	})
	return refs
}

// RelationSpan locates a reference in the visible text by byte offset.
// Tag labels omit the hash; wiki labels omit aliases and anchors.
type RelationSpan struct {
	Start, End int
	Label      string
	Kind       RelationRefKind
}

// VisitRelationSpans uses the same recognition rules as ExtractRelationRefs.
func VisitRelationSpans(plain string, visit func(RelationSpan)) {
	if strings.Contains(plain, "[[") {
		for _, match := range wikiPattern.FindAllStringSubmatchIndex(plain, -1) {
			raw := plain[match[2]:match[3]]
			// The original 64-character limit is in UTF-16 code units.
			units := 0
			for _, r := range raw {
				units += utf16.RuneLen(r)
			}
			if label := NormalizeWikiLinkLabel(raw); label != "" && units <= 64 {
				visit(RelationSpan{match[0], match[1], label, RelationWiki})
			}
		}
	}
	if strings.Contains(plain, "#") {
		for _, match := range tagPattern.FindAllStringSubmatchIndex(plain, -1) {
			visit(RelationSpan{match[2] - 1, match[3], plain[match[2]:match[3]], RelationTag})
		}
	}
}

// BuildRelationGraph includes dated notes and the selected note. It resolves
// wiki targets against the visible titles and combines parallel edges.
func BuildRelationGraph(notes []Note, entries []CalendarEntry, selectedNoteID, activeDateKey string) RelationGraph {
	noteCounts, dateCounts := make(map[string]int), make(map[string]int)
	activeNotes, activeDates := make(map[string]bool), make(map[string]bool)
	for _, entry := range entries {
		noteCounts[entry.NoteID]++
		dateCounts[entry.DateKey]++
		if entry.DateKey == activeDateKey {
			activeNotes[entry.NoteID] = true
		}
		if entry.NoteID == selectedNoteID || entry.DateKey == activeDateKey {
			activeDates[entry.DateKey] = true
		}
	}

	var visible []Note
	for _, note := range notes {
		if noteCounts[note.ID] > 0 || note.ID == selectedNoteID {
			visible = append(visible, note)
		}
	}
	slices.SortStableFunc(visible, func(a, b Note) int {
		return compareRelationRank(a.ID == selectedNoteID, b.ID == selectedNoteID, noteCounts[a.ID], noteCounts[b.ID])
	})
	visible = visible[:min(len(visible), MaxRelationNotes)]
	dates := make([]string, 0, len(dateCounts))
	for key := range dateCounts {
		dates = append(dates, key)
	}
	slices.SortFunc(dates, func(a, b string) int {
		return cmp.Or(compareRelationRank(a == activeDateKey, b == activeDateKey, dateCounts[a], dateCounts[b]), cmp.Compare(b, a))
	})
	dates = dates[:min(len(dates), MaxRelationDates)]

	titles := make(map[string]string, len(visible))
	noteTitles := make(map[string]string, len(visible))
	for _, note := range visible {
		title := note.DisplayTitle()
		noteTitles[note.ID] = title
		titles[NormalizeRelationTarget(title)] = note.ID
	}

	refs := make(map[string][]RelationRef, len(visible))
	termByKey, termCounts := make(map[string]RelationRef), make(map[string]int)
	selectedTerms := make(map[string]bool)
	for _, note := range visible {
		refs[note.ID] = ExtractRelationRefs(note.Doc)
		for _, ref := range refs[note.ID] {
			if note.ID == selectedNoteID {
				selectedTerms[ref.Key] = true
			}
			if ref.Kind == RelationWiki && titles[NormalizeRelationTarget(ref.Label)] != "" {
				continue
			}
			termByKey[ref.Key] = ref
			termCounts[ref.Key]++
		}
	}
	terms := make([]RelationRef, 0, len(termByKey))
	for _, ref := range termByKey {
		terms = append(terms, ref)
	}
	slices.SortFunc(terms, func(a, b RelationRef) int {
		return cmp.Or(compareRelationRank(selectedTerms[a.Key], selectedTerms[b.Key], termCounts[a.Key], termCounts[b.Key]),
			cmp.Compare(a.Label, b.Label), cmp.Compare(a.Key, b.Key))
	})
	terms = terms[:min(len(terms), MaxRelationTerms)]

	var graph RelationGraph
	nodeIndex := make(map[string]int, len(visible)+len(dates)+len(terms))
	addNode := func(node RelationNode, i, total int) {
		node.X, node.Y = relationSeedPoint(node.ID, i, total, 720, 480)
		nodeIndex[node.ID] = len(graph.Nodes)
		graph.Nodes = append(graph.Nodes, node)
	}
	for i, note := range visible {
		selected := note.ID == selectedNoteID
		addNode(RelationNode{ID: "note:" + note.ID, Type: RelationNote, Label: noteTitles[note.ID], NoteID: note.ID,
			Active: selected || activeNotes[note.ID], Selected: selected}, i, len(visible))
	}
	for i, key := range dates {
		_, label, ok := strings.Cut(key, "-")
		if !ok {
			label = key
		}
		addNode(RelationNode{ID: "date:" + key, Type: RelationDate, Label: label, DateKey: key,
			Active: activeDates[key]}, i, len(dates))
	}
	for i, term := range terms {
		addNode(RelationNode{ID: "term:" + term.Key, Type: RelationTerm, Label: term.Label, RefKind: term.Kind,
			Active: selectedTerms[term.Key]}, i, len(terms))
	}

	edgeIndex := make(map[[2]string]int)
	addEdge := func(from, to string, active bool, distance, strength float64) {
		fi, hasFrom := nodeIndex[from]
		ti, hasTo := nodeIndex[to]
		if !hasFrom || !hasTo || from == to {
			return
		}
		pair := [2]string{min(from, to), max(from, to)}
		if i, ok := edgeIndex[pair]; ok {
			edge := &graph.Edges[i]
			edge.Active = edge.Active || active
			edge.Distance = min(edge.Distance, distance)
			edge.Strength = max(edge.Strength, strength)
			return
		}
		edgeIndex[pair] = len(graph.Edges)
		graph.Edges = append(graph.Edges, RelationEdge{
			ID: strconv.Quote(pair[0]) + ":" + strconv.Quote(pair[1]), From: from, To: to,
			Active: active, Distance: distance, Strength: strength,
		})
		graph.Nodes[fi].Degree++
		graph.Nodes[ti].Degree++
	}
	for _, entry := range entries {
		addEdge("note:"+entry.NoteID, "date:"+entry.DateKey, entry.NoteID == selectedNoteID || entry.DateKey == activeDateKey, 118, 0.055)
	}
	for _, note := range visible {
		from := "note:" + note.ID
		for _, ref := range refs[note.ID] {
			if ref.Kind == RelationWiki {
				if target := titles[NormalizeRelationTarget(ref.Label)]; target != "" {
					addEdge(from, "note:"+target, note.ID == selectedNoteID || target == selectedNoteID, 78, 0.19)
					continue
				}
			}
			distance, strength := 92.0, 0.11
			if ref.Kind == RelationTag {
				distance, strength = 72, 0.15
			}
			addEdge(from, "term:"+ref.Key, selectedTerms[ref.Key], distance, strength)
		}
	}
	for i := range graph.Nodes {
		node := &graph.Nodes[i]
		base := 3.5
		switch node.Type {
		case RelationNote:
			base = 4.2
		case RelationDate:
			base = 3.8
		}
		if node.Selected {
			base += 6
		}
		node.Radius = min(18, base+math.Sqrt(float64(node.Degree+1))*1.85)
	}
	return graph
}

func compareRelationRank(aPreferred, bPreferred bool, aCount, bCount int) int {
	if aPreferred != bPreferred {
		if aPreferred {
			return -1
		}
		return 1
	}
	return cmp.Compare(bCount, aCount)
}

func relationSeedPoint(id string, index, total int, width, height float64) (float64, float64) {
	if total <= 1 {
		return width / 2, height / 2
	}
	hash := stableGraphHash(id)
	goldenAngle := math.Pi * (3 - math.Sqrt(5))
	angle := float64(index)*goldenAngle + float64(hash%360)*math.Pi/180
	progress := math.Sqrt(float64(index+1) / float64(total))
	jitter := (float64(hash%31) - 15) * 0.9
	radius := progress*min(width, height)*0.46 + jitter
	sin, cos := math.Sincos(angle)
	return math.Floor(width/2 + cos*radius*1.18 + 0.5), math.Floor(height/2 + sin*radius*0.92 + 0.5)
}

func stableGraphHash(value string) uint32 {
	hash := uint32(2166136261)
	for _, r := range value {
		if r > '\uFFFF' {
			hi, lo := utf16.EncodeRune(r)
			hash = (hash ^ uint32(hi)) * 16777619
			r = lo
		}
		hash = (hash ^ uint32(r)) * 16777619
	}
	return hash
}

type GraphTransform struct {
	X, Y, Scale float64
}

func (t GraphTransform) scale() float64 {
	if t.Scale <= 0 || !finite(t.Scale) {
		return 1
	}
	return t.Scale
}

// FitRelationGraphToCanvas fits node bounds in the viewport, preserving a
// non-default transform unless force is true.
func FitRelationGraphToCanvas(nodes []RelationNode, width, height float64, transform GraphTransform, force bool) GraphTransform {
	if len(nodes) == 0 {
		return GraphTransform{Scale: 1}
	}
	transform.Scale = transform.scale()
	if !force && (math.Abs(transform.X) > 0.5 || math.Abs(transform.Y) > 0.5 || math.Abs(transform.Scale-1) > 0.02) {
		return transform
	}

	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, node := range nodes {
		minX, minY = min(minX, node.X-node.Radius), min(minY, node.Y-node.Radius)
		maxX, maxY = max(maxX, node.X+node.Radius), max(maxY, node.Y+node.Radius)
	}
	graphWidth, graphHeight := max(1, maxX-minX), max(1, maxY-minY)
	scale := max(0.42, min(1, width/(graphWidth+120), height/(graphHeight+120)))
	return GraphTransform{X: width/2 - (minX+maxX)/2*scale, Y: height/2 - (minY+maxY)/2*scale, Scale: scale}
}

// HitTestRelationGraphNode finds the nearest node within its on-screen hit
// radius. The point is relative to the viewport's top left corner.
func HitTestRelationGraphNode(nodes []RelationNode, transform GraphTransform, x, y float64) (RelationNode, bool) {
	scale := transform.scale()
	x, y = (x-transform.X)/scale, (y-transform.Y)/scale
	var best RelationNode
	distance := math.Inf(1)
	for _, node := range nodes {
		d := math.Hypot(node.X-x, node.Y-y)
		if d < distance && d <= max(node.Radius+8/scale, 10/scale) {
			best, distance = node, d
		}
	}
	return best, distance < math.Inf(1)
}

// BuildRelationGraphConnectedSet returns the hovered node and its immediate
// neighbors, or the active nodes and active edge endpoints without hover.
func BuildRelationGraphConnectedSet(graph RelationGraph, hoverID string) map[string]struct{} {
	connected := make(map[string]struct{})
	if hoverID != "" {
		connected[hoverID] = struct{}{}
	} else {
		for _, node := range graph.Nodes {
			if node.Active || node.Selected {
				connected[node.ID] = struct{}{}
			}
		}
	}
	for _, edge := range graph.Edges {
		if (hoverID == "" && edge.Active) || edge.From == hoverID || edge.To == hoverID {
			connected[edge.From], connected[edge.To] = struct{}{}, struct{}{}
		}
	}
	return connected
}

// relationText is the note's text without image captions, which are not
// part of the prose a reader links from.
func relationText(doc notedoc.Doc) string {
	var text strings.Builder
	for i, block := range doc.Blocks {
		if i > 0 {
			text.WriteByte('\n')
		}
		if block.Kind != notedoc.Image {
			text.WriteString(block.PlainText())
		}
	}
	return text.String()
}
