package main

import (
	ui "canvepp/native/internal/nsview"
	"testing"
)

func TestPanelDragCoalescedNativeEventsDoNotOvershoot(t *testing.T) {
	a := testDesktop()
	a.canvasW, a.canvasH = 1130, 888
	a.panel = panelPlacement{X: 600, Y: 60, Open: true, Placed: true}
	a.editor.Selection["0"] = true
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerDown, PageX: 945, PageY: 87})
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerMove, PageX: 925, PageY: 92})
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerMove, PageX: 905, PageY: 97})
	if a.panel.X != 560 || a.panel.Y != 70 {
		t.Fatal("coalesced events accumulated stale deltas", a.panel)
	}
	// A release may land past the last reported move.
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerUp, PageX: 895, PageY: 105})
	if a.panel.X != 550 || a.panel.Y != 78 || a.panelDragging {
		t.Fatal("release did not settle at the pointer position", a.panel)
	}
}

func TestPanelPersistenceDoesNotWriteProjects(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q := newSaveQueue(s, func(_ string, _ int, err error) {
		if err != nil {
			t.Error(err)
		}
	})
	defer close(q.wake)
	p := panelPlacement{X: 180, Y: 90, DockY: "bottom", Open: true, Placed: true}
	for i := 0; i < 20; i++ {
		p.X = float32(i + 180)
		q.PutUI(p)
	}
	if err = q.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := s.loadPanel(); got != p {
		t.Fatal("persisted wrong position", got, p)
	}
	var count int
	if err = s.DB.QueryRow("SELECT COUNT(*) FROM projects").Scan(&count); err != nil || count != 0 {
		t.Fatal("layout mutated project data", count, err)
	}
}
