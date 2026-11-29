package main

import (
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"math"
	"testing"
	"time"
)

func TestWorkspaceSkinControl(t *testing.T) {
	a := testDesktop()
	app := desktopFixture(t, a.settingsView, 1000, 680, true)
	const picker = "label:工作面皮肤"
	app.Press(picker)
	app.Key("down")
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	if len(app.Query("id:canvepp-shader-fill")) < 2 {
		t.Fatal("keyboard selection should update the workspace and picker previews")
	}
}

func TestSkinPreferencesPersistAndRecover(t *testing.T) {
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.loadSkinPreferences(); got != defaultSkinPreferences || got.Workspace != "" || got.Note != "" {
		t.Fatalf("new library preferences = %+v", got)
	}
	a := &desktop{store: store}
	want := skinPreferences{Workspace: "caustics", Note: "paper", Strength: skinStrong}
	if err := a.saveSkinPreferences(want); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a.store = store
	a.skinPreferences = store.loadSkinPreferences()
	if a.skinPreferences != want || a.DefaultNoteSkin() != "paper" || a.SkinMotionEnabled() || a.SkinIntensity() != 1 {
		t.Fatalf("reopened preferences = %+v", a.skinPreferences)
	}
	for _, tc := range []struct {
		raw  string
		want skinPreferences
	}{
		{`{"workspace":"unknown","note":"dots","strength":40}`, skinPreferences{Note: "dots", Strength: skinMedium, Motion: true}},
		{`{"workspace":"dots","motion":`, defaultSkinPreferences},
	} {
		if _, err := store.DB.Exec("UPDATE native_meta SET value=? WHERE key=?", tc.raw, skinPreferencesKey); err != nil {
			t.Fatal(err)
		}
		if got := store.loadSkinPreferences(); got != tc.want {
			t.Errorf("preferences from %q = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.saveSkinPreferences(defaultSkinPreferences); err == nil || a.skinPreferences != want {
		t.Fatalf("failed write changed live preferences: %+v, err=%v", a.skinPreferences, err)
	}
}

func TestCanvasSkinGridPreservesTransparentPaperAndDots(t *testing.T) {
	ink := ui.Hex("#a4b4c4")
	tile := canvasGridTile(canvasGridTileKey{step: 32, scale: 2, ink: ink})
	if paper, dot := tile.ColorAt(10, 10), tile.ColorAt(4, 4); paper.A != 0 || dot.A == 0 ||
		math.Abs(float64(dot.R)-float64(ink.R)) > 3 || math.Abs(float64(dot.B)-float64(ink.B)) > 3 {
		t.Fatalf("transparent grid lost its paper or ink: paper=%+v dot=%+v", paper, dot)
	}
}

func TestWorkspaceSkinAcrossPages(t *testing.T) {
	for _, page := range []string{"画布", allCanvases, allPictures, allNotes, "回收站"} {
		t.Run(page, func(t *testing.T) {
			a := testDesktop()
			a.store = openSkinTestStore(t)
			a.left = page
			a.skinPreferences = skinPreferences{Workspace: "paper", Strength: skinMedium}
			app := desktopFixture(t, a.view, 1000, 680, true)
			if b := app.Find("id:canvepp-shader-fill").Bounds(); b.Size.Width < 500 || b.Size.Height < 500 {
				t.Fatalf("shader does not fill the work surface: %v", b)
			}
		})
	}
}

func openSkinTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestWorkspaceSkinKeepsNoteRowsSolid(t *testing.T) {
	a := testDesktop()
	a.store = openSkinTestStore(t)
	a.left, a.appearance = allNotes, "light"
	a.skinPreferences = skinPreferences{Workspace: "aurora", Strength: skinStrong}
	for _, title := range []string{"第一张便签", "第二张便签"} {
		if _, err := a.store.CreateNote(NoteContent{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	app := desktopFixture(t, a.view, 1000, 680, true)
	unselected := 0
	for _, title := range []string{"第一张便签", "第二张便签"} {
		row := app.Find("label:" + title)
		if !row.Props.Selected {
			unselected++
			if row.Style.Background != core.RGB(0xffffff) {
				t.Errorf("skin shows through list row %q, background=%v", title, row.Style.Background)
			}
		}
	}
	if unselected != 1 {
		t.Fatalf("expected one unselected row, got %d", unselected)
	}
}
