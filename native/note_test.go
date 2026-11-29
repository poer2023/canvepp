package main

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestNoteCommandsUndoRedo(t *testing.T) {
	e := newEditor(Project{ID: "notes"}, nil, nil)
	n := newNoteNode(e.Project.ID, Point{24, 42}, "")
	if !n.isNote() || n.NoteColor != "butter" || n.NoteSize != (Point{240, 200}) ||
		nodeRect(n, nil) != (Rect{24, 42, 240, 200}) {
		t.Fatalf("new note: %+v", n)
	}
	assertNote := func(want *Node) {
		t.Helper()
		got := e.Node(n.ID)
		if want == nil {
			if got != nil {
				t.Fatalf("note still exists: %+v", got)
			}
			return
		}
		if got == nil || got.Name != want.Name || got.NoteColor != want.NoteColor ||
			got.NoteSize != want.NoteSize || got.Config.Text != want.Config.Text {
			t.Fatalf("note = %+v, want %+v", got, want)
		}
	}
	assertCommand := func(prior, next *Node) {
		t.Helper()
		assertNote(next)
		e.Undo()
		assertNote(prior)
		e.Redo()
		assertNote(next)
	}

	if err := e.Add([]Node{n}, nil); err != nil {
		t.Fatal(err)
	}
	assertCommand(nil, &n)

	edited := n
	edited.Config.Text = "  - [x] 木漏れ日\n\n**正文**\n"
	edited.Name = "木漏れ日"
	if err := e.Edit(edited); err != nil {
		t.Fatal(err)
	}
	assertCommand(&n, &edited)

	colored := edited
	colored.NoteColor = "rose"
	if err := e.Edit(colored); err != nil {
		t.Fatal(err)
	}
	assertCommand(&edited, &colored)

	resized := colored
	resized.NoteSize = Point{320, 180}
	if err := e.Edit(resized); err != nil {
		t.Fatal(err)
	}
	assertCommand(&colored, &resized)
	if got := nodeRect(*e.Node(n.ID), nil); got != (Rect{24, 42, 320, 180}) {
		t.Fatalf("resized note rect = %+v", got)
	}

	e.Selection[n.ID] = true
	e.Delete()
	assertCommand(&resized, nil)
	trashID := e.Trash[len(e.Trash)-1].ID
	if err := e.Restore(trashID); err != nil {
		t.Fatal(err)
	}
	assertCommand(nil, &resized)
}

func TestNoteCopyAcrossCanvases(t *testing.T) {
	source := newEditor(Project{ID: "note-source"}, nil, nil)
	target := newEditor(Project{ID: "note-target"}, nil, nil)
	n := newNoteNode(source.Project.ID, Point{30, 90}, "mint")
	n.NoteSize = Point{410, 245}
	n.Config.Text = "  ### 图层\n\n- [ ] `一`\n  1. **二**"
	if err := source.Add([]Node{n}, nil); err != nil {
		t.Fatal(err)
	}
	a := &desktop{editor: target, editors: map[string]*Editor{source.Project.ID: source, target.Project.ID: target}}
	if !a.pasteCards(encode(source.Copy())) {
		t.Fatal("note clipboard payload was not recognized")
	}
	pasted := target.Selected()
	if len(pasted) != 1 {
		t.Fatalf("pasted nodes = %+v", pasted)
	}
	m := pasted[0]
	if m.ID == n.ID || m.ProjectID != target.Project.ID || !m.isNote() || m.Name != "图层" ||
		m.NoteColor != n.NoteColor || m.NoteSize != n.NoteSize || m.Config.Text != n.Config.Text ||
		m.Position != a.center() {
		t.Fatalf("pasted note = %+v, source = %+v", m, n)
	}
	target.Undo()
	if target.Node(m.ID) != nil {
		t.Fatal("pasted note was not undone")
	}
	target.Redo()
	if got := target.Node(m.ID); got == nil || *got != m {
		t.Fatalf("redone paste = %+v, want %+v", got, m)
	}
}

func TestNoteBodyLimitAndName(t *testing.T) {
	for body, want := range map[string]string{
		"\n  # 标题\r\n第二行":       "标题",
		"   ## 标题":              "标题",
		"### 标题":                "标题",
		"  - 项目":                "项目",
		"  1. 项目":               "项目",
		"  - [ ] 任务":            "任务",
		"  - [x] 任务":            "任务",
		"#字面文字":                 "#字面文字",
		"- [ ] ":                "未命名便签",
		strings.Repeat("界", 43): strings.Repeat("界", 42) + "…",
	} {
		if got := noteName(body); got != want {
			t.Errorf("noteName(%q) = %q, want %q", body, got, want)
		}
	}
	e := newEditor(Project{ID: "notes"}, nil, nil)
	n := newNoteNode(e.Project.ID, Point{}, "unknown")
	atLimit := strings.Repeat("界", (maxNoteBodyBytes-1)/3) + "a"
	if len(atLimit) != maxNoteBodyBytes || n.NoteColor != "butter" {
		t.Fatal("invalid max-length fixture or fallback color")
	}
	n.Config.Text = atLimit
	if err := e.Add([]Node{n}, nil); err != nil {
		t.Fatal(err)
	}
	for _, rejected := range []string{atLimit + "a", "\xff"} {
		n.Config.Text = rejected
		if err := e.Edit(n); err == nil || e.Node(n.ID).Config.Text != atLimit || len(e.undo) != 1 {
			t.Fatal("invalid body modified the canvas or undo history")
		}
	}
	s := testStore(t)
	if _, err := s.SaveNoteDraft(e.Project.ID, n.ID, atLimit+"a"); err == nil {
		t.Fatal("draft accepted an oversized body")
	}
	n.Config.Text = atLimit + "a"
	if err := s.Save(Project{ID: e.Project.ID, Graph: Graph{Nodes: []Node{n}}}, nil); err == nil {
		t.Fatal("direct save accepted an oversized body")
	}
}

func TestNotesShareCanvasCapacity(t *testing.T) {
	p := Project{ID: "mixed"}
	for range canvasNodeLimit - 1 {
		n := newNode(p.ID, Point{})
		n.Kind = "generate"
		p.Graph.Nodes = append(p.Graph.Nodes, n)
	}
	e := newEditor(p, nil, nil)
	n := newNoteNode(p.ID, Point{}, "graphite")
	if err := e.Add([]Node{n}, nil); err != nil {
		t.Fatal(err)
	}
	two := newNoteNode(p.ID, Point{}, "rose")
	if err := e.Add([]Node{two}, nil); !errors.Is(err, errNoteCanvasFull) {
		t.Fatalf("adding the 501st card: %v", err)
	}
	if err := e.Paste(e.Copy(), Point{}); err == nil {
		t.Fatal("paste exceeded canvas capacity")
	}
	if len(e.Project.Graph.Nodes) != canvasNodeLimit || len(e.undo) != 1 || !e.Selection[n.ID] {
		t.Fatal("rejected insertion changed the canvas")
	}
}

func TestNotePaletteContrast(t *testing.T) {
	luminance := func(hex string) float64 {
		t.Helper()
		v, err := strconv.ParseUint(hex[1:], 16, 24)
		if err != nil {
			t.Fatal(err)
		}
		linear := func(shift uint) float64 {
			s := float64((v>>shift)&255) / 255
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return .2126*linear(16) + .7152*linear(8) + .0722*linear(0)
	}
	legacy := map[string]string{
		"butter": "#fff2a8", "rose": "#ffd7df", "mint": "#d9f7dd", "sky": "#d8ecff",
		"lavender": "#e7ddff", "sand": "#f0e4c8", "graphite": "#31343a",
	}
	if len(noteColors) != len(legacy) {
		t.Fatalf("palette has %d colors, want %d", len(noteColors), len(legacy))
	}
	for _, swatch := range noteColors {
		if swatch.Light != legacy[swatch.Name] {
			t.Errorf("legacy %s background = %s", swatch.Name, swatch.Light)
		}
		delete(legacy, swatch.Name)
		for _, dark := range []bool{false, true} {
			bg, text := notePalette(swatch.Name, dark)
			a, b := luminance(bg), luminance(text)
			ratio := (max(a, b) + .05) / (min(a, b) + .05)
			if ratio < 4.5 {
				t.Errorf("%s dark=%v contrast %.2f < 4.5", swatch.Name, dark, ratio)
			}
		}
	}
}
