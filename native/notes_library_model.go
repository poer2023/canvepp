package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/notegraph"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

const allNotes = "全部便签"

type noteLibraryMode uint8

const (
	noteLibraryList noteLibraryMode = iota
	noteLibraryCalendar
	noteLibraryGraph
)

type noteLibraryFilter int

const (
	noteLibraryAll noteLibraryFilter = iota
	noteLibraryUnplaced
	noteLibraryPinned
	noteLibraryTrash
)

type notesLibrary struct {
	mode       noteLibraryMode
	modeLoaded bool
	dates      noteLibraryDates
	calendar   noteLibraryCalendarState
	graph      noteLibraryGraphState
	filter     int
	sort       int
	query      string
	search     searchControl
	entries    []NoteListEntry
	items      []NoteListEntry
	loaded     []NoteListEntry
	cache      noteLibraryCacheKey
	resultKey  noteLibraryResultKey
	list       [4]ui.ListState
	canvasList ui.ListState
	selected   string
	focusRow   string
	purgeID    string
	purgeOpen  bool
	colorOpen  bool

	title, savedTitle, titleID string
	titleField                 ui.Handle
	saving, switching          bool
	saveErr, loadErr           error
	editorErr                  error
	preview                    *noteEditSession
	titleFocus                 bool
	readOnly                   *noteview.Editor
	readOnlyNote               Note
	readOnlyImages             noteImageView
	toolsWidth                 float32
	countBody, placeholder     string
	characters                 int
	export                     settingsTask
}

type noteLibraryCacheKey struct {
	init     bool
	revision uint64
	trashed  bool
}

type noteLibraryResultKey struct {
	cache  noteLibraryCacheKey
	canvas uint64
	pinned string
	filter int
	sort   int
	query  string
}

func (a *desktop) refreshNotesLibrary() {
	l := &a.notesLibrary
	filter := noteLibraryFilter(l.filter)
	key := noteLibraryCacheKey{true, a.store.noteRevision.Load(), filter == noteLibraryTrash}
	if l.cache != key {
		l.loaded, l.loadErr = a.store.ListNotes("", key.trashed)
		l.cache = key
	}
	pins := make([]string, 0, len(a.noteWindows.open))
	for id := range a.noteWindows.open {
		if a.IsNoteWindowOpen(id) {
			pins = append(pins, id)
		}
	}
	slices.Sort(pins)
	result := noteLibraryResultKey{key, a.noteLibraryCanvasRevision, strings.Join(pins, ","), l.filter, l.sort, l.query}
	if l.resultKey == result {
		return
	}
	l.resultKey = result
	refs := a.noteLibraryCanvasRefs(key.trashed)
	items := make([]NoteListEntry, 0, len(l.loaded))
	for _, item := range l.loaded {
		item.Canvases = refs[item.ID]
		item.Pinned = a.IsNoteWindowOpen(item.ID)
		items = append(items, item)
	}
	l.items = items
	l.entries = filterLibraryNotes(slices.Clone(items), filter, l.sort, l.query)
}

func (a *desktop) noteLibraryCanvasRefs(trashed bool) map[string][]NoteCanvasReference {
	refs := make(map[string][]NoteCanvasReference)
	for _, id := range a.order {
		e := a.editors[id]
		if e == nil || !trashed && e.Project.DeletedAt != "" {
			continue
		}
		counts := make(map[string]int)
		for _, n := range e.Project.Graph.Nodes {
			if n.isNote() {
				counts[n.noteIdentity()]++
			}
		}
		if trashed {
			for _, item := range e.Trash {
				if item.Node.isNote() {
					counts[item.Node.noteIdentity()]++
				}
			}
		}
		for noteID, count := range counts {
			refs[noteID] = append(refs[noteID], NoteCanvasReference{
				ProjectID: id, Name: e.Project.Name, DeletedAt: e.Project.DeletedAt, Count: count,
			})
		}
	}
	return refs
}

func filterLibraryNotes(items []NoteListEntry, filter noteLibraryFilter, order int, rawQuery string) []NoteListEntry {
	query := parseLibraryQuery(rawQuery)
	tag := libraryTagQuery(rawQuery)
	items = slices.DeleteFunc(items, func(item NoteListEntry) bool {
		if filter == noteLibraryUnplaced && len(item.Canvases) > 0 || filter == noteLibraryPinned && !item.Pinned {
			return true
		}
		if len(query) == 0 && tag == "" {
			return false
		}
		doc := notedoc.Parse(item.Body)
		if tag != "" {
			return !slices.ContainsFunc(notegraph.ExtractRelationRefs(doc), func(ref notegraph.RelationRef) bool {
				return ref.Kind == notegraph.RelationTag && ref.Key == tag
			})
		}
		return !query.matches(item.DisplayName() + "\n" + doc.PlainText())
	})
	type sortKey struct {
		name string
		date time.Time
	}
	keys := make(map[string]sortKey, len(items))
	for _, item := range items {
		date := item.UpdatedAt
		if order == 1 {
			date = item.CreatedAt
		}
		when, _ := time.Parse(time.RFC3339Nano, date)
		keys[item.ID] = sortKey{item.DisplayName(), when}
	}
	names := collate.New(language.SimplifiedChinese, collate.IgnoreCase, collate.Numeric)
	slices.SortFunc(items, func(x, y NoteListEntry) int {
		kx, ky := keys[x.ID], keys[y.ID]
		if order == 2 {
			if n := names.CompareString(kx.name, ky.name); n != 0 {
				return n
			}
		}
		if n := ky.date.Compare(kx.date); n != 0 {
			return n
		}
		return cmp.Compare(x.ID, y.ID)
	})
	return items
}

func (l *notesLibrary) rowIndex(id string) int {
	return slices.IndexFunc(l.entries, func(item NoteListEntry) bool { return item.ID == id })
}

func noteLibraryDate(raw string) string {
	if date, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return date.Local().Format("2006-01-02 15:04")
	}
	return raw
}

func noteLibraryCanvasCount(item NoteListEntry) string {
	if len(item.Canvases) == 0 {
		return "未放到画布"
	}
	return fmt.Sprintf("%d 张画布", len(item.Canvases))
}

// Prefer the viewport center. Search nearby cells before falling back to the
// right of the canvas, so even a fully occupied viewport has a free position.
func noteLibraryPlacement(e *Editor, center, size Point) Point {
	const gap = 16
	origin := Point{center.X - size.X/2, center.Y - size.Y/2}
	occupied := make([]Rect, 0, len(e.Project.Graph.Nodes))
	right := origin.X
	for _, n := range e.Project.Graph.Nodes {
		if !e.visible(n) {
			continue
		}
		r := nodeRect(n, e.Assets)
		occupied = append(occupied, r)
		right = max(right, r.X+r.W+gap)
	}
	free := func(p Point) bool {
		return !slices.ContainsFunc(occupied, func(r Rect) bool {
			return p.X < r.X+r.W+gap && p.X+size.X+gap > r.X && p.Y < r.Y+r.H+gap && p.Y+size.Y+gap > r.Y
		})
	}
	if free(origin) {
		return origin
	}
	for radius := 1; radius <= 4; radius++ {
		for y := -radius; y <= radius; y++ {
			for x := -radius; x <= radius; x++ {
				if x != -radius && x != radius && y != -radius && y != radius {
					continue
				}
				at := Point{origin.X + float64(x)*(size.X+gap), origin.Y + float64(y)*(size.Y+gap)}
				if free(at) {
					return at
				}
			}
		}
	}
	return Point{right, origin.Y}
}
