package main

import (
	"strings"

	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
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
		l.titleID, l.imageNoteID, l.editorErr, l.saveErr = "", "", nil, nil
		if focusBody {
			a.focusLibraryNoteBody()
		}
	})
}

func (a *desktop) startLibraryNote(item NoteListEntry) *noteEditSession {
	l := &a.notesLibrary
	if a.notes.library != nil || l.switching || item.DeletedAt != "" || item.Pinned {
		return a.notes.library
	}
	edit, err := a.BeginGlobalNoteEdit(item.ID, noteview.EditorOptions{
		OnCommit: func(reason noteview.CommitReason) {
			a.saveLibraryNote()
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
	})
	l.editorErr = err
	return edit
}

func (a *desktop) focusLibraryNoteBody() {
	l := &a.notesLibrary
	if index := l.rowIndex(l.selected); index >= 0 {
		if edit := a.startLibraryNote(l.entries[index]); edit != nil && !l.switching {
			edit.input.Focus()
		}
	}
}

// End saves the two fields before navigation. Keep the editor mounted and
// retain its draft if either write fails.
func (a *desktop) finishLibraryNote(end bool, done func(error)) {
	l := &a.notesLibrary
	if l.switching {
		return
	}
	if l.saving {
		l.saveAgain = true
		if end {
			l.next = done
		}
		return
	}
	if a.notes.library == nil {
		done(nil)
		return
	}
	l.switching, l.saving = end, true
	edit := a.notes.library
	id, rawTitle := edit.note.ID, l.title
	title := strings.TrimSpace(rawTitle)
	complete := func(err error) {
		l.switching, l.saving = false, false
		l.saveErr = err
		if a.win != nil {
			a.win.Invalidate()
		}
		next, again := l.next, l.saveAgain
		l.next, l.saveAgain = nil, false
		done(err)
		if next != nil {
			if err != nil {
				next(err)
			} else {
				a.finishLibraryNote(true, next)
			}
		} else if err == nil && again && !end {
			a.saveLibraryNote()
		}
	}
	a.CommitGlobalNoteEdit(func(err error) {
		if err == nil && l.titleID == id {
			if title != strings.TrimSpace(l.savedTitle) {
				current := edit.note
				content := current.Content()
				content.Title = title
				_, err = a.UpdateGlobalNote(id, current.Revision, content)
			}
			if err == nil {
				l.savedTitle = title
				if l.title == rawTitle {
					l.title = title
				}
			}
		}
		if err == nil && end {
			a.EndGlobalNoteEdit(complete)
			return
		}
		complete(err)
	})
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

func (a *desktop) noteLibraryImageResolver(id string) *noteview.ImageResolver {
	l := &a.notesLibrary
	if l.imageNoteID != id {
		l.imageNoteID = id
		images := make(map[string]noteview.ImageContent)
		l.imageResolver = func(src string) noteview.ImageContent {
			if content, ok := images[src]; ok {
				return content
			}
			images[src] = noteview.ImageContent{}
			load := func() noteview.ImageContent {
				data, err := a.store.ReadNoteAsset(id, src)
				if err != nil {
					return noteview.ImageContent{}
				}
				bitmap, err := ui.DecodeBitmap(data)
				if err != nil {
					return noteview.ImageContent{}
				}
				w, h := bitmap.Size()
				return noteview.ImageContent{Bitmap: bitmap, Width: w, Height: h}
			}
			if a.win == nil {
				images[src] = load()
				return images[src]
			}
			go func() {
				content := load()
				a.publish(func() { images[src] = content })
			}()
			return noteview.ImageContent{}
		}
	}
	return &l.imageResolver
}
