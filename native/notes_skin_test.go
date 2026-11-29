package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"canvepp/native/internal/skin"
)

func TestNoteSkinMigrationAndBackup(t *testing.T) {
	s := testStore(t)
	n, err := s.CreateNote(NoteContent{Body: "原稿", Color: "rose"})
	if err != nil {
		t.Fatal(err)
	}
	oldBackup := filepath.Join(t.TempDir(), "old")
	if err = s.Backup(oldBackup); err != nil {
		t.Fatal(err)
	}
	// Model a G-1 database created before the optional column existed.
	db, err := sql.Open("sqlite", filepath.Join(oldBackup, "canvepp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("ALTER TABLE notes DROP COLUMN skin_override")
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	merged := testStore(t)
	if _, err = merged.mergeLibrary(oldBackup, true); err != nil {
		t.Fatal(err)
	}
	if got := mustNote(t, merged, n.ID); got.Content() != n.Content() {
		t.Fatalf("old backup changed content: %+v", got)
	}
	oldDir := filepath.Join(t.TempDir(), "restored-old")
	if err = restoreLibrary(oldBackup, oldDir); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		store, err := openStore(oldDir)
		if err != nil {
			t.Fatal(err)
		}
		got := mustNote(t, store, n.ID)
		if got != n {
			t.Fatalf("migration changed a pre-existing note: %+v", got)
		}
		if err = store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	e := newEditor(Project{ID: "skin-session"}, nil, nil)
	e.store = s
	if _, err = e.PlaceNote(n.ID, Point{}); err != nil {
		t.Fatal(err)
	}
	for _, override := range []string{"paper", flatNoteSkin, "future-skin", ""} {
		content := n.Content()
		content.SkinOverride = override
		n, err = s.UpdateNote(n.ID, n.Revision, content)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := sessionSnapshot{Project: e.Project}
		if err = s.snapshotSessionNotes(&snapshot); err != nil {
			t.Fatal(err)
		}
		var decoded sessionSnapshot
		if err = json.Unmarshal(encode(snapshot), &decoded); err != nil || len(decoded.Notes) != 1 || decoded.Notes[0] != n {
			t.Fatalf("session lost override %q: %+v, %v", override, decoded.Notes, err)
		}
	}
	content := n.Content()
	content.SkinOverride = "grain"
	n, err = s.UpdateNote(n.ID, n.Revision, content)
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "backup")
	if err = s.Backup(backup); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	if err = restoreLibrary(backup, dst); err != nil {
		t.Fatal(err)
	}
	store, err := openStore(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if got := mustNote(t, store, n.ID); got != n {
		t.Fatalf("backup lost the stored skin: %+v", got)
	}
	dir, count, err := store.exportNotesMarkdown(t.TempDir())
	if err != nil || count != 1 {
		t.Fatal(dir, count, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	md, err := os.ReadFile(filepath.Join(dir, files[1].Name()))
	if err != nil || strings.TrimSpace(string(md)) != n.Body {
		t.Fatalf("export introduced metadata: %q, %v", md, err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil || strings.Contains(string(manifest), "skin") || strings.Contains(string(manifest), "grain") {
		t.Fatalf("export manifest contains appearance override: %s, %v", manifest, err)
	}
}

func TestNoteSkinResolutionAndHistory(t *testing.T) {
	for override, want := range map[string]skin.ID{"": "paper", "paper": "paper", "grain": "grain", flatNoteSkin: "", "future-skin": ""} {
		if got := resolveNoteSkin(override, "paper").ID; got != want {
			t.Errorf("override %q resolves to %q, want %q", override, got, want)
		}
	}
	f := newCanvasNoteEditFixture(t, "保留正文")
	card := f.e.Project.Graph.Nodes[0]
	n := mustNote(t, f.store, card.NoteID)
	content := n.Content()
	content.SkinOverride = "paper"
	paper, err := f.a.UpdateGlobalNote(n.ID, n.Revision, content)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.a.UpdateGlobalNote(n.ID, n.Revision, n.Content()); !errors.Is(err, errNoteConflict) {
		t.Fatalf("stale update returned %v", err)
	}
	if err = f.a.GlobalNoteHistory(false); err != nil || mustNote(t, f.store, n.ID).Content() != n.Content() {
		t.Fatal("undo did not restore inheritance", err)
	}
	if err = f.a.GlobalNoteHistory(true); err != nil || mustNote(t, f.store, n.ID).Content() != paper.Content() {
		t.Fatal("redo did not restore the override", err)
	}
	f.a.changeCanvasNoteSkin(&card, flatNoteSkin)
	if got := mustNote(t, f.store, n.ID); got.SkinOverride != flatNoteSkin || got.Body != n.Body || len(f.e.undo) != 1 {
		t.Fatalf("canvas did not commit one isolated appearance update: %+v", got)
	}
	if err = f.a.GlobalNoteHistory(false); !errors.Is(err, errNoteConflict) || mustNote(t, f.store, n.ID).SkinOverride != flatNoteSkin {
		t.Fatal("older history overwrote another host's skin", err)
	}
	f.e.Undo()
	if got := mustNote(t, f.store, n.ID); got.SkinOverride != "paper" {
		t.Fatalf("canvas undo failed: %+v", got)
	}
}
