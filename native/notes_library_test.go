package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
)

func TestNoteLibrarySearchSortAndFilter(t *testing.T) {
	items := []NoteListEntry{
		{Note: Note{ID: "a", Title: "茶席 2", Body: "# 周末计划\n- [ ] Green Tea", CreatedAt: "2026-11-28T00:00:00Z", UpdatedAt: "2026-11-29T00:00:00.2Z"}},
		{Note: Note{ID: "b", Title: "茶席 10", Body: "绿茶", CreatedAt: "2026-11-29T00:00:00Z", UpdatedAt: "2026-11-29T00:00:00.01Z"}, Pinned: true},
		{Note: Note{ID: "c", Title: "茶席 3", Body: "绿茶", CreatedAt: "2026-11-26T00:00:00Z", UpdatedAt: "2026-11-28T00:00:00Z"}, Canvases: []NoteCanvasReference{{Count: 2}}},
	}
	for _, test := range []struct {
		query  string
		filter noteLibraryFilter
		sort   int
		ids    string
	}{
		{"zhoumjh ｇｒｅｅｎ", noteLibraryAll, 0, "a"},
		{"茶席 tea", noteLibraryAll, 0, "a"},
		{"lc", noteLibraryUnplaced, 0, "b"},
		{"绿茶", noteLibraryPinned, 2, "b"},
		{"l", noteLibraryAll, 0, ""},
		{"", noteLibraryAll, 0, "abc"},
		{"", noteLibraryAll, 1, "bac"},
		{"", noteLibraryAll, 2, "acb"},
	} {
		matched := filterLibraryNotes(slices.Clone(items), test.filter, test.sort, test.query)
		var ids string
		for _, item := range matched {
			ids += item.ID
		}
		if ids != test.ids {
			t.Errorf("filter %d sort %d for %q = %q, want %q", test.filter, test.sort, test.query, ids, test.ids)
		}
	}
}

func TestNoteLibraryPlacementAndTrashUndo(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "已有卡片")
	a, e := f.a, f.e
	a.openWorkspace(allNotes)
	n, err := a.store.CreateNote(NoteContent{Title: "清单"})
	if err != nil {
		t.Fatal(err)
	}
	size := currentNoteSize()
	var occupied = e.Project.Graph.Nodes[0]
	viewport := Point{occupied.Position.X + size.X/2, occupied.Position.Y + size.Y/2}
	a.canvasW, a.canvasH = 800, 600
	e.View = Viewport{X: a.canvasW/2 - viewport.X, Y: a.canvasH/2 - viewport.Y, Zoom: 1}
	a.placeLibraryNote(n.ID, e.Project.ID)
	if len(e.Project.Graph.Nodes) != 2 {
		t.Fatal("placement did not create a reference")
	}
	card := e.Project.Graph.Nodes[1]
	if card.NoteID != n.ID || card.NoteSize != size || card.Position == occupied.Position || a.left != allNotes {
		t.Fatalf("unexpected new reference: %#v", card)
	}
	a.refreshNotesLibrary()
	item := a.notesLibrary.entries[a.notesLibrary.rowIndex(n.ID)]
	if len(item.Canvases) != 1 || item.Canvases[0].Count != 1 {
		t.Fatal("placement not visible before the canvas save", item)
	}
	jump := a.notices[len(a.notices)-1].action
	jump.run()
	if a.left != "画布" || a.focusNodeID != card.ID || !e.Selection[card.ID] {
		t.Fatal("notice did not select and locate the new card")
	}
	a.openWorkspace(allNotes)
	a.trashLibraryNote(item)
	if e.visible(card) {
		t.Fatal("trashed note card is still visible")
	}
	a.notices[len(a.notices)-1].action.run()
	if !e.visible(card) {
		t.Fatal("undo did not restore the reference")
	}
}

func TestNoteLibraryExportMarkdown(t *testing.T) {
	s := testStore(t)
	n, asset, file, payload := createNoteAttachmentFixture(t, s)
	body := fmt.Sprintf("![图](%s \"w=320 align=left\")\n[%s](%s)\n[其他](file:///private/secret-path)\n[网站](https://example.com)", asset.Source(), file.Name, file.Link())
	n, err := s.UpdateNote(n.ID, n.Revision, NoteContent{Body: body, Title: "CON.清单"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateNote(NoteContent{Title: "con.清单", Body: "其他正文"})
	if err != nil {
		t.Fatal(err)
	}
	trashed, err := s.CreateNote(NoteContent{Title: "回收站便签"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TrashNote(trashed.ID, trashed.Revision); err != nil {
		t.Fatal(err)
	}
	dir, count, err := s.exportNotesMarkdown(t.TempDir())
	if err != nil || count != 2 {
		t.Fatalf("export got %d notes: %v", count, err)
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var manifest struct{ Notes []noteExportEntry }
	index := read("manifest.json")
	if err := json.Unmarshal(index, &manifest); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]noteExportEntry)
	for _, row := range manifest.Notes {
		out[row.ID] = row
	}
	record := out[n.ID]
	if !strings.HasPrefix(record.File, "_CON.") || !strings.HasPrefix(out[second.ID].File, "_con.") ||
		strings.EqualFold(record.File, out[second.ID].File) {
		t.Fatal("export filenames are not unique and portable", manifest)
	}
	image := "assets/" + asset.File
	markdown := string(read(record.File))
	for _, unwanted := range []string{file.Path, "file-ref:", "note-asset:", "secret-path"} {
		if strings.Contains(markdown, unwanted) || bytes.Contains(index, []byte(unwanted)) {
			t.Fatalf("export contains private reference %q", unwanted)
		}
	}
	if !strings.Contains(markdown, "]("+image+" \"w=320 align=left\")") || !strings.Contains(strings.ReplaceAll(markdown, `\`, ""), file.Name) ||
		!strings.Contains(markdown, "(https://example.com)") || !bytes.Equal(read(image), payload) {
		t.Fatal("export did not preserve attachment content and external link", markdown)
	}
	if err := os.Remove(filepath.Join(s.Dir, "note-assets", asset.File)); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	if _, _, err := s.exportNotesMarkdown(parent); err == nil {
		t.Fatal("missing attachment was silently ignored")
	}
	files, err := os.ReadDir(parent)
	if err != nil || len(files) != 0 {
		t.Fatalf("failed export left partial files: %v %v", files, err)
	}
}

func TestNoteLibraryPreferencesPersist(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "现有卡片")
	t.Cleanup(func() { f.a.applyNotePreferences(defaultNotePreferences) })
	before := f.e.Project.Graph.Nodes[0].NoteSize
	p := notePreferences{360, 300, 19}
	if err := f.a.saveNotePreferences(p); err != nil {
		t.Fatal(err)
	}
	if current := f.store.loadNotePreferences(); current != p {
		t.Fatal("preferences did not round-trip", current)
	}
	if n := newNoteNode(f.e.Project.ID, Point{}, ""); n.NoteSize != (Point{360, 300}) {
		t.Fatal("new card did not use default size", n.NoteSize)
	}
	_, style := canvasNoteStyle(ui.LightTheme(), "butter")
	if style.Body.Size != 19 || noteview.DefaultStyle(ui.DarkTheme()).Body.Size != 19 ||
		f.e.Project.Graph.Nodes[0].NoteSize != before {
		t.Fatal("default style or existing card size changed unexpectedly")
	}
	if err := f.a.saveNotePreferences(notePreferences{0, 300, 19}); err == nil || f.store.loadNotePreferences() != p {
		t.Fatal("invalid preferences changed the saved value", err)
	}
}

func BenchmarkNoteLibraryFilter1000(b *testing.B) {
	items := make([]NoteListEntry, 1000)
	for i := range items {
		items[i].Note = Note{ID: fmt.Sprint(i), Title: fmt.Sprintf("工作计划 %d", i),
			Body:      "# 周末采购\n- [ ] Green Tea\n- [x] 鲜花\n- [ ] 面包",
			CreatedAt: "2026-11-29T00:00:00Z", UpdatedAt: "2026-11-29T08:00:00Z"}
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(filterLibraryNotes(slices.Clone(items), noteLibraryAll, 2, "zhoumocg tea")) != len(items) {
			b.Fatal("search fixture must match")
		}
	}
}

func TestNoteLibraryKeepsFailedDraftBeforeLeaving(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	n, err := f.store.CreateNote(NoteContent{Title: "原标题", Body: "原正文"})
	if err != nil {
		t.Fatal(err)
	}
	a.openWorkspace(allNotes)
	a.notesLibrary.selected = n.ID
	edit := a.startLibraryNote(NoteListEntry{Note: n})
	if edit == nil {
		t.Fatal(a.notesLibrary.editorErr)
	}
	a.notesLibrary.titleID, a.notesLibrary.title, a.notesLibrary.savedTitle = n.ID, "新标题", n.Title
	if _, err := f.store.DB.Exec(`CREATE TRIGGER fail_note_library_commit BEFORE UPDATE ON notes BEGIN SELECT raise(FAIL,'write unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	a.noteSessionChanged(edit, "新正文")
	a.openWorkspace(allPictures)
	f.wait(t, nil, func() bool { return !a.notesLibrary.saving })
	if a.left != allNotes || a.notes.library != edit || a.notesLibrary.saveErr == nil || edit.body != "新正文" {
		t.Fatal("failed commit left the page or discarded the unsaved fields")
	}
	if _, err := f.store.DB.Exec("DROP TRIGGER fail_note_library_commit"); err != nil {
		t.Fatal(err)
	}
	a.openWorkspace(allPictures)
	f.wait(t, nil, func() bool { return !a.notesLibrary.saving })
	saved := mustNote(t, f.store, n.ID)
	if a.left != allPictures || a.notes.library != nil || saved.Body != "新正文" || saved.Title != "新标题" || a.notesLibrary.saveErr != nil {
		t.Fatalf("retry did not save both fields and end the session: %#v %v", saved, a.notesLibrary.saveErr)
	}
}
