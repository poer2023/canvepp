package noteview

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/notegraph"
	ui "canvepp/native/internal/nsview"
)

type ReferenceKind string

const (
	ReferenceWiki ReferenceKind = "note-wiki"
	ReferenceTag  ReferenceKind = "note-tag"
)

// ReferenceDestination is a view action. It is never written to the document.
func ReferenceDestination(kind ReferenceKind, label string) string {
	return string(kind) + ":" + label
}

func ParseReferenceDestination(dest string) (ReferenceKind, string, bool) {
	value, label, found := strings.Cut(dest, ":")
	kind := ReferenceKind(value)
	return kind, label, found && label != "" && (kind == ReferenceWiki || kind == ReferenceTag)
}

func referencePieces(text string, pieces []piece) []piece {
	var spans []notegraph.RelationSpan
	notegraph.VisitRelationSpans(text, func(span notegraph.RelationSpan) {
		first := sort.Search(len(pieces), func(i int) bool { return pieces[i].end > span.Start })
		for _, part := range pieces[first:] {
			if part.start >= span.End {
				break
			}
			if part.link != "" || part.marks&notedoc.Code != 0 {
				return
			}
		}
		spans = append(spans, span)
	})
	if len(spans) == 0 {
		return pieces
	}
	slices.SortStableFunc(spans, func(a, b notegraph.RelationSpan) int { return cmp.Compare(a.Start, b.Start) })
	var result []piece
	next := 0
	for _, part := range pieces {
		for part.start < part.end && next < len(spans) && spans[next].Start < part.end {
			span := spans[next]
			if span.End <= part.start {
				next++
				continue
			}
			if part.start < span.Start {
				before := part
				before.end = span.Start
				result = append(result, before)
			}
			link := part
			link.start, link.end = max(part.start, span.Start), min(part.end, span.End)
			kind := ReferenceWiki
			if span.Kind == notegraph.RelationTag {
				kind = ReferenceTag
				span.Label = "#" + span.Label
			}
			link.link = ReferenceDestination(kind, span.Label)
			result = append(result, link)
			part.start = link.end
			if link.end == span.End {
				next++
				// A wiki span owns any hashtag in its label.
				for next < len(spans) && spans[next].Start < span.End {
					next++
				}
			}
		}
		if part.start < part.end {
			result = append(result, part)
		}
	}
	return result
}

func (e *Editor) openLinkAt(point ui.Point, internalOnly bool) bool {
	if e.layout == nil || e.options.OnOpenLink == nil {
		return false
	}
	link := e.layout.LinkAt(point)
	if link == "" {
		return false
	}
	if internalOnly {
		if _, _, ok := ParseReferenceDestination(link); !ok {
			return false
		}
	}
	e.options.OnOpenLink(link)
	return true
}
