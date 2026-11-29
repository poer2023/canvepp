package main

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createNoteAttachmentFixture(t *testing.T, s *Store) (Note, NoteAsset, NoteFile, []byte) {
	t.Helper()
	n, err := s.CreateNote(NoteContent{Title: "附件便签", Color: "sky"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	payload := buf.Bytes()
	a, err := s.ImportNoteAsset(n.ID, payload)
	if err != nil || a.Width != 3 || a.Height != 2 || a.Mime != "image/png" || a.SHA != digest(payload) {
		t.Fatal(a, err)
	}
	file := filepath.Join(t.TempDir(), "账单.txt")
	if err = os.WriteFile(file, []byte("external file bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := s.AddNoteFile(n.ID, file)
	if err != nil {
		t.Fatal(err)
	}
	content := n.Content()
	content.Body = "![说明](" + a.Source() + " \"w=320 align=left\")\n[" + f.Name + "](" + f.Link() + ")"
	n, err = s.UpdateNote(n.ID, n.Revision, content)
	if err != nil {
		t.Fatal(err)
	}
	return n, a, f, payload
}

func TestGlobalNoteAssetsValidationDedupAndClone(t *testing.T) {
	s := testStore(t)
	n, a, f, payload := createNoteAttachmentFixture(t, s)
	again, err := s.ImportNoteAsset(n.ID, payload)
	if err != nil || again != a {
		t.Fatal("equal contents did not reuse the same record", again, err)
	}
	var gifData bytes.Buffer
	if err = gif.Encode(&gifData, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
		t.Fatal(err)
	}
	if g, err := s.ImportNoteAsset(n.ID, gifData.Bytes()); err != nil || g.Mime != "image/gif" {
		t.Fatal(g, err)
	}
	for _, data := range [][]byte{nil, []byte("false png"), make([]byte, maxImageBytes+1), payload[:len(payload)/2]} {
		if _, err := s.ImportNoteAsset(n.ID, data); err == nil {
			t.Fatal("invalid asset accepted", len(data))
		}
	}
	if _, err := s.ReadNoteAsset("different note", a.Source()); err == nil {
		t.Fatal("read bypassed ownership")
	}
	if _, err := s.ReadNoteAsset(n.ID, "note-asset:../"+a.File); err == nil {
		t.Fatal("invalid resource path accepted")
	}
	e := newEditor(Project{ID: "clipboard-test"}, nil, nil)
	e.store = s
	if _, err = e.PlaceNote(n.ID, Point{}); err != nil {
		t.Fatal(err)
	}
	if err = e.Paste(e.Copy(), Point{40, 80}); err != nil {
		t.Fatal(err)
	}
	clone := mustNote(t, s, e.Selected()[0].NoteID)
	if clone.ID == n.ID || strings.Contains(clone.Body, f.Link()) || !strings.Contains(clone.Body, a.Source()) {
		t.Fatal("clone retained the source file reference or lost the image", clone)
	}
	var cloneID string
	if err = s.DB.QueryRow("SELECT id FROM note_files WHERE note_id=?", clone.ID).Scan(&cloneID); err != nil {
		t.Fatal(err)
	}
	link, err := s.NoteFile(clone.ID, cloneID)
	if err != nil || link.Path != f.Path || !strings.Contains(clone.Body, link.Link()) {
		t.Fatal("clone did not copy the link record", link, err)
	}
	path := filepath.Join(t.TempDir(), "new.txt")
	if err = os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	link, err = s.RelocateNoteFile(clone.ID, cloneID, path)
	if err != nil || link.Path != path || link.Name != "new.txt" || link.Size != int64(len("replacement")) {
		t.Fatal("relocation lost link metadata", link, err)
	}
	for _, note := range []Note{n, clone} {
		if err = s.TrashNote(note.ID, note.Revision); err != nil {
			t.Fatal(err)
		}
		if err = s.PurgeNote(note.ID, note.Revision+1); err != nil {
			t.Fatal(err)
		}
		if note.ID == n.ID {
			read, err := s.ReadNoteAsset(clone.ID, a.Source())
			if err != nil || !bytes.Equal(read, payload) {
				t.Fatal("purging the source removed the clone image", err)
			}
		}
	}
	if _, err = os.Stat(filepath.Join(s.Dir, noteAssetsDir, a.File)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("last purge kept managed image", err)
	}
	if raw, err := os.ReadFile(f.Path); err != nil || string(raw) != "external file bytes" {
		t.Fatal("purge touched a linked original file", err)
	}
}

func TestGlobalNoteAttachmentsBackUpAndExport(t *testing.T) {
	s := testStore(t)
	n, a, f, payload := createNoteAttachmentFixture(t, s)
	e := newEditor(Project{ID: "export-canvas", Name: "附件画布"}, nil, nil)
	e.store = s
	if _, err := e.PlaceNote(n.ID, Point{20, 30}); err != nil {
		t.Fatal(err)
	}
	if err := e.saveSnapshot(e.Project).save(s); err != nil {
		t.Fatal(err)
	}
	snap, err := snapshotSession(e)
	if err != nil {
		t.Fatal(err)
	}
	path, err := s.sessionFile(snap)
	if err != nil {
		t.Fatal(err)
	}
	json, err := os.ReadFile(path)
	if err != nil || bytes.Contains(json, []byte(f.Path)) || !bytes.Contains(json, []byte(n.ID)) || !bytes.Contains(json, []byte(f.ID)) {
		t.Fatal("session did not export note and redacted link metadata", err)
	}
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), noteAssetsDir, a.File)); err != nil || !bytes.Equal(raw, payload) {
		t.Fatal("session image missing or corrupt", err)
	}
	root := t.TempDir()
	backup, restore := filepath.Join(root, "backup"), filepath.Join(root, "restore")
	if err := s.Backup(backup); err != nil {
		t.Fatal(err)
	}
	if err := restoreLibrary(backup, restore); err != nil {
		t.Fatal(err)
	}
	r, err := openStore(restore)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	assertAssets := func(s *Store) {
		t.Helper()
		if got := mustNote(t, s, n.ID); got != n {
			t.Fatal("backup lost a note", got)
		}
		if raw, err := s.ReadNoteAsset(n.ID, a.Source()); err != nil || !bytes.Equal(raw, payload) {
			t.Fatal("backup lost the asset", err)
		}
		if got, err := s.NoteFile(n.ID, f.ID); err != nil || got != f {
			t.Fatal("backup lost the link record", got, err)
		}
	}
	assertAssets(r)
	merged := testStore(t)
	report, err := merged.mergeLibrary(backup, true)
	if err != nil || report.Imported != 1 || report.NotesImported != 1 {
		t.Fatal(report, err)
	}
	assertAssets(merged)
	repeat, err := merged.mergeLibrary(backup, true)
	if err != nil || repeat.NotesSkipped != 1 || repeat.Skipped != 1 {
		t.Fatal(repeat, err)
	}
}
