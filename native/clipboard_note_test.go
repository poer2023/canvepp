package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"canvepp/native/internal/notedoc"
)

type canvasPasteFixture struct {
	cards    []byte
	text     string
	files    []string
	imageErr error
	reads    []string
}

func (c *canvasPasteFixture) ReadCards() []byte {
	c.reads = append(c.reads, "cards")
	return c.cards
}

func (c *canvasPasteFixture) ReadText(done func(string)) {
	c.reads = append(c.reads, "text")
	done(c.text)
}

func (c *canvasPasteFixture) ReadFiles(done func([]string)) {
	c.reads = append(c.reads, "files")
	done(c.files)
}

func (c *canvasPasteFixture) ReadImage(done func([]byte, error)) {
	c.reads = append(c.reads, "image")
	done(nil, c.imageErr)
}

func TestCanvasNoteClipboardCardExportsMarkdown(t *testing.T) {
	n := newNoteNode("p", Point{}, "rose")
	n.Config.Text = "# 标题\n**正文**\n- [x] 任务"
	clip := Clipboard{Format: "CANVEPP_NATIVE_V1", ProjectID: n.ProjectID, Nodes: []Node{n}}
	item := clipboardCardItem(clip)
	if want := "# 标题\n\n**正文**\n\n- [x] 任务"; item.Text != want {
		t.Fatalf("system clipboard text = %q, want %q", item.Text, want)
	}
	var restored Clipboard
	if err := json.Unmarshal(item.Graph, &restored); err != nil || !reflect.DeepEqual(clip, restored) {
		t.Fatalf("internal clipboard graph did not retain the original node: %v, %+v", err, restored)
	}
	text := newNode("p", Point{})
	text.Kind, text.Config.Text = "text", "原样复制文字\n**"
	if got := clipboardCardItem(Clipboard{Nodes: []Node{text}}).Text; got != text.Config.Text {
		t.Fatalf("plain canvas text changed when copied: %q", got)
	}
	if got := clipboardCardItem(Clipboard{Nodes: []Node{text, n}}).Text; !strings.HasPrefix(got, cardPrefix) {
		t.Fatalf("multiple nodes did not use the card payload: %q", got)
	}
}

func TestCanvasNoteClipboardPasteLiteralAtViewportCenter(t *testing.T) {
	e := newEditor(Project{ID: "p"}, nil, nil)
	e.View = Viewport{X: -300, Y: 45, Zoom: 1.25}
	a := &desktop{editor: e, canvasW: 900, canvasH: 640}
	a.notes.color = "mint"
	text := " # 字面标题\r\n\r\n**字面星号**\r\n\r\n- [x] 字面清单  \n"
	clipboard := &canvasPasteFixture{text: text}
	a.pasteFromClipboard(clipboard)
	if want := []string{"cards", "text", "files", "image"}; !reflect.DeepEqual(clipboard.reads, want) {
		t.Fatalf("clipboard reads = %v, want %v", clipboard.reads, want)
	}
	if len(e.Project.Graph.Nodes) != 1 || len(e.undo) != 1 {
		t.Fatalf("paste created %d cards and %d undo steps", len(e.Project.Graph.Nodes), len(e.undo))
	}
	n := e.resolvedNote(e.Project.Graph.Nodes[0])
	if !n.isNote() || !e.Selection[n.ID] || n.NoteColor != "mint" || a.notes.active != nil {
		t.Fatalf("pasted note was not selected and ready to view: %+v", n)
	}
	r := nodeRect(n, e.Assets)
	center := Point{r.X + r.W/2, r.Y + r.H/2}
	if want := e.World(Point{450, 320}); center != want {
		t.Fatalf("pasted note center = %v, want %v", center, want)
	}
	doc := notedoc.Parse(n.Config.Text)
	if want := notedoc.FromPlainText(text).Normalize(); !reflect.DeepEqual(doc, want) {
		t.Fatalf("paste changed external text: %q", n.Config.Text)
	}
	e.Undo()
	if e.Node(n.ID) != nil {
		t.Fatal("one undo did not remove the pasted note")
	}
	e.Redo()
	if e.Node(n.ID) == nil {
		t.Fatal("one redo did not restore the pasted note")
	}
}

func TestCanvasNoteClipboardKeepsCardFileAndImagePrecedence(t *testing.T) {
	e := newEditor(Project{ID: "p"}, nil, nil)
	a := &desktop{editor: e}
	n := newNoteNode(e.Project.ID, Point{}, "rose")
	n.Config.Text = "# 富文本"
	clip := Clipboard{Format: "CANVEPP_NATIVE_V1", ProjectID: n.ProjectID, Nodes: []Node{n}}
	for _, tc := range []struct {
		name  string
		clip  canvasPasteFixture
		reads []string
	}{
		{"native graph", canvasPasteFixture{cards: encode(clip), text: "纯文本"}, []string{"cards"}},
		{"legacy graph", canvasPasteFixture{text: cardPrefix + string(encode(clip))}, []string{"cards", "text"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.pasteFromClipboard(&tc.clip)
			if len(e.Project.Graph.Nodes) != 1 || e.Project.Graph.Nodes[0].Config.Text != n.Config.Text || !reflect.DeepEqual(tc.clip.reads, tc.reads) {
				t.Fatal("rich card graph did not take precedence over plain text")
			}
			e.Undo()
		})
	}
	clipboard := &canvasPasteFixture{text: "纯文本", files: []string{t.TempDir() + "/missing.png"}}
	a.pasteFromClipboard(clipboard)
	if len(e.Project.Graph.Nodes) != 0 || !reflect.DeepEqual(clipboard.reads, []string{"cards", "text", "files"}) {
		t.Fatal("file clipboard fell through to image or plain text")
	}
	clipboard = &canvasPasteFixture{text: "纯文本", imageErr: errors.New("image decode failed")}
	a.pasteFromClipboard(clipboard)
	if len(e.Project.Graph.Nodes) != 0 || a.notices[len(a.notices)-1].text != "无法读取剪贴板图片" {
		t.Fatal("failed image read lost its diagnostic or pasted plain text")
	}
}

func TestCanvasNoteClipboardPasteSizeLimit(t *testing.T) {
	for _, test := range []struct {
		name string
		text string
		ok   bool
	}{
		{"at limit", strings.Repeat("x", maxNoteBodyBytes), true},
		{"external text too large", strings.Repeat("x", maxNoteBodyBytes+1), false},
		{"escaped body too large", "# " + strings.Repeat("x", maxNoteBodyBytes-2), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := newEditor(Project{ID: "p"}, nil, nil)
			a := &desktop{editor: e}
			a.pasteTextAsNote(test.text)
			if test.ok {
				if len(e.undo) != 1 || e.Project.Graph.Nodes[0].Config.Text != test.text {
					t.Fatal("paste rejected or changed the maximum supported body")
				}
			} else if len(e.undo) != 0 || len(e.Project.Graph.Nodes) != 0 || len(a.notices) != 1 || !strings.Contains(a.notices[0].text, "64 KiB") {
				t.Fatal("oversized paste changed the graph or did not show the size limit")
			}
		})
	}
}
