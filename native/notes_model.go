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
	group      *noteEditSession
}

func (h *noteHistory) push(d NoteDelta) {
	h.group = nil
	if len(h.undo) == undoLimit {
		h.undo = slices.Delete(h.undo, 0, 1)
	}
	h.undo = append(h.undo, d)
	h.redo = nil
}

func (h *noteHistory) recordEdit(edit *noteEditSession, d NoteDelta) {
	if h.group == edit && len(h.undo) > 0 {
		last := &h.undo[len(h.undo)-1]
		if last.After == d.Before {
			last.After = d.After
			return
		}
	}
	h.push(d)
	h.group = edit
}

func (h *noteHistory) apply(s *Store, redo bool) (string, error) {
	h.group = nil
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
	e.onSelection = func() { a.companionSelectionChanged(e) }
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

// noteEditOwner includes draining canvas edits so their draft cannot be
// overwritten by a host taking over before the commit completes.
func (a *desktop) noteEditOwner(id string) *noteEditSession {
	for _, edit := range []*noteEditSession{a.notes.active, a.notes.library} {
		if edit != nil && !edit.discarded && edit.node.noteIdentity() == id {
			return edit
		}
	}
	if w := a.noteWindows.open[id]; w != nil && !w.edit.passive && !w.edit.discarded {
		return w.edit
	}
	for _, edit := range a.notes.pending {
		if edit.node.noteIdentity() == id && !edit.discarded {
			return edit
		}
	}
	return nil
}

func (a *desktop) noteEditBusy(id string) bool {
	edit := a.noteEditOwner(id)
	return edit != nil && (a.notes.active == edit || a.notes.library == edit ||
		edit.body != edit.note.Body || a.noteSessionTitle(edit) != edit.note.Title ||
		edit.writing || len(edit.commits) != 0 || edit.ending)
}

var errNoteEditPending = errors.New("当前便签操作尚未完成")

// claimNoteEdit serializes a handoff through the originating host's save
// queue. A failed save leaves the source mounted and able to retry.
func (a *desktop) claimNoteEdit(id string, target *noteEditSession, done func(error)) {
	if a.closing || a.closed {
		done(errNoteWindowBusy)
		return
	}
	owner := a.noteEditOwner(id)
	if owner == nil || owner == target {
		done(nil)
		return
	}
	if owner.ending || owner.tools.busy || owner.tools.file.busy {
		done(errNoteEditPending)
		return
	}
	if owner == a.notes.library {
		a.finishLibraryNote(true, done)
		return
	}
	w := a.noteWindows.open[id]
	if w != nil && w.edit == owner && w.closing {
		done(errors.New("正在关闭便签窗口"))
		return
	}
	owner.ending = true
	owner.input.SetLocked(true)
	a.afterNoteSessionCommit(owner, func(err error) {
		owner.ending = false
		if err != nil {
			owner.input.SetLocked(false)
		} else {
			switch {
			case a.notes.active == owner:
				a.notes.active = nil
			case w != nil && w.edit == owner:
				owner.passive = true
				w.history.group = nil
				owner.tools.title = nil
				owner.tools.linkEdit = nil
				owner.input.Reload(owner.note.Body)
			}
		}
		done(err)
		a.refreshNotePreview(owner)
	})
}

// useNoteEditor runs a focus or toolbar gesture in the host that requested it.
func (a *desktop) useNoteEditor(edit *noteEditSession, action func()) {
	if a.closing || a.closed || edit.ending || edit.discarded || edit.tools.busy {
		return
	}
	if !edit.passive {
		if a.noteSessionLive(edit) {
			action()
		}
		return
	}
	id := edit.node.noteIdentity()
	a.claimNoteEdit(id, edit, func(err error) {
		l := &a.notesLibrary
		w := a.noteWindows.open[id]
		if err == nil {
			note, loadErr := a.store.Note(id)
			if loadErr != nil || note.DeletedAt != "" || a.closing || a.closed {
				return
			}
			if w == nil || w.edit != edit || w.closing {
				if l.preview != edit || l.selected != id || l.switching || a.notes.library != nil {
					return
				}
				a.notes.library, l.preview = edit, nil
				l.saveErr, l.editorErr = nil, nil
			}
			edit.note, edit.body, edit.node.Config.Text = note, note.Body, note.Body
			edit.node.NoteColor = note.Color
			edit.input.Reload(note.Body)
			edit.baseline = edit.input.Markdown()
			edit.passive, edit.historyError = false, nil
			edit.input.SetLocked(false)
			action()
		} else if w != nil && w.edit == edit {
			edit.historyError = err
		} else {
			l.editorErr = err
		}
		a.refreshNotePreview(edit)
	})
}

func (a *desktop) syncPassiveNote(edit *noteEditSession, note Note) {
	edit.note, edit.node.Config.Text, edit.node.NoteColor = note, note.Body, note.Color
	body := a.noteWithLiveBody(note).Body
	if edit.body != body {
		edit.body = body
		edit.input.Reload(body)
		edit.baseline = edit.input.Markdown()
	}
}

// The persisted revision drives indexes. Only read-only surfaces use the
// current editor's uncommitted Markdown, including during a failed handoff.
func (a *desktop) refreshNotePreview(edit *noteEditSession) {
	a.invalidateNoteTools(edit)
	if preview := a.notesLibrary.preview; preview != nil && preview.note.ID == edit.note.ID {
		if preview.tools.editor.Valid() {
			preview.tools.editor.Invalidate()
		}
	}
}

func (a *desktop) noteWithLiveBody(note Note) Note {
	if edit := a.noteEditOwner(note.ID); edit != nil && !edit.placing {
		note.Body = edit.body
	}
	return note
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
				e.deselectNode(node.ID)
				return true
			})
			e.Trash = slices.DeleteFunc(e.Trash, func(t Trash) bool { return t.Node.NoteID == id })
			e.reindex()
		} else if n.DeletedAt != "" {
			for card := range e.Selection {
				if node := e.Node(card); node != nil && node.NoteID == id {
					e.deselectNode(card)
				}
			}
		}
		a.discardMissingCanvasNotes(e)
	}
	a.companionEvent("board", "")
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
	if a.closing || a.closed || a.notes.library != nil || a.noteEditOwner(id) != nil {
		return nil, errors.New("便签正在编辑")
	}
	if err := a.store.activeNote(id); err != nil {
		return nil, err
	}
	edit := a.newLibraryNoteEdit(id, options)
	a.notes.library = edit
	return edit, nil
}

func (a *desktop) newLibraryNoteEdit(id string, options noteview.EditorOptions) *noteEditSession {
	node := newNoteNode("", Point{}, "")
	node.ID, node.NoteID = id, id
	var edit *noteEditSession
	onCommit := options.OnCommit
	options.OnCommit = func(reason noteview.CommitReason) {
		if a.notes.library != edit || edit.ending {
			return
		}
		a.commitNoteSession(edit)
		a.settleCanvasNoteCommits()
		if onCommit != nil {
			onCommit(reason)
		}
	}
	edit = a.newNoteEditSession(nil, node, options)
	edit.committed = &a.notes.libraryHistory
	return edit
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
	edit.ending = true
	edit.input.SetLocked(true)
	a.CommitGlobalNoteEdit(func(err error) {
		edit.ending = false
		if err == nil {
			a.notes.library = nil
			a.notes.libraryHistory.group = nil
		} else {
			edit.input.SetLocked(false)
		}
		done(err)
		a.refreshNotePreview(edit)
	})
}

func (a *desktop) UpdateGlobalNote(id string, revision int, content NoteContent) (Note, error) {
	edit := a.notes.library
	history := &a.notes.libraryHistory
	if w := a.noteWindows.open[id]; w != nil && (edit == nil || edit.note.ID != id) {
		history = &w.history
	}
	return a.updateGlobalNote(id, revision, content, edit, history.push)
}

func (a *desktop) updateGlobalNote(id string, revision int, content NoteContent, edit *noteEditSession, record func(NoteDelta)) (Note, error) {
	ownCleanEdit := edit != nil && edit.note.ID == id && edit.body == edit.note.Body && !edit.writing && len(edit.commits) == 0
	if !ownCleanEdit && a.noteEditBusy(id) {
		return Note{}, errors.New("请先保存当前便签")
	}
	old, next, err := a.store.changeNote(id, content, revision, nil, nil)
	if err == nil && old != next {
		record(NoteDelta{NoteID: id, Before: old.Content(), After: next.Content()})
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
