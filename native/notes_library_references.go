package main

import (
	"strings"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/notegraph"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
)

func libraryTagQuery(query string) string {
	query = strings.TrimSpace(query)
	if !strings.HasPrefix(query, "#") {
		return ""
	}
	tag := ""
	notegraph.VisitRelationSpans(query, func(span notegraph.RelationSpan) {
		if span.Kind == notegraph.RelationTag && span.Start == 0 && span.End == len(query) {
			tag = "tag:" + notegraph.NormalizeRelationTarget(span.Label)
		}
	})
	return tag
}

func resolveLibraryWiki(items []NoteListEntry, title string) NoteListEntry {
	key := notegraph.NormalizeRelationTarget(title)
	for _, item := range items {
		if item.DeletedAt != "" {
			continue
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			note := notegraph.Note{Doc: notedoc.Parse(item.Body)}
			title = note.DisplayTitle()
		}
		if notegraph.NormalizeRelationTarget(title) == key {
			return item
		}
	}
	return NoteListEntry{}
}

// All three hosts reach this entry point through their usual link handler.
func (a *desktop) openNoteReference(link string, report func(error)) bool {
	kind, label, ok := noteview.ParseReferenceDestination(link)
	if !ok {
		return false
	}
	a.afterWorkspaceNoteCommits(func(err error) {
		if err != nil {
			report(err)
			return
		}
		if kind == noteview.ReferenceTag {
			a.showNoteReferenceResult(NoteListEntry{}, label)
			return
		}
		a.followLibraryWiki(label, false, report)
	})
	return true
}

func (a *desktop) followLibraryWiki(title string, create bool, report func(error)) {
	items, err := a.store.ListNotes("", false)
	if err != nil {
		report(err)
		return
	}
	if item := resolveLibraryWiki(items, title); item.ID != "" {
		a.showNoteReferenceResult(item, "")
		return
	}
	if create {
		a.showNoteReferenceResult(NoteListEntry{}, "")
		a.insertLibraryNote(NoteContent{Title: title, Color: a.notes.color})
		return
	}
	a.showNoteReferenceResult(NoteListEntry{}, "")
	a.pushNoticeAction("找不到便签「"+title+"」", "plus", "新建同名便签", func() {
		a.afterWorkspaceNoteCommits(func(err error) {
			if err != nil {
				report(err)
				return
			}
			a.followLibraryWiki(title, true, report)
		})
	})
}

func (a *desktop) showNoteReferenceResult(item NoteListEntry, query string) {
	l := &a.notesLibrary
	a.loadNoteLibraryMode()
	a.openWorkspace(allNotes)
	l.filter, l.query, l.selected = int(noteLibraryAll), query, item.ID
	l.focusRow, l.editorErr, l.saveErr = "", nil, nil
	a.refreshNotesLibrary()
	if l.mode == noteLibraryList {
		if i := l.rowIndex(item.ID); i >= 0 {
			l.list[l.filter].ScrollTo(i, ui.Center)
		} else {
			l.list[l.filter].ScrollTo(0, ui.Start)
		}
	}
	if item.ID != "" && l.mode == noteLibraryCalendar {
		if updated, err := time.Parse(time.RFC3339Nano, item.UpdatedAt); err == nil {
			l.calendar.goTo(updated.Local())
		}
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
		a.win.Invalidate()
	}
}
