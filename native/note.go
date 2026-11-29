package main

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultNoteWidth  = 240
	defaultNoteHeight = 200
	maxNoteBodyBytes  = 64 << 10
)

var (
	errNoteCanvasFull = errors.New("画布项目数量超过限制")
	errNoteMissing    = errors.New("便签已不存在")
)

type noteColor struct {
	Name, Light, Dark string
}

var noteColors = [...]noteColor{
	{"butter", "#fff2a8", "#454029"},
	{"rose", "#ffd7df", "#48363c"},
	{"mint", "#d9f7dd", "#334238"},
	{"sky", "#d8ecff", "#33404c"},
	{"lavender", "#e7ddff", "#40384c"},
	{"sand", "#f0e4c8", "#463e33"},
	{"graphite", "#31343a", "#36383e"},
}

func noteSwatch(name string) noteColor {
	for _, color := range noteColors {
		if color.Name == name {
			return color
		}
	}
	return noteColors[0]
}

func notePalette(name string, dark bool) (background, text string) {
	color := noteSwatch(name)
	if dark {
		return color.Dark, "#f4f4f4"
	}
	if color.Name == "graphite" {
		return color.Light, "#f4f4f4"
	}
	return color.Light, "#202020"
}

func newNoteNode(project string, at Point, color string) Node {
	n := newNode(project, at)
	n.Kind, n.Name = noteNodeKind, noteName("")
	n.NoteColor = noteSwatch(color).Name
	n.NoteSize = Point{defaultNoteWidth, defaultNoteHeight}
	return n
}

func validateNoteBody(body string) error {
	if len(body) > maxNoteBodyBytes {
		return errors.New("便签正文不能超过 64 KiB")
	}
	if !utf8.ValidString(body) {
		return errors.New("便签正文不是有效的 UTF-8")
	}
	return nil
}

func noteName(body string) string {
	line, _, _ := strings.Cut(strings.TrimLeftFunc(body, unicode.IsSpace), "\n")
	line = strings.TrimSpace(line)
	for _, marker := range [...]string{"- [ ]", "- [x]", "###", "##", "#", "-", "1."} {
		if rest, found := strings.CutPrefix(line, marker+" "); found {
			line = rest
			break
		}
		if line == marker {
			line = ""
			break
		}
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return "未命名便签"
	}
	runes := 0
	for i := range line {
		if runes == 42 {
			return line[:i] + "…"
		}
		runes++
	}
	return line
}

func (n *Node) setNoteBody(body string) error {
	if err := validateNoteBody(body); err != nil {
		return err
	}
	n.Config.Text, n.Name = body, noteName(body)
	return nil
}

// CommitNoteDraft takes the last persisted draft and the current node (or a new
// note). The save queue deletes that draft only once the canvas commits.
func (e *Editor) CommitNoteDraft(n Node, draft NoteDraft) error {
	old := e.Node(n.ID)
	if !n.isNote() || (old != nil && !old.isNote()) || e.Purged[n.ID] ||
		e.Project.DeletedAt != "" || n.ID != draft.NodeID ||
		e.Project.ID != draft.ProjectID || n.ProjectID != draft.ProjectID || draft.UpdatedAt == "" {
		return errNoteMissing
	}
	if old == nil {
		if slices.ContainsFunc(e.Trash, func(t Trash) bool { return t.Node.ID == n.ID }) {
			return errNoteMissing
		}
		if len(e.Project.Graph.Nodes) >= canvasNodeLimit {
			return errNoteCanvasFull
		}
	}
	if err := n.setNoteBody(draft.Body); err != nil {
		return err
	}
	c := &e.saveChanges
	c.mu.Lock()
	c.noteDrafts = append(c.noteDrafts, draft)
	c.mu.Unlock()

	if old == nil {
		return e.Add([]Node{n}, nil)
	}
	revision := e.Project.Revision
	if err := e.Edit(n); err != nil {
		return err
	}
	if e.Project.Revision == revision {
		// An unchanged body can still have a draft waiting to be retired.
		e.dirty = true
		if e.OnChange != nil {
			e.OnChange()
		}
	}
	return nil
}
