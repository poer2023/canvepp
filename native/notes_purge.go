package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

func (s *Store) PurgeNote(id string, revision int) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	n, err := noteRow(tx.QueryRow("SELECT "+noteColumns+" FROM notes WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return errNoteMissing
	}
	if err != nil {
		return err
	}
	if n.Revision != revision {
		return errNoteConflict
	}
	if n.DeletedAt == "" {
		return errors.New("请先将便签移入回收站")
	}
	projects, err := noteJSONRows(tx, `SELECT id,body FROM projects
		WHERE EXISTS(SELECT 1 FROM json_each(body,'$.graph.nodes') WHERE value->>'noteId'=?)`, id)
	if err != nil {
		return err
	}
	for _, row := range projects {
		var p Project
		if err = json.Unmarshal([]byte(row.body), &p); err != nil {
			return err
		}
		p.Graph = withoutNoteCards(p.Graph, func(n Node) bool { return n.isNote() && n.NoteID == id })
		// Keep the canvas revision so its save queue can finish. Save verifies
		// every note reference against the current notes table.
		if _, err = tx.Exec("UPDATE projects SET body=? WHERE id=?", string(encode(p)), row.id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("DELETE FROM canvas_trash WHERE body->>'$.node.noteId'=?", id); err != nil {
		return err
	}
	files, err := noteJSONRows(tx, `SELECT a.sha,a.file FROM note_assets a
		JOIN note_asset_refs r ON r.sha=a.sha WHERE r.note_id=?
		AND NOT EXISTS(SELECT 1 FROM note_asset_refs other WHERE other.sha=a.sha AND other.note_id<>r.note_id)`, id)
	if err != nil {
		return err
	}
	for _, table := range []string{"note_drafts", "note_windows", "note_files", "note_asset_refs"} {
		if _, err = tx.Exec("DELETE FROM "+table+" WHERE note_id=?", id); err != nil {
			return err
		}
	}
	for _, f := range files {
		if _, err = tx.Exec("DELETE FROM note_assets WHERE sha=?", f.id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("DELETE FROM notes WHERE id=?", id); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO native_meta VALUES('purged_note:'||?,?)", id, timestamp()); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.notes.Delete(id)
	s.noteRevision.Add(1)
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var cleanup error
	for _, f := range files {
		if sha, ok := noteAssetName(f.body); ok && sha == f.id {
			if err := root.Remove(filepath.Join(noteAssetsDir, f.body)); err != nil && !errors.Is(err, os.ErrNotExist) {
				cleanup = errors.Join(cleanup, err)
			}
		}
	}
	return cleanup
}

func withoutNoteCards(g Graph, remove func(Node) bool) Graph {
	deleted := map[string]bool{}
	g.Nodes = slices.DeleteFunc(slices.Clone(g.Nodes), func(n Node) bool {
		if remove(n) {
			deleted[n.ID] = true
			return true
		}
		return false
	})
	if len(deleted) > 0 {
		g.Edges = slices.DeleteFunc(slices.Clone(g.Edges), func(e Edge) bool { return deleted[e.Source] || deleted[e.Target] })
	}
	return g
}
