package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
)

const noteColumns = "id,body,title,color,created_at,updated_at,deleted_at,legacy_id,revision,skin_override"

const noteSkinColumnQuery = "SELECT count(*) FROM pragma_table_info('notes') WHERE name='skin_override'"

const globalNotesSchema = `
	CREATE TABLE IF NOT EXISTS notes(
		id TEXT PRIMARY KEY, body TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', color TEXT NOT NULL,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL, deleted_at TEXT, legacy_id TEXT,
		revision INTEGER NOT NULL, skin_override TEXT NOT NULL DEFAULT '');
	CREATE INDEX IF NOT EXISTS notes_legacy ON notes(legacy_id) WHERE legacy_id IS NOT NULL;
	CREATE TABLE IF NOT EXISTS note_drafts(note_id TEXT PRIMARY KEY, body TEXT NOT NULL, updated_at TEXT NOT NULL);
	CREATE TABLE IF NOT EXISTS note_windows(note_id TEXT PRIMARY KEY, x REAL NOT NULL, y REAL NOT NULL,
		width REAL NOT NULL, height REAL NOT NULL, pinned INTEGER NOT NULL, open INTEGER NOT NULL);
	CREATE TABLE IF NOT EXISTS note_assets(sha TEXT PRIMARY KEY, file TEXT NOT NULL, mime TEXT NOT NULL,
		width INTEGER NOT NULL, height INTEGER NOT NULL, bytes INTEGER NOT NULL, created_at TEXT NOT NULL);
	CREATE TABLE IF NOT EXISTS note_asset_refs(note_id TEXT NOT NULL, sha TEXT NOT NULL, PRIMARY KEY(note_id,sha));
	CREATE INDEX IF NOT EXISTS note_asset_refs_sha ON note_asset_refs(sha);
	CREATE TABLE IF NOT EXISTS note_files(id TEXT PRIMARY KEY, note_id TEXT NOT NULL, path TEXT NOT NULL,
		name TEXT NOT NULL, size INTEGER NOT NULL, modified_at TEXT NOT NULL, added_at TEXT NOT NULL);
	CREATE INDEX IF NOT EXISTS note_files_note ON note_files(note_id);
`

type Note struct {
	ID           string `json:"id"`
	Body         string `json:"body"`
	Title        string `json:"title,omitempty"`
	Color        string `json:"color"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
	DeletedAt    string `json:"deletedAt,omitempty"`
	LegacyID     string `json:"legacyId,omitempty"`
	Revision     int    `json:"revision"`
	SkinOverride string `json:"skinOverride,omitempty"`
}

type NoteContent struct {
	Body, Title, Color string
	SkinOverride       string `json:"SkinOverride,omitempty"`
}

func (n Note) Content() NoteContent {
	return NoteContent{Body: n.Body, Title: n.Title, Color: n.Color, SkinOverride: n.SkinOverride}
}

func (n Note) DisplayName() string {
	if n.Title != "" {
		return n.Title
	}
	return noteName(n.Body)
}

func noteRow(row interface{ Scan(...any) error }) (Note, error) {
	var n Note
	var deleted, legacy sql.NullString
	err := row.Scan(&n.ID, &n.Body, &n.Title, &n.Color, &n.CreatedAt, &n.UpdatedAt, &deleted, &legacy, &n.Revision, &n.SkinOverride)
	n.DeletedAt, n.LegacyID = deleted.String, legacy.String
	return n, err
}

func insertNote(tx *sql.Tx, n Note, ignoreExisting bool) error {
	if err := validateNoteBody(n.Body); err != nil {
		return err
	}
	insert := "INSERT INTO notes(" + noteColumns + ") VALUES(?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?)"
	if ignoreExisting {
		insert += " ON CONFLICT(id) DO NOTHING"
	}
	_, err := tx.Exec(insert, n.ID, n.Body, n.Title, n.Color, n.CreatedAt, n.UpdatedAt, n.DeletedAt, n.LegacyID, n.Revision, n.SkinOverride)
	return err
}

func newNote(id string, c NoteContent) Note {
	now := timestamp()
	return Note{ID: id, Body: c.Body, Title: c.Title, Color: noteSwatch(c.Color).Name, CreatedAt: now, UpdatedAt: now, Revision: 1, SkinOverride: c.SkinOverride}
}

func (s *Store) loadNotes() error {
	rows, err := s.DB.Query("SELECT " + noteColumns + " FROM notes")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		n, err := noteRow(rows)
		if err != nil {
			return err
		}
		s.notes.Store(n.ID, n)
	}
	return rows.Err()
}

func (s *Store) cacheNote(n Note) {
	s.notes.Store(n.ID, n)
	s.noteRevision.Add(1)
}

// Note returns the latest committed note, including one in the recycle bin.
func (s *Store) Note(id string) (Note, error) {
	if n, ok := s.notes.Load(id); ok {
		return n.(Note), nil
	}
	return Note{}, errNoteMissing
}

func (s *Store) CreateNote(content NoteContent) (Note, error) {
	n := newNote(uuid(), content)
	if err := s.createNoteWithID(n); err != nil {
		return Note{}, err
	}
	return n, nil
}

func (s *Store) createNoteWithID(n Note) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = insertNote(tx, n, false); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.cacheNote(n)
	return nil
}

var errNoteConflict = errors.New("便签已在别处修改")

func (s *Store) UpdateNote(id string, revision int, content NoteContent) (Note, error) {
	_, n, err := s.changeNote(id, content, revision, nil, nil)
	return n, err
}

func (s *Store) changeNote(id string, content NoteContent, revision int, expected *NoteContent, draft *NoteDraft) (Note, Note, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return Note{}, Note{}, err
	}
	defer tx.Rollback()
	old, err := noteRow(tx.QueryRow("SELECT "+noteColumns+" FROM notes WHERE id=? AND deleted_at IS NULL", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = errNoteMissing
	}
	if err != nil {
		return Note{}, Note{}, err
	}
	if expected != nil && old.Content() != *expected || expected == nil && old.Revision != revision {
		return old, old, errNoteConflict
	}
	if err = validateNoteBody(content.Body); err != nil {
		return old, old, err
	}
	content.Color = noteSwatch(content.Color).Name
	n := old
	if old.Content() != content {
		n.Body, n.Title, n.Color = content.Body, content.Title, content.Color
		n.SkinOverride = content.SkinOverride
		n.UpdatedAt, n.Revision = timestamp(), old.Revision+1
		result, err := tx.Exec("UPDATE notes SET body=?,title=?,color=?,skin_override=?,updated_at=?,revision=? WHERE id=? AND revision=?",
			n.Body, n.Title, n.Color, n.SkinOverride, n.UpdatedAt, n.Revision, id, old.Revision)
		if err != nil {
			return old, old, err
		}
		if count, err := result.RowsAffected(); err != nil {
			return old, old, err
		} else if count != 1 {
			return old, old, errNoteConflict
		}
	}
	if draft != nil {
		if _, err = tx.Exec(deleteNoteDraftSQL, draft.NoteID, draft.Body, draft.UpdatedAt); err != nil {
			return old, old, err
		}
	}
	if err = tx.Commit(); err != nil {
		return old, old, err
	}
	if n != old {
		s.cacheNote(n)
	}
	return old, n, nil
}

func (s *Store) TrashNote(id string, revision int) error {
	return s.setNoteDeleted(id, revision, true)
}

func (s *Store) RestoreNote(id string, revision int) error {
	return s.setNoteDeleted(id, revision, false)
}

func (s *Store) setNoteDeleted(id string, revision int, deleted bool) error {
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
	if (n.DeletedAt != "") == deleted {
		return nil
	}
	n.UpdatedAt, n.Revision = timestamp(), n.Revision+1
	n.DeletedAt = ""
	if deleted {
		n.DeletedAt = n.UpdatedAt
		if _, err = tx.Exec("UPDATE note_windows SET open=0 WHERE note_id=?", id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("UPDATE notes SET updated_at=?,deleted_at=NULLIF(?,''),revision=? WHERE id=?", n.UpdatedAt, n.DeletedAt, n.Revision, id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.cacheNote(n)
	return nil
}

type NoteCanvasReference struct {
	ProjectID, Name, DeletedAt string
	Count                      int
}

type NoteListEntry struct {
	Note
	Canvases []NoteCanvasReference
	Pinned   bool
}

// ListNotes searches titles and bodies. trashed selects the note recycle bin.
func (s *Store) ListNotes(query string, trashed bool) ([]NoteListEntry, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	rows, err := s.DB.Query("SELECT "+noteColumns+" FROM notes WHERE (deleted_at IS NOT NULL)=? ORDER BY julianday(updated_at) DESC,id", trashed)
	if err != nil {
		return nil, err
	}
	var list []NoteListEntry
	ids := make(map[string]int)
	query = strings.ToLower(strings.TrimSpace(query))
	for rows.Next() {
		n, err := noteRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if strings.Contains(strings.ToLower(n.Title), query) || strings.Contains(strings.ToLower(n.Body), query) {
			ids[n.ID] = len(list)
			list = append(list, NoteListEntry{Note: n})
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(list) == 0 {
		return list, err
	}
	rows, err = s.DB.Query(`SELECT json_extract(node.value,'$.noteId'), projects.id, coalesce(body->>'name',''), coalesce(body->>'deletedAt',''), count(*)
		FROM projects, json_each(body,'$.graph.nodes') node
		WHERE node.value->>'kind'='note' AND json_type(node.value,'$.noteId')='text'
		GROUP BY 1,2 ORDER BY 3,2`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var ref NoteCanvasReference
		if err = rows.Scan(&id, &ref.ProjectID, &ref.Name, &ref.DeletedAt, &ref.Count); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := ids[id]; ok {
			list[i].Canvases = append(list[i].Canvases, ref)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	windows, err := s.NoteWindows()
	if err != nil {
		return nil, err
	}
	for _, w := range windows {
		if i, ok := ids[w.NoteID]; ok {
			list[i].Pinned = w.Open
		}
	}
	return list, nil
}

func (e *Editor) PlaceNote(id string, at Point) (Node, error) {
	if e.store == nil || e.Project.DeletedAt != "" {
		return Node{}, errNoteMissing
	}
	if math.IsNaN(at.X) || math.IsNaN(at.Y) || math.IsInf(at.X, 0) || math.IsInf(at.Y, 0) {
		return Node{}, errors.New("便签位置无效")
	}
	note, err := e.store.Note(id)
	if err != nil || note.DeletedAt != "" {
		return Node{}, errNoteMissing
	}
	n := newNoteNode(e.Project.ID, at, "")
	n.NoteID = id
	n = noteReference(n)
	if err = e.Add([]Node{n}, nil); err != nil {
		return Node{}, err
	}
	return n, nil
}

type noteJSONRow struct{ id, body string }

func noteJSONRows(tx *sql.Tx, query string, args ...any) ([]noteJSONRow, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []noteJSONRow
	for rows.Next() {
		var row noteJSONRow
		if err := rows.Scan(&row.id, &row.body); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func noteReference(n Node) Node {
	return Node{ID: n.ID, ProjectID: n.ProjectID, Kind: noteNodeKind, NoteID: n.NoteID,
		Position: n.Position, PositionLocked: n.PositionLocked, NoteSize: n.NoteSize}
}

func noteFromLegacyNode(n Node, at string) Note {
	title := n.Name
	if n.LegacyNoteID == "" && (title == noteName(n.Config.Text) || title == noteName("")) {
		title = ""
	}
	note := newNote(n.ID, NoteContent{Body: n.Config.Text, Title: title, Color: n.NoteColor})
	note.LegacyID = n.LegacyNoteID
	if at != "" {
		note.CreatedAt, note.UpdatedAt = at, at
	}
	return note
}

func migrateNoteNode(tx *sql.Tx, n *Node, at string) error {
	if !n.isNote() || n.NoteID != "" {
		return nil
	}
	if err := insertNote(tx, noteFromLegacyNode(*n, at), true); err != nil {
		return err
	}
	n.NoteID = n.ID
	*n = noteReference(*n)
	return nil
}

func migrateNoteReferences(tx *sql.Tx) error {
	projects, err := noteJSONRows(tx, `SELECT id,body FROM projects
		WHERE EXISTS (SELECT 1 FROM json_each(body,'$.graph.nodes') WHERE value->>'kind'='note' AND coalesce(value->>'noteId','')='')`)
	if err != nil {
		return err
	}
	for _, row := range projects {
		var p Project
		if err = json.Unmarshal([]byte(row.body), &p); err != nil {
			return err
		}
		for i := range p.Graph.Nodes {
			if err = migrateNoteNode(tx, &p.Graph.Nodes[i], p.CreatedAt); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("UPDATE projects SET body=? WHERE id=?", string(encode(p)), row.id); err != nil {
			return err
		}
	}
	trash, err := noteJSONRows(tx, `SELECT id,body FROM canvas_trash
		WHERE body->>'$.node.kind'='note' AND coalesce(body->>'$.node.noteId','')='' ORDER BY rowid DESC`)
	if err != nil {
		return err
	}
	for _, row := range trash {
		var t Trash
		if err = json.Unmarshal([]byte(row.body), &t); err != nil {
			return err
		}
		if err = migrateNoteNode(tx, &t.Node, t.DeletedAt); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE canvas_trash SET body=? WHERE id=?", string(encode(t)), row.id); err != nil {
			return err
		}
	}
	return nil
}

func migrateGlobalNotes(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var migrated int
	if err = tx.QueryRow("SELECT count(*) FROM native_meta WHERE key='global_notes_v1'").Scan(&migrated); err != nil {
		return err
	}
	if migrated != 0 {
		var columns int
		if err = tx.QueryRow(noteSkinColumnQuery).Scan(&columns); err != nil || columns != 0 {
			return err
		}
		if _, err = tx.Exec("ALTER TABLE notes ADD COLUMN skin_override TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
		return tx.Commit()
	}
	legacy := make(map[string]bool)
	for _, table := range []string{"note_drafts", "note_windows"} {
		var count int
		if err = tx.QueryRow("SELECT count(*) FROM pragma_table_info(?) WHERE name='node_id'", table).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			legacy[table] = true
			if _, err = tx.Exec("ALTER TABLE " + table + " RENAME TO " + table + "_legacy"); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(globalNotesSchema); err != nil {
		return err
	}
	if err = migrateNoteReferences(tx); err != nil {
		return err
	}
	if legacy["note_drafts"] {
		if _, err = tx.Exec(`INSERT INTO notes(id,body,color,created_at,updated_at,revision)
			SELECT node_id,body,'butter',updated_at,updated_at,1 FROM note_drafts_legacy
			WHERE NOT EXISTS (SELECT 1 FROM notes WHERE id=node_id)
			AND NOT EXISTS (SELECT 1 FROM purged_nodes WHERE id=node_id);
			INSERT INTO note_drafts SELECT node_id,body,updated_at FROM note_drafts_legacy WHERE node_id IN (SELECT id FROM notes);
			DROP TABLE note_drafts_legacy;`); err != nil {
			return err
		}
	}
	if legacy["note_windows"] {
		if _, err = tx.Exec(`INSERT INTO note_windows
			SELECT node_id,x,y,width,height,pinned,open FROM note_windows_legacy WHERE node_id IN (SELECT id FROM notes);
			DROP TABLE note_windows_legacy;`); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO native_meta VALUES('global_notes_v1',?)", timestamp()); err != nil {
		return err
	}
	return tx.Commit()
}
