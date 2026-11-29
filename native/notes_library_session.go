package main

import (
	"canvepp/native/internal/noteview"
)

func (a *desktop) selectLibraryNote(id string, focusBody bool) {
	l := &a.notesLibrary
	if l.switching {
		return
	}
	if l.selected == id {
		if focusBody {
			a.focusLibraryNoteBody()
		}
		return
	}
	a.leaveNotesLibrary(func() {
		l.selected, l.purgeID, l.purgeOpen = id, "", false
		l.titleID, l.editorErr, l.saveErr = "", nil, nil
		l.preview, l.titleFocus = nil, false
		if focusBody {
			a.focusLibraryNoteBody()
		}
	})
}

func (a *desktop) startLibraryNote(item NoteListEntry) *noteEditSession {
	l := &a.notesLibrary
	if a.notes.library != nil || l.switching || item.DeletedAt != "" {
		return a.notes.library
	}
	options := noteview.EditorOptions{
		OnCommit: func(reason noteview.CommitReason) {
			if reason != noteview.CommitBlur {
				l.focusRow = item.ID
			}
		},
		OnTab: func(backwards bool) {
			if backwards {
				l.titleField.Focus()
			} else {
				l.focusRow = item.ID
			}
		},
	}
	if l.preview != nil && l.preview.note.ID == item.ID {
		return l.preview
	}
	if a.noteEditOwner(item.ID) != nil {
		l.preview = a.newLibraryNoteEdit(item.ID, options)
		l.preview.passive = true
		l.preview.input.SetLocked(true)
		return l.preview
	}
	edit, err := a.BeginGlobalNoteEdit(item.ID, options)
	l.editorErr = err
	return edit
}

func (a *desktop) focusLibraryNoteBody() {
	l := &a.notesLibrary
	if index := l.rowIndex(l.selected); index >= 0 {
		if edit := a.startLibraryNote(l.entries[index]); edit != nil && !l.switching {
			a.useNoteEditor(edit, edit.input.Focus)
		}
	}
}

func (a *desktop) finishLibraryNote(end bool, done func(error)) {
	l := &a.notesLibrary
	if l.switching {
		done(errNoteEditPending)
		return
	}
	if a.notes.library == nil {
		done(nil)
		return
	}
	l.switching, l.saving = end, true
	edit := a.notes.library
	complete := func(err error) {
		l.switching, l.saving = false, false
		l.saveErr = err
		if end && err == nil {
			edit.passive = true
			edit.tools.linkEdit = nil
			edit.input.Reload(edit.note.Body)
			l.preview = edit
		}
		a.refreshNotePreview(edit)
		done(err)
	}
	if end {
		a.EndGlobalNoteEdit(complete)
	} else {
		a.CommitGlobalNoteEdit(complete)
	}
}

func (a *desktop) saveLibraryNote() {
	a.finishLibraryNote(false, func(error) {})
}

func (a *desktop) leaveNotesLibrary(action func()) {
	a.finishLibraryNote(true, func(err error) {
		if err != nil {
			return
		}
		a.notesLibrary.purgeID, a.notesLibrary.purgeOpen = "", false
		a.notesLibrary.titleID = ""
		action()
	})
}

func (a *desktop) afterWorkspaceNoteCommits(done func(error)) {
	a.finishLibraryNote(true, func(err error) {
		if err != nil {
			done(err)
			return
		}
		a.afterCanvasNoteCommits(done)
	})
}
