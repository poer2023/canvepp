package main

import (
	"database/sql"
	"slices"
	"sync"
)

type canvasSavePosition struct {
	trash, events int
}

// The editor appends changes on the UI thread. The save worker retires only
// the prefix covered by a committed canvas snapshot.
type canvasSaveChanges struct {
	mu     sync.Mutex
	saved  canvasSavePosition
	trash  []Trash
	events []Operation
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
		trash:  c.saved.trash + len(c.trash),
		events: c.saved.events + len(c.events),
	}}
}

// Snapshots for an editor are saved serially by the queue, or directly during
// startup before the queue is attached.
func (s saveSnapshot) save(store *Store) error {
	return s.saveWith(store, nil, nil)
}

func (s saveSnapshot) saveWith(store *Store, addedEvents []Operation, extra func(*sql.Tx) error) error {
	c := s.changes
	c.mu.Lock()
	trashCount := s.through.trash - c.saved.trash
	eventCount := s.through.events - c.saved.events
	// Appending on the UI thread cannot change elements in this prefix.
	trash, events := c.trash[:trashCount], c.events[:eventCount]
	c.mu.Unlock()

	if len(addedEvents) > 0 {
		events = append(slices.Clone(events), addedEvents...)
	}
	if err := store.saveCanvas(s.Project, trash, events, extra); err != nil {
		return err
	}

	c.mu.Lock()
	c.trash = dropSaved(c.trash, trashCount)
	c.events = dropSaved(c.events, eventCount)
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
