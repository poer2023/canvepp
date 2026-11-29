package main

import (
	"database/sql"
	"errors"
	"slices"

	"canvepp/native/internal/noteview"
)

func (n Node) noteIdentity() string {
	if n.NoteID != "" {
		return n.NoteID
	}
	return n.ID
}

func (e *Editor) visible(n Node) bool {
	if !n.isNote() || n.NoteID == "" || e.store == nil {
		return true
	}
	note, err := e.store.Note(n.NoteID)
	return err == nil && note.DeletedAt == ""
}

// resolvedNote is a view of the note. Its text, name and color are never
// written back to the reference node.
func (e *Editor) resolvedNote(n Node) Node {
	if !n.isNote() || n.NoteID == "" || e.store == nil {
		return n
	}
	if note, err := e.store.Note(n.NoteID); err == nil {
		n.Name, n.Config.Text, n.NoteColor = note.DisplayName(), note.Body, note.Color
		n.ConfigVersion = note.Revision
	}
	return n
}

func (e *Editor) notesRevision() uint64 {
	if e.store == nil {
		return 0
	}
	return e.store.noteRevision.Load()
}

func (e *Editor) prepareNoteCards(nodes []Node, copies map[string]NoteContent) ([]Node, error) {
	if e.store == nil || !slices.ContainsFunc(nodes, Node.isNote) {
		return nodes, nil
	}
	s := e.store
	s.writes.Lock()
	defer s.writes.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	nodes = slices.Clone(nodes)
	var added []Note
	for i := range nodes {
		n := &nodes[i]
		if !n.isNote() {
			continue
		}
		content, copying := copies[n.ID]
		if n.NoteID != "" && !copying {
			if err = noteExists(tx, n.NoteID); err != nil {
				return nil, err
			}
		} else {
			var note Note
			if copying {
				note = newNote(n.ID, content)
			} else {
				note = noteFromLegacyNode(*n, "")
			}
			if err = insertNote(tx, note, false); err != nil {
				return nil, err
			}
			if copying && n.NoteID != "" {
				if err = cloneNoteAttachments(tx, n.NoteID, &note); err != nil {
					return nil, err
				}
			}
			added = append(added, note)
			n.NoteID = note.ID
		}
		*n = noteReference(*n)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	for _, note := range added {
		s.cacheNote(note)
	}
	return nodes, nil
}

type NoteDelta struct {
	NoteID, CardID string
	Before, After  NoteContent
}

func (s *Store) ApplyNoteDelta(d NoteDelta, forward bool) error {
	from, to := d.Before, d.After
	if !forward {
		from, to = to, from
	}
	_, _, err := s.changeNote(d.NoteID, to, 0, &from, nil)
	if errors.Is(err, errNoteMissing) {
		return errNoteConflict
	}
	return err
}

type noteHistory struct {
	undo, redo []NoteDelta
}

func (h *noteHistory) push(d NoteDelta) {
	if len(h.undo) == undoLimit {
		h.undo = slices.Delete(h.undo, 0, 1)
	}
	h.undo = append(h.undo, d)
	h.redo = nil
}

func (h *noteHistory) apply(s *Store, redo bool) (string, error) {
	from, to := &h.undo, &h.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return "", nil
	}
	d := (*from)[len(*from)-1]
	err := s.ApplyNoteDelta(d, redo)
	if err == nil || errors.Is(err, errNoteConflict) {
		*from = slices.Delete(*from, len(*from)-1, len(*from))
		*to = append(*to, d)
	}
	return d.NoteID, err
}

func (e *Editor) recordNoteDelta(d NoteDelta, nodes []nodeDelta) {
	c := command{Label: "修改便签", Note: &d, Nodes: nodes}
	e.apply(c, true)
	e.recordCommand(c, "")
	e.pushUndo(c)
	e.redo = nil
	e.changed()
	if e.noteChanged != nil {
		e.noteChanged(d.NoteID)
	}
}

// CommitNoteDraft updates the note and retires the matching recovery row
// in one transaction. The originating canvas owns only the history entry.
func (e *Editor) CommitNoteDraft(cardID string, revision int, draft NoteDraft) (Note, error) {
	before, err := e.store.Note(draft.NoteID)
	if err != nil {
		return Note{}, err
	}
	c := before.Content()
	c.Body = draft.Body
	old, next, err := e.store.changeNote(before.ID, c, revision, nil, &draft)
	if err == nil && old != next {
		e.recordNoteDelta(NoteDelta{before.ID, cardID, old.Content(), next.Content()}, nil)
	}
	return next, err
}

func (e *Editor) replayNoteDelta(c command, forward bool) (bool, error) {
	if c.Note == nil {
		return true, nil
	}
	err := e.store.ApplyNoteDelta(*c.Note, forward)
	if err == nil {
		if e.noteChanged != nil {
			e.noteChanged(c.Note.NoteID)
		}
		return true, nil
	}
	if e.noteHistoryError != nil {
		e.noteHistoryError(err)
	}
	return false, err
}

func noteExists(tx *sql.Tx, id string) error {
	var v int
	err := tx.QueryRow("SELECT 1 FROM notes WHERE id=?", id).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return errNoteMissing
	}
	return err
}

func (e *Editor) noteWasPurged(n Node) bool {
	if !n.isNote() || n.NoteID == "" || e.store == nil {
		return false
	}
	_, err := e.store.Note(n.NoteID)
	return errors.Is(err, errNoteMissing)
}

func (e *Editor) editNoteCard(old, n Node) error {
	before, err := e.store.Note(n.NoteID)
	if err != nil {
		return err
	}
	content := before.Content()
	if n.ConfigVersion != 0 {
		content.Body, content.Color = n.Config.Text, n.NoteColor
	}
	after := noteReference(n)
	nodes := []nodeDelta(nil)
	if old != after {
		nodes = append(nodes, nodeDelta{&old, &after})
	}
	if content == before.Content() {
		if len(nodes) != 0 {
			e.Do(command{Label: "修改便签", Nodes: nodes})
		}
		return nil
	}
	_, next, err := e.store.changeNote(n.NoteID, content, n.ConfigVersion, nil, nil)
	if err == nil && next != before {
		e.recordNoteDelta(NoteDelta{n.NoteID, n.ID, before.Content(), next.Content()}, nodes)
	}
	return err
}

func (a *desktop) bindNoteEditor(e *Editor) {
	e.store = a.store
	e.OnChange = func() { a.changed(e) }
	e.noteChanged = a.refreshGlobalNote
	e.noteHistoryError = func(err error) { a.message(err.Error()) }
}

// PlaceNoteOnCanvas adds a reference through the target canvas's save queue
// and history, without navigating away from the current view.
func (a *desktop) PlaceNoteOnCanvas(noteID, projectID string, at Point) (Node, error) {
	e := a.editors[projectID]
	if e == nil {
		return Node{}, errNoteMissing
	}
	return e.PlaceNote(noteID, at)
}

func (a *desktop) noteEditBusy(id string) bool {
	if a.notes.active != nil && a.notes.active.node.noteIdentity() == id || a.notes.library != nil && a.notes.library.node.noteIdentity() == id {
		return true
	}
	for _, p := range a.notes.pending {
		if p.node.noteIdentity() == id && !p.discarded {
			return true
		}
	}
	if w := a.noteWindows.open[id]; w != nil {
		return w.edit.body != w.edit.note.Body || w.edit.writing || len(w.edit.commits) != 0
	}
	return false
}

// refreshGlobalNote reconciles an application-originated commit with every
// view. Paint and search also consult the revisioned Store cache.
func (a *desktop) refreshGlobalNote(id string) {
	n, err := a.store.Note(id)
	if err != nil || n.DeletedAt != "" {
		if w := a.noteWindows.open[id]; w != nil {
			a.discardCanvasNote(w.edit)
			a.removeNoteWindow(w)
		}
		if edit := a.notes.library; edit != nil && edit.node.noteIdentity() == id {
			a.discardCanvasNote(edit)
			a.notes.library = nil
		}
		if err != nil {
			delete(a.noteWindows.saved, id)
		} else if record, ok := a.noteWindows.saved[id]; ok {
			record.Open = false
			a.noteWindows.saved[id] = record
		}
	}
	for _, e := range a.editors {
		if err != nil {
			e.Project.Graph = withoutNoteCards(e.Project.Graph, func(node Node) bool {
				if node.NoteID != id {
					return false
				}
				delete(e.Selection, node.ID)
				return true
			})
			e.Trash = slices.DeleteFunc(e.Trash, func(t Trash) bool { return t.Node.NoteID == id })
			e.reindex()
		} else if n.DeletedAt != "" {
			for card := range e.Selection {
				if node := e.Node(card); node != nil && node.NoteID == id {
					delete(e.Selection, card)
				}
			}
		}
		a.discardMissingCanvasNotes(e)
	}
	if w := a.noteWindows.open[id]; w != nil && n.ID != "" {
		a.syncFloatingNoteContent(w, n)
	}
	if edit := a.notes.library; edit != nil && edit.note.ID == id {
		a.syncNoteSessionContent(edit, n)
	}
	a.canvasIndex.ids = nil
	a.refreshAssistantTextContext()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *desktop) TrashGlobalNote(id string, revision int) error {
	if a.noteEditBusy(id) {
		return errors.New("请先保存当前便签")
	}
	if err := a.store.TrashNote(id, revision); err != nil {
		return err
	}
	a.refreshGlobalNote(id)
	return nil
}

func (a *desktop) RestoreGlobalNote(id string, revision int) error {
	if err := a.store.RestoreNote(id, revision); err != nil {
		return err
	}
	a.refreshGlobalNote(id)
	return nil
}

func (a *desktop) PurgeGlobalNote(id string, revision int) error {
	err := a.store.PurgeNote(id, revision)
	a.refreshGlobalNote(id)
	return err
}

// BeginGlobalNoteEdit reserves the note for the library editor. The session
// stays reserved until EndGlobalNoteEdit has saved its last snapshot.
func (a *desktop) BeginGlobalNoteEdit(id string, options noteview.EditorOptions) (*noteEditSession, error) {
	if a.closing || a.closed || a.notes.library != nil || a.noteEditBusy(id) || a.noteWindows.open[id] != nil {
		return nil, errors.New("便签正在编辑")
	}
	if err := a.store.activeNote(id); err != nil {
		return nil, err
	}
	node := newNoteNode("", Point{}, "")
	node.ID, node.NoteID = id, id
	var edit *noteEditSession
	onCommit := options.OnCommit
	options.OnCommit = func(reason noteview.CommitReason) {
		a.commitNoteSession(edit)
		a.settleCanvasNoteCommits()
		if onCommit != nil {
			onCommit(reason)
		}
	}
	edit = a.newNoteEditSession(nil, node, options)
	edit.committed = &a.notes.libraryHistory
	a.notes.library = edit
	return edit, nil
}

func (a *desktop) CommitGlobalNoteEdit(done func(error)) {
	if a.notes.library == nil {
		done(nil)
		return
	}
	a.afterNoteSessionCommit(a.notes.library, done)
}

func (a *desktop) EndGlobalNoteEdit(done func(error)) {
	edit := a.notes.library
	if edit == nil {
		done(nil)
		return
	}
	edit.input.SetLocked(true)
	a.afterNoteSessionCommit(edit, func(err error) {
		if err == nil {
			a.notes.library = nil
		} else {
			edit.input.SetLocked(false)
		}
		done(err)
	})
}

func (a *desktop) UpdateGlobalNote(id string, revision int, content NoteContent) (Note, error) {
	edit := a.notes.library
	ownCleanEdit := edit != nil && edit.note.ID == id && edit.body == edit.note.Body && !edit.writing && len(edit.commits) == 0
	if !ownCleanEdit && a.noteEditBusy(id) {
		return Note{}, errors.New("请先保存当前便签")
	}
	old, next, err := a.store.changeNote(id, content, revision, nil, nil)
	if err == nil && old != next {
		history := &a.notes.libraryHistory
		if w := a.noteWindows.open[id]; w != nil {
			history = &w.history
		}
		history.push(NoteDelta{NoteID: id, Before: old.Content(), After: next.Content()})
		a.refreshGlobalNote(id)
	}
	return next, err
}

func (a *desktop) GlobalNoteHistory(redo bool) error {
	return a.applyCommittedNoteHistory(&a.notes.libraryHistory, redo)
}

func (a *desktop) changeNoteSessionHistory(edit *noteEditSession, redo bool) {
	a.commitNoteSession(edit)
	if slices.Contains(a.notes.pending, edit) {
		edit.history = append(edit.history, redo)
		a.settleCanvasNoteCommits()
		return
	}
	a.replaySessionHistory(edit, redo)
}

func (a *desktop) replaySessionHistory(edit *noteEditSession, redo bool) {
	edit.historyError = a.applyCommittedNoteHistory(edit.committed, redo)
	a.invalidateNoteWindow(edit.note.ID)
}
