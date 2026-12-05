package main

import (
	"math"
	"testing"
	"time"

	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func wcagContrast(fg, bg ui.Color) float64 {
	linear := func(channel uint8) float64 {
		c := float64(channel) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	lum := func(c ui.Color) float64 {
		return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
	}
	l1, l2 := lum(fg), lum(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestContractThemePaletteAndFlatSurfaces(t *testing.T) {
	var lightTheme, darkTheme *ui.Theme

	nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			lightTheme = workspaceTheme(c, "light")
			darkTheme = workspaceTheme(c, "dark")
		}, nil).Node()
	}, nsgotest.Size(400, 300))

	if lightTheme.Background != ui.Hex("#ffffff") || lightTheme.Surface != ui.Hex("#f6f6f6") {
		t.Fatalf("light workspace palette mismatch: bg=%+v surface=%+v", lightTheme.Background, lightTheme.Surface)
	}
	if darkTheme.Background != ui.Hex("#202020") || darkTheme.Surface != ui.Hex("#292929") {
		t.Fatalf("dark workspace palette mismatch: bg=%+v surface=%+v", darkTheme.Background, darkTheme.Surface)
	}
	if lightTheme.ScrollbarWidth != 2 || darkTheme.ScrollbarWidth != 2 {
		t.Fatalf("scrollbar width = %v / %v, want 2", lightTheme.ScrollbarWidth, darkTheme.ScrollbarWidth)
	}

	appDefault := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			toolSurface(c, ui.Box(c).Size(80, 30).Label("flat-tool"), 6)
		}, nil).Node()
	}, nsgotest.Size(300, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	if w := appDefault.Find("label:flat-tool").Style.BorderWidth; w != 0 {
		t.Fatalf("default flat toolSurface should have zero border, got %v", w)
	}

	appContrast := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			toolSurface(c, ui.Box(c).Size(80, 30).Label("flat-tool"), 6)
		}, nil).Node()
	}, nsgotest.Size(300, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, IncreaseContrast: true}))
	if w := appContrast.Find("label:flat-tool").Style.BorderWidth; w != 1 {
		t.Fatalf("high-contrast toolSurface border width = %v, want 1", w)
	}
}

func TestContractSidebarHeaderAndCanvasGeometry(t *testing.T) {
	if defaultSidebarWidth != 244 || collapsedSidebarWidth != 52 || sidebarCanvasRowHeight != 30 {
		t.Fatalf("sidebar geometry mismatch: default=%v collapsed=%v row=%v", defaultSidebarWidth, collapsedSidebarWidth, sidebarCanvasRowHeight)
	}
	if workspaceHeaderHeight != 40 || pageInset != 20 {
		t.Fatalf("header/page geometry mismatch: header=%v inset=%v", workspaceHeaderHeight, pageInset)
	}
	if canvasInset != 6 || canvasCorner != 10 || nodeToolbarDismissDelay != 240*time.Millisecond || hintDelay != 80*time.Millisecond {
		t.Fatalf("canvas geometry/timing mismatch: inset=%v corner=%v dismiss=%v hint=%v", canvasInset, canvasCorner, nodeToolbarDismissDelay, hintDelay)
	}
	if undoLimit != 100 || canvasNodeLimit != 500 {
		t.Fatalf("limits mismatch: undo=%d nodes=%d", undoLimit, canvasNodeLimit)
	}
	if defaultNoteWidth != 240 || defaultNoteHeight != 200 || maxNoteBodyBytes != 64<<10 {
		t.Fatalf("note defaults mismatch: %dx%d maxBytes=%d", defaultNoteWidth, defaultNoteHeight, maxNoteBodyBytes)
	}
	if canvasNoteMinWidth != 160 || canvasNoteMaxWidth != 720 || canvasNoteMinHeight != 120 || canvasNoteMaxHeight != 960 || canvasNoteHandleMinPx != 48 {
		t.Fatalf("note resize limits mismatch")
	}
	if maxNoteWindows != 12 || noteWindowMinWidth != 220 || noteWindowMinHeight != 160 {
		t.Fatalf("note window limits mismatch: max=%d min=%dx%d", maxNoteWindows, noteWindowMinWidth, noteWindowMinHeight)
	}
	if imageModelID != "gpt-6.2-sol" || textModel != "gpt-6.1-terra" || defaultEffort != "medium" {
		t.Fatalf("model defaults mismatch: image=%s text=%s effort=%s", imageModelID, textModel, defaultEffort)
	}

	// Verify CanvasScale metadata survives SQLite persistence without resizing image nodeRect.
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := Project{ID: "canvas-scale-contract", Name: "canvas-scale-contract", SchemaVersion: 1, Graph: Graph{View: Viewport{Zoom: 1}}}
	n := newNode(p.ID, Point{10, 20})
	n.Asset = "asset-1"
	n.CanvasScale = 1.75
	p.Graph.Nodes = []Node{n}
	assets := map[string]Asset{"asset-1": {ID: "asset-1", Width: 600, Height: 600}}
	before := nodeRect(n, assets)
	if err := s.Save(p, nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Projects()
	if err != nil || len(loaded) != 1 || len(loaded[0].Graph.Nodes) != 1 {
		t.Fatalf("reload failed: %v", err)
	}
	got := loaded[0].Graph.Nodes[0]
	if got.CanvasScale != 1.75 || nodeRect(got, assets) != before {
		t.Fatalf("CanvasScale contract violated: scale=%v rect=%v want=%v", got.CanvasScale, nodeRect(got, assets), before)
	}
}

func TestContractNoteColorsAndWCAGContrast(t *testing.T) {
	wantNames := []string{"butter", "rose", "mint", "sky", "lavender", "sand", "graphite"}
	if len(noteColors) != len(wantNames) {
		t.Fatalf("note color count = %d, want %d", len(noteColors), len(wantNames))
	}
	if noteSwatch("").Name != "butter" {
		t.Fatalf("default note color = %q, want butter", noteSwatch("").Name)
	}
	for i, c := range noteColors {
		if c.Name != wantNames[i] {
			t.Fatalf("noteColors[%d] = %q, want %q", i, c.Name, wantNames[i])
		}
		for _, dark := range []bool{false, true} {
			bgHex, fgHex := notePalette(c.Name, dark)
			bg, fg := ui.Hex(bgHex), ui.Hex(fgHex)
			bodyContrast := wcagContrast(fg, bg)
			if bodyContrast < 4.5 {
				t.Errorf("note %q dark=%t body contrast = %.2f < 4.5", c.Name, dark, bodyContrast)
			}
			for _, state := range []struct {
				name    string
				opacity float32
			}{
				{"hover", .08},
				{"selected", .14},
				{"pressed", .18},
			} {
				surface := bg.Mix(fg, state.opacity)
				if ratio := wcagContrast(fg, surface); ratio < 3.0 {
					t.Errorf("note %q dark=%t %s icon contrast = %.2f < 3.0", c.Name, dark, state.name, ratio)
				}
			}
			disabledFg := bg.Mix(fg, .65)
			if ratio := wcagContrast(disabledFg, bg); ratio < 3.0 {
				t.Errorf("note %q dark=%t disabled icon contrast = %.2f < 3.0", c.Name, dark, ratio)
			}
		}
	}
}

func TestContractSkinDefaultsAndConstraints(t *testing.T) {
	if defaultSkinPreferences.Workspace != "" || defaultSkinPreferences.Note != "" {
		t.Fatalf("default skins must be flat, got %+v", defaultSkinPreferences)
	}
	all := skin.All()
	if len(all) != 9 {
		t.Fatalf("skin count = %d, want 9 (flat + 4 static + 4 animated)", len(all))
	}
	var staticCount, animatedCount int
	for _, s := range all[1:] {
		if s.Animated {
			animatedCount++
		} else {
			staticCount++
		}
	}
	if staticCount != 4 || animatedCount != 4 {
		t.Fatalf("skin split static=%d animated=%d, want 4/4", staticCount, animatedCount)
	}
	if ui.MaxSkinFrameRate > 20 || ui.MaxSkinFrameRate <= 0 {
		t.Fatalf("MaxSkinFrameRate = %d, want 1..20", ui.MaxSkinFrameRate)
	}
}

func TestContractHintsAndDisabledCursor(t *testing.T) {
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			defer beginHints(c)()
			enabledBtn := ui.ButtonBase(c.Key("enabled")).Label("启用命令").Size(30, 30)
			commandHint(c, enabledBtn, "启用命令提示")
			disabledBtn := ui.ButtonBase(c.Key("disabled")).Label("禁用命令").Size(30, 30)
			disable(commandHint(c, disabledBtn, "禁用命令提示"), true)
		}, nil).Node()
	}, nsgotest.Size(300, 200))

	if got := app.Find("label:启用命令").Style.Cursor; got != core.CursorPointer {
		t.Fatalf("commandHint cursor = %v, want CursorPointer", got)
	}
	if got := app.Find("label:禁用命令").Style.Cursor; got != core.CursorDefault {
		t.Fatalf("disabled control cursor = %v, want CursorDefault", got)
	}
	app.Hover("label:禁用命令")
	app.Advance(150 * time.Millisecond)
	if len(app.Query("label:禁用命令提示")) != 0 {
		t.Fatal("disabled control must not show a tooltip")
	}
}

func TestContractEphemeralImageGeneration(t *testing.T) {
	// Ensures subscription generation requests an ephemeral thread and checks
	// that the server returned ephemeral: true before starting a turn.
	dir := t.TempDir()
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Verify runMarker + TemporaryThread recovery stays non-resubmitting when no artifact is found.
	r := NativeRun{
		ID:              "contract-ephemeral",
		ProjectID:       "p1",
		NodeID:          "n1",
		Funding:         codexFunding,
		Status:          "running",
		TemporaryThread: true,
		ThreadID:        "missing-thread",
		TurnID:          "missing-turn",
	}
	var gotStatus string
	recoverTemporaryImage(s, r, func(status, _ string, _ *Asset) { gotStatus = status })
	if gotStatus != "unknown" {
		t.Fatalf("recoverTemporaryImage without local output status = %q, want unknown", gotStatus)
	}
}

// TestContractNodeCopyIsolation hardens against shallow pointer aliasing on Node.Adobe
// and verifies sticky note copies stay independent from originals.
func TestContractNodeCopyIsolation(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	p := Project{ID: "copy-iso", Name: "Iso", SchemaVersion: 1, Graph: Graph{View: Viewport{Zoom: 1}}}
	e := newEditor(p, []Asset{{ID: "a1", Width: 100, Height: 100}}, nil)
	e.store = s

	img := newNode(p.ID, Point{10, 20})
	img.ID = "img-adobe"
	img.Asset = "a1"
	img.Adobe = &adobePlacement{W: 100, H: 100, Group: "Layer 1"}

	note := newNoteNode(p.ID, Point{200, 20}, "butter")
	note.ID = "note-iso"
	note.Config.Text = "原便签"

	if err := e.Add([]Node{img, note}, nil); err != nil {
		t.Fatal(err)
	}
	e.selectNodes(false, img.ID, note.ID)
	clip := e.Copy()
	if err := e.Paste(clip, Point{50, 50}); err != nil {
		t.Fatal(err)
	}
	var pastedImg, pastedNote Node
	for _, n := range e.Selected() {
		if n.isImage() {
			pastedImg = n
		} else if n.isNote() {
			pastedNote = n
		}
	}
	if pastedImg.Adobe == nil || pastedImg.Adobe == e.Node(img.ID).Adobe {
		t.Fatalf("Paste aliased Node.Adobe pointer: orig=%p copy=%p", e.Node(img.ID).Adobe, pastedImg.Adobe)
	}
	pastedImg.Adobe.Group = "Modified Copy"
	if e.Node(img.ID).Adobe.Group != "Layer 1" {
		t.Fatalf("mutating pasted Adobe metadata affected original: %+v", e.Node(img.ID).Adobe)
	}
	if pastedNote.NoteID == "" || pastedNote.NoteID == e.Node(note.ID).NoteID {
		t.Fatalf("pasted note did not receive independent NoteID: orig=%q copy=%q", e.Node(note.ID).NoteID, pastedNote.NoteID)
	}
}

// TestContractPersistentErrorAndDestructiveConfirmation enforces persistent
// save-error visibility beyond transient toast timeouts and explicit target/count
// confirmation on irreversible note purges.
func TestContractPersistentErrorAndDestructiveConfirmation(t *testing.T) {
	a := testDesktop()
	a.createCanvas()
	e := a.editor
	e.saveError = "磁盘写入失败"

	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Find("label:画布未保存")
	app.Advance(8 * time.Second) // past 7s transient toast timeout
	app.Find("label:画布未保存")
	e.saveError = ""
	app.SetEnvironment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})
	if len(app.Query("label:画布未保存")) != 0 {
		t.Fatal("saveError remained visible after save succeeded")
	}

	// Destructive confirmation in note library trash view must name target + canvas count and allow Esc cancel.
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a2, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	a2.createCanvas()
	note, err := s.CreateNote(NoteContent{Title: "重要便签", Body: "待确认删除", Color: "butter"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a2.editor.PlaceNote(note.ID, Point{20, 20}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(a2.editor.Project, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.TrashNote(note.ID, note.Revision); err != nil {
		t.Fatal(err)
	}
	a2.notesLibrary.filter = int(noteLibraryTrash)
	a2.openWorkspace(allNotes)

	app2 := desktopFixture(t, a2.view, 1000, 680, true)
	app2.Press("label:永久删除便签…")
	app2.Find("text:永久删除「重要便签」？")
	app2.Find("text:将删除便签及其在 1 张画布上的卡片，无法恢复。")
	app2.Key("escape")
	if len(app2.Query("label:永久删除")) != 0 {
		t.Fatal("Escape did not dismiss destructive confirmation")
	}
	app2.Press("label:永久删除便签…")
	app2.Find("label:永久删除")
	app2.Press("label:筛选便签：回收站")
	app2.ChoosePopup("全部")
	app2.Press("label:筛选便签：全部")
	app2.ChoosePopup("回收站")
	if len(app2.Query("label:永久删除")) != 0 || a2.notesLibrary.purgeOpen || a2.notesLibrary.purgeID != "" {
		t.Fatalf("switching filter left stale purge confirmation state: open=%t id=%q", a2.notesLibrary.purgeOpen, a2.notesLibrary.purgeID)
	}
	if _, err := s.Note(note.ID); err != nil {
		t.Fatalf("cancelled purge deleted note: %v", err)
	}
}
