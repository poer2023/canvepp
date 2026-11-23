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
	// macOS may deliver multiple moves against the same rendered header.
	header := ui.Rect{X: 915, Y: 67, W: 230, H: 44}
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 30, Y: 20}, header)
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerMove, X: 10, Y: 25}, header)
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerMove, X: -10, Y: 30}, header)
	if a.panel.X != 560 || a.panel.Y != 70 {
		t.Fatal("coalesced events accumulated stale deltas", a.panel)
	}
	// Once layout catches up, local coordinates change but the global point does not.
	header.X -= 40
	header.Y += 10
	a.panelInput(ui.InputEvent{Kind: ui.InputPointerMove, X: 30, Y: 20}, header)
	if a.panel.X != 560 || a.panel.Y != 70 {
		t.Fatal("layout catch-up moved panel again", a.panel)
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
