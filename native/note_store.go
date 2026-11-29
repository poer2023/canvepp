package main

import (
	"database/sql"
	"errors"
	"math"
)

type NoteDraft struct {
	NoteID, Body, UpdatedAt string
}

// SaveNoteDraft writes a separate recovery row. A commit retires only the
// exact draft it consumes, allowing a newer snapshot to survive.
func (s *Store) SaveNoteDraft(noteID, body string) (NoteDraft, error) {
	if err := validateNoteBody(body); err != nil {
		return NoteDraft{}, err
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	draft := NoteDraft{NoteID: noteID, Body: body, UpdatedAt: timestamp()}
	result, err := s.DB.Exec(`INSERT INTO note_drafts(note_id, body, updated_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM notes WHERE id=? AND deleted_at IS NULL)
		ON CONFLICT(note_id) DO UPDATE SET body=excluded.body, updated_at=excluded.updated_at`,
		noteID, body, draft.UpdatedAt, noteID)
	if err != nil {
		return NoteDraft{}, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return NoteDraft{}, err
	} else if n == 0 {
		return NoteDraft{}, errNoteMissing
	}
	return draft, nil
}

func (s *Store) NoteDraft(noteID string) (NoteDraft, error) {
	draft := NoteDraft{NoteID: noteID}
	err := s.DB.QueryRow("SELECT body, updated_at FROM note_drafts WHERE note_id=?", noteID).
		Scan(&draft.Body, &draft.UpdatedAt)
	if err != nil {
		return NoteDraft{}, err
	}
	return draft, nil
}

const deleteNoteDraftSQL = "DELETE FROM note_drafts WHERE note_id=? AND body=? AND updated_at=?"

func (s *Store) DeleteNoteDraft(draft NoteDraft) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	_, err := s.DB.Exec(deleteNoteDraftSQL, draft.NoteID, draft.Body, draft.UpdatedAt)
	return err
}

func recoverNoteDrafts(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	drafts, err := noteJSONRows(tx, "SELECT note_id,body FROM note_drafts")
	if err != nil || len(drafts) == 0 {
		return err
	}
	for _, d := range drafts {
		if err = validateNoteBody(d.body); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE notes SET body=?, updated_at=?, revision=revision+1 WHERE id=? AND body<>?", d.body, timestamp(), d.id, d.body); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("DELETE FROM note_drafts"); err != nil {
		return err
	}
	return tx.Commit()
}

type NoteWindow struct {
	NoteID              string
	X, Y, Width, Height float64
	Pinned, Open        bool
}

func (s *Store) SaveNoteWindow(w NoteWindow) error {
	for _, n := range [...]float64{w.X, w.Y, w.Width, w.Height} {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("便签窗口位置或尺寸无效")
		}
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	result, err := s.DB.Exec(`INSERT INTO note_windows(note_id, x, y, width, height, pinned, open)
		SELECT ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM notes WHERE id=? AND (deleted_at IS NULL OR NOT ?))
		ON CONFLICT(note_id) DO UPDATE SET x=excluded.x, y=excluded.y, width=excluded.width,
		height=excluded.height, pinned=excluded.pinned, open=excluded.open`,
		w.NoteID, w.X, w.Y, w.Width, w.Height, w.Pinned, w.Open, w.NoteID, w.Open)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errNoteMissing
	}
	return nil
}

func (s *Store) NoteWindows() ([]NoteWindow, error) {
	rows, err := s.DB.Query("SELECT note_id, x, y, width, height, pinned, open FROM note_windows ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var windows []NoteWindow
	for rows.Next() {
		var w NoteWindow
		if err = rows.Scan(&w.NoteID, &w.X, &w.Y, &w.Width, &w.Height, &w.Pinned, &w.Open); err != nil {
			return nil, err
		}
		windows = append(windows, w)
	}
	return windows, rows.Err()
}
