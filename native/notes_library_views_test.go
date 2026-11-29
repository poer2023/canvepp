package main

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"canvepp/native/internal/notegraph"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNoteLibraryDatesAndCalendarNavigation(t *testing.T) {
	loc := time.FixedZone("UTC+08", 8*60*60)
	note := NoteListEntry{Note: Note{ID: "note", Title: "排期", Color: "sky",
		Body:      "物料：书签\n交稿时间：2026/12/01 18:00\n- 印刷\n\n核对 2026.12.04",
		CreatedAt: "2026-11-29T16:00:00Z", UpdatedAt: "2026-11-30T20:30:00Z"}}
	_, entries := buildLibraryDates([]NoteListEntry{note, {Note: Note{ID: "trash", DeletedAt: "now", Body: note.Body}}}, loc)
	got := make(map[string]int)
	for _, entry := range entries {
		if entry.NoteID != "note" || entry.NoteTitle != "排期" || entry.Color != "sky" {
			t.Fatal(entry)
		}
		got[entry.DateKey]++
	}
	if len(got) != 3 || got["2026-11-30"] != 1 || got["2026-12-01"] != 2 || got["2026-12-04"] != 1 ||
		entries[0].LineNumber != 0 || entries[1].LineNumber != 2 {
		t.Fatalf("incorrect local dates, metadata deduplication or line order: %+v", entries)
	}
	state := noteLibraryCalendarState{}
	state.open(time.Date(2028, 1, 31, 23, 0, 0, 0, loc))
	state.page(1)
	if state.view != notegraph.CalendarViewMonth || notegraph.DateKey(state.date) != "2028-02-29" {
		t.Fatal(state)
	}
	state.view = notegraph.CalendarViewWeek
	state.page(1)
	if notegraph.DateKey(state.date) != "2028-03-07" || !state.arrow(ui.KeyUp) || state.focus != "2028-02-29" {
		t.Fatal(state)
	}
	state.view = notegraph.CalendarViewDay
	state.page(1)
	if state.date.Day() != 1 || !state.arrow(ui.KeyLeft) || state.date.Day() != 29 {
		t.Fatal(state)
	}
}

func TestNoteLibraryViewSavesBeforePersisting(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	n, err := f.store.CreateNote(NoteContent{Title: "初稿", Body: "原正文"})
	if err != nil {
		t.Fatal(err)
	}
	a.openWorkspace(allNotes)
	a.notesLibrary.selected = n.ID
	edit := a.startLibraryNote(NoteListEntry{Note: n})
	if edit == nil {
		t.Fatal(a.notesLibrary.editorErr)
	}
	a.notesLibrary.titleID, a.notesLibrary.title, a.notesLibrary.savedTitle = n.ID, "定稿", n.Title
	if _, err := f.store.DB.Exec(`CREATE TRIGGER fail_g7 BEFORE UPDATE ON notes BEGIN SELECT raise(FAIL,'write unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	a.noteSessionChanged(edit, "新正文")
	a.changeNoteLibraryMode(noteLibraryCalendar)
	f.wait(t, nil, func() bool { return !a.notesLibrary.saving })
	reopened := &desktop{store: f.store}
	reopened.loadNoteLibraryMode()
	if a.notesLibrary.mode != noteLibraryList || reopened.notesLibrary.mode != noteLibraryList ||
		a.notes.library != edit || a.notesLibrary.saveErr == nil {
		t.Fatal("failed write changed the view or discarded the edit")
	}
	if _, err := f.store.DB.Exec("DROP TRIGGER fail_g7"); err != nil {
		t.Fatal(err)
	}
	a.changeNoteLibraryMode(noteLibraryCalendar)
	f.wait(t, nil, func() bool { return !a.notesLibrary.saving })
	reopened = &desktop{store: f.store}
	reopened.loadNoteLibraryMode()
	saved := mustNote(t, f.store, n.ID)
	if a.notesLibrary.mode != noteLibraryCalendar || reopened.notesLibrary.mode != noteLibraryCalendar ||
		a.notes.library != nil || saved.Title != "定稿" || saved.Body != "新正文" {
		t.Fatalf("retry: mode=%v persisted=%v note=%+v", a.notesLibrary.mode, reopened.notesLibrary.mode, saved)
	}
}

func TestNoteLibraryReferenceNavigation(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "来源便签")
	a := f.a
	target, err := f.store.CreateNote(NoteContent{Body: "# **目标 Note**\n #制作 #制作团队"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.store.CreateNote(NoteContent{Title: "#制作", Body: "#制作团队"})
	if err != nil {
		t.Fatal(err)
	}
	report := func(err error) { t.Fatal(err) }
	open := func(kind noteview.ReferenceKind, label string) {
		t.Helper()
		if !a.openNoteReference(noteview.ReferenceDestination(kind, label), report) {
			t.Fatal("unhandled reference", label)
		}
	}
	a.notesLibrary.filter, a.notesLibrary.query = int(noteLibraryTrash), "other"
	open(noteview.ReferenceWiki, "目标  NOTE")
	if a.left != allNotes || a.notesLibrary.selected != target.ID || a.notesLibrary.query != "" || a.notesLibrary.filter != int(noteLibraryAll) {
		t.Fatal("wiki did not select the title across filters")
	}
	open(noteview.ReferenceTag, "#制作")
	if got := a.notesLibrary.entries; a.notesLibrary.query != "#制作" || len(got) != 1 || got[0].ID != target.ID {
		t.Fatalf("tag selection: %+v", got)
	}
	open(noteview.ReferenceWiki, "缺失标题")
	notice := a.notices[len(a.notices)-1]
	if notice.action == nil || notice.action.label != "新建同名便签" {
		t.Fatal("missing note cannot be created")
	}
	notice.action.run()
	saved := mustNote(t, f.store, a.notesLibrary.selected)
	if saved.Title != "缺失标题" {
		t.Fatal(saved)
	}
}

func TestNoteLibraryGraphInputAndTopology(t *testing.T) {
	graph := notegraph.RelationGraph{
		Nodes: []notegraph.RelationNode{
			{ID: "a", Type: notegraph.RelationNote, X: 60, Y: 60, Radius: 8},
			{ID: "b", Type: notegraph.RelationNote, X: 120, Y: 120, Radius: 8},
		},
		Edges: []notegraph.RelationEdge{{From: "a", To: "b", Distance: 78, Strength: .19}},
	}
	g := noteLibraryGraphState{width: 200, height: 180, transform: notegraph.GraphTransform{Scale: 1}}
	g.update(graph)
	var opened string
	event := func(kind ui.InputKind, x, y float32, clicks int) {
		t.Helper()
		if !g.input(ui.InputEvent{Kind: kind, X: x, Y: y, Clicks: clicks}, func(node notegraph.RelationNode) { opened = node.ID }) {
			t.Fatalf("unhandled pointer event %v", kind)
		}
	}
	event(ui.InputPointerMove, 60, 60, 0)
	if _, ok := g.neighbors["b"]; !ok || g.hover != "a" {
		t.Fatal("hover did not highlight neighbor")
	}
	event(ui.InputPointerDown, 60, 60, 1)
	event(ui.InputPointerUp, 60, 60, 1)
	if opened != "a" || g.snapshot.Nodes[0].Pinned {
		t.Fatal("click should open without pinning")
	}
	event(ui.InputPointerDown, 60, 60, 1)
	event(ui.InputPointerMove, 82, 73, 0)
	event(ui.InputPointerUp, 82, 73, 1)
	if node := g.snapshot.Nodes[0]; !node.Pinned || node.X != 82 || node.Y != 73 {
		t.Fatal("drag did not pin at its release position", node)
	}
	graph.Nodes = append(graph.Nodes, notegraph.RelationNode{ID: "c"})
	g.update(graph)
	if node := g.snapshot.Nodes[0]; !node.Pinned || node.X != 82 || node.Y != 73 {
		t.Fatal("topology update moved an existing pinned node", node)
	}
	event(ui.InputPointerDown, 82, 73, 2)
	event(ui.InputPointerUp, 82, 73, 2)
	if g.snapshot.Nodes[0].Pinned {
		t.Fatal("double-click did not release the pin")
	}
	event(ui.InputPointerDown, 180, 158, 1)
	event(ui.InputPointerMove, 190, 170, 0)
	event(ui.InputPointerUp, 190, 170, 1)
	if g.transform.X != 10 || g.transform.Y != 12 {
		t.Fatal("blank graph drag did not pan", g.transform)
	}
	before := g.transform
	g.zoom(Point{32, 37}, 2)
	if (32-g.transform.X)/g.transform.Scale != (32-before.X)/before.Scale ||
		(37-g.transform.Y)/g.transform.Scale != (37-before.Y)/before.Scale {
		t.Fatalf("zoom moved pointer anchor: %+v -> %+v", before, g.transform)
	}
	graph.Nodes = graph.Nodes[1:]
	g.update(graph)
	if _, ok := g.indices["a"]; ok || len(g.edges) != 0 {
		t.Fatal("deleted node or edge survived topology update")
	}
}

func BenchmarkNoteLibraryGraphFrame300Notes1000Edges(b *testing.B) {
	graph := notegraph.RelationGraph{Nodes: make([]notegraph.RelationNode, 330)}
	for i := range graph.Nodes {
		x, y := float64(i%20)*33+25, float64(i/20)*29+25
		kind := notegraph.RelationNote
		ref := notegraph.RelationRefKind("")
		if i >= 315 {
			kind, ref = notegraph.RelationTerm, notegraph.RelationTag
		} else if i >= 300 {
			kind = notegraph.RelationDate
		}
		graph.Nodes[i] = notegraph.RelationNode{ID: fmt.Sprint(i), NoteID: fmt.Sprint(i), Type: kind, RefKind: ref,
			Label: fmt.Sprintf("采样便签 %03d", i), X: x, Y: y, Radius: 9}
	}
	for i := range 1000 {
		to := (i%300 + i/300 + 1) % 300
		if i%4 == 0 {
			to = 300 + (i/4+(i/300)*7)%30
		}
		graph.Edges = append(graph.Edges, notegraph.RelationEdge{
			From: graph.Nodes[i%300].ID, To: graph.Nodes[to].ID, Distance: 92, Strength: .10,
		})
	}
	g := noteLibraryGraphState{}
	g.update(graph)
	theme := ui.LightTheme()
	var timings [4096]time.Duration
	var count int
	var surface *ui.Surface
	app := nsgotest.Start(b, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				g.sim.Reheat(.06)
				at := time.Now()
				g.frame(p, r, theme, "0", false)
				timings[count%len(timings)] = time.Since(at)
				count++
			})
		}, nil)
		return surface.Node()
	}, nsgotest.Size(880, 620))
	count = 0
	for b.Loop() {
		surface.Invalidate()
		app.Settle()
	}
	if count == 0 {
		b.Fatal("render loop produced no frames")
	}
	samples := timings[:min(count, len(timings))]
	slices.Sort(samples)
	p95 := samples[int(math.Ceil(.95*float64(len(samples))))-1]
	b.ReportMetric(float64(p95)/float64(time.Millisecond), "frameCPU_p95_ms")
}
