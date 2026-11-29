package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
)

type NoteDraft struct {
	NodeID, ProjectID, Body, UpdatedAt string
}

// SaveNoteDraft only writes the draft row. The returned draft identifies the
// exact version that a later canvas commit can retire.
func (s *Store) SaveNoteDraft(projectID, nodeID, body string) (NoteDraft, error) {
	if err := validateNoteBody(body); err != nil {
		return NoteDraft{}, err
	}
	if projectID == "" || nodeID == "" {
		return NoteDraft{}, errNoteMissing
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	draft := NoteDraft{NodeID: nodeID, ProjectID: projectID, Body: body, UpdatedAt: timestamp()}
	result, err := s.DB.Exec(`INSERT INTO note_drafts(node_id, project_id, body, updated_at)
		SELECT ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM purged_nodes WHERE id=?)
		ON CONFLICT(node_id) DO UPDATE SET body=excluded.body, updated_at=excluded.updated_at
		WHERE note_drafts.project_id=excluded.project_id`, nodeID, projectID, body, draft.UpdatedAt, nodeID)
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

func (s *Store) NoteDraft(projectID, nodeID string) (NoteDraft, error) {
	draft := NoteDraft{NodeID: nodeID, ProjectID: projectID}
	err := s.DB.QueryRow("SELECT body, updated_at FROM note_drafts WHERE node_id=? AND project_id=?", nodeID, projectID).
		Scan(&draft.Body, &draft.UpdatedAt)
	if err != nil {
		return NoteDraft{}, err
	}
	return draft, nil
}

const deleteNoteDraftSQL = "DELETE FROM note_drafts WHERE node_id=? AND project_id=? AND body=? AND updated_at=?"

func (s *Store) DeleteNoteDraft(draft NoteDraft) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	_, err := s.DB.Exec(deleteNoteDraftSQL, draft.NodeID, draft.ProjectID, draft.Body, draft.UpdatedAt)
	return err
}

// Recover drafts into the last committed canvases before any editor opens.
// Each canvas update and the removal of its drafts commit together.
func recoverNoteDrafts(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	drafts := map[string]map[string]string{}
	rows, err := tx.Query("SELECT project_id, node_id, body FROM note_drafts")
	if err != nil {
		return err
	}
	for rows.Next() {
		var projectID, nodeID, body string
		if err = rows.Scan(&projectID, &nodeID, &body); err != nil {
			rows.Close()
			return err
		}
		if drafts[projectID] == nil {
			drafts[projectID] = map[string]string{}
		}
		drafts[projectID][nodeID] = body
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(drafts) == 0 {
		return err
	}
	for projectID, notes := range drafts {
		var raw string
		err = tx.QueryRow("SELECT body FROM projects WHERE id=?", projectID).Scan(&raw)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		var p Project
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return err
		}
		changed := false
		for i := range p.Graph.Nodes {
			n := &p.Graph.Nodes[i]
			body, exists := notes[n.ID]
			if !exists || !n.isNote() || n.Config.Text == body {
				continue
			}
			if err = n.setNoteBody(body); err != nil {
				return err
			}
			n.ConfigVersion++
			changed = true
		}
		if changed {
			p.Revision++
			p.UpdatedAt = timestamp()
			if _, err = tx.Exec("UPDATE projects SET body=? WHERE id=?", string(encode(p)), projectID); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("DELETE FROM note_drafts"); err != nil {
		return err
	}
	return tx.Commit()
}

type NoteWindow struct {
	NodeID              string
	X, Y, Width, Height float64
	Pinned, Open        bool
}

func (s *Store) SaveNoteWindow(w NoteWindow) error {
	if w.NodeID == "" {
		return errNoteMissing
	}
	for _, n := range [...]float64{w.X, w.Y, w.Width, w.Height} {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("便签窗口位置或尺寸无效")
		}
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	result, err := s.DB.Exec(`INSERT INTO note_windows(node_id, x, y, width, height, pinned, open)
		SELECT ?, ?, ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM purged_nodes WHERE id=?)
		ON CONFLICT(node_id) DO UPDATE SET x=excluded.x, y=excluded.y, width=excluded.width,
		height=excluded.height, pinned=excluded.pinned, open=excluded.open`,
		w.NodeID, w.X, w.Y, w.Width, w.Height, w.Pinned, w.Open, w.NodeID)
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
	rows, err := s.DB.Query("SELECT node_id, x, y, width, height, pinned, open FROM note_windows ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var windows []NoteWindow
	for rows.Next() {
		var w NoteWindow
		if err = rows.Scan(&w.NodeID, &w.X, &w.Y, &w.Width, &w.Height, &w.Pinned, &w.Open); err != nil {
			return nil, err
		}
		windows = append(windows, w)
	}
	return windows, rows.Err()
}
