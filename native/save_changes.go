package main

import "sync"

type canvasSavePosition struct {
	trash, events, noteDrafts int
}

// The editor appends changes on the UI thread. The save worker retires only
// the prefix covered by a committed canvas snapshot.
type canvasSaveChanges struct {
	mu         sync.Mutex
	saved      canvasSavePosition
	trash      []Trash
	events     []Operation
	noteDrafts []NoteDraft
}

type saveSnapshot struct {
	Project Project
	changes *canvasSaveChanges
	through canvasSavePosition
}

func (e *Editor) saveSnapshot(p Project) saveSnapshot {
	c := &e.saveChanges
	c.mu.Lock()
	defer c.mu.Unlock()
	return saveSnapshot{p, c, canvasSavePosition{
		trash:      c.saved.trash + len(c.trash),
		events:     c.saved.events + len(c.events),
		noteDrafts: c.saved.noteDrafts + len(c.noteDrafts),
	}}
}

// Snapshots for an editor are saved serially by the queue, or directly during
// startup before the queue is attached.
func (s saveSnapshot) save(store *Store) error {
	c := s.changes
	c.mu.Lock()
	trashCount := s.through.trash - c.saved.trash
	eventCount := s.through.events - c.saved.events
	draftCount := s.through.noteDrafts - c.saved.noteDrafts
	// Appending on the UI thread cannot change elements in this prefix.
	trash, events := c.trash[:trashCount], c.events[:eventCount]
	drafts := c.noteDrafts[:draftCount]
	c.mu.Unlock()

	if err := store.saveWithOperations(s.Project, trash, events, drafts); err != nil {
		return err
	}

	c.mu.Lock()
	c.trash = dropSaved(c.trash, trashCount)
	c.events = dropSaved(c.events, eventCount)
	c.noteDrafts = dropSaved(c.noteDrafts, draftCount)
	c.saved = s.through
	c.mu.Unlock()
	return nil
}

func dropSaved[T any](pending []T, count int) []T {
	clear(pending[:count])
	pending = pending[count:]
	if len(pending) == 0 {
		return nil
	}
	return pending
}
