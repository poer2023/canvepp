package main

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/notegraph"
)

const noteLibraryModeKey = "note_library_mode"

func (a *desktop) loadNoteLibraryMode() {
	l := &a.notesLibrary
	if l.modeLoaded {
		return
	}
	l.modeLoaded = true
	var value int
	if a.store.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", noteLibraryModeKey).Scan(&value) == nil &&
		value >= 0 && value < len(noteLibraryModeLabels) {
		l.mode = noteLibraryMode(value)
	}
}

func (a *desktop) changeNoteLibraryMode(mode noteLibraryMode) {
	if mode == a.notesLibrary.mode || int(mode) >= len(noteLibraryModeLabels) {
		return
	}
	a.leaveNotesLibrary(func() {
		a.saveNoteLibraryMode(mode)
	})
}

func (a *desktop) saveNoteLibraryMode(mode noteLibraryMode) bool {
	if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", noteLibraryModeKey, strconv.Itoa(int(mode))); err != nil {
		a.message("无法保存便签视图：" + err.Error())
		return false
	}
	a.notesLibrary.mode = mode
	return true
}

type noteLibraryDates struct {
	key     noteLibraryResultKey
	notes   []notegraph.Note
	entries []notegraph.CalendarEntry
}

func (l *notesLibrary) datedNotes() *noteLibraryDates {
	if l.dates.key != l.resultKey {
		l.dates.notes, l.dates.entries = buildLibraryDates(l.entries, time.Local)
		l.dates.key = l.resultKey
	}
	return &l.dates
}

func buildLibraryDates(items []NoteListEntry, loc *time.Location) ([]notegraph.Note, []notegraph.CalendarEntry) {
	notes := make([]notegraph.Note, 0, len(items))
	var entries []notegraph.CalendarEntry
	for _, item := range items {
		if item.DeletedAt != "" {
			continue
		}
		updated, _ := time.Parse(time.RFC3339Nano, item.UpdatedAt)
		created, _ := time.Parse(time.RFC3339Nano, item.CreatedAt)
		note := notegraph.Note{ID: item.ID, Title: item.Title, Color: item.Color, UpdatedAt: updated, Doc: notedoc.Parse(item.Body)}
		notes = append(notes, note)
		dated := notegraph.ExtractDateEntries(note)
		entries = append(entries, dated...)
		title := note.DisplayTitle()
		if title == "" {
			title = item.DisplayName()
		}
		last := ""
		for _, when := range []time.Time{created, updated} {
			if when.IsZero() {
				continue
			}
			key := notegraph.DateKey(when.In(loc))
			if key == last || slices.ContainsFunc(dated, func(entry notegraph.CalendarEntry) bool { return entry.DateKey == key }) {
				continue
			}
			last = key
			entries = append(entries, notegraph.CalendarEntry{
				ID: item.ID + "/metadata/" + key, NoteID: item.ID, NoteTitle: title, Color: item.Color, DateKey: key, Label: title,
			})
		}
	}
	slices.SortStableFunc(entries, func(a, b notegraph.CalendarEntry) int {
		return cmp.Or(cmp.Compare(a.DateKey, b.DateKey), cmp.Compare(a.NoteTitle, b.NoteTitle), cmp.Compare(a.LineNumber, b.LineNumber))
	})
	return notes, entries
}
