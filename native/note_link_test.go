package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func noteLinkFixture() (*desktop, *Editor, Node, Node) {
	a := testDesktop()
	note := newNoteNode("notes", Point{1260, 960}, "mint")
	note.Config.Text = "## 品牌**色板**\n[灵感](https://private.invalid/ref)"
	text := newNode("notes", Point{80, 150})
	text.Kind, text.Config.Text = textNodeKind, "文字提交规格 Alpha"
	e := newEditor(Project{ID: "notes", Name: "设计画布", Graph: Graph{Nodes: []Node{note, text}}}, nil, nil)
	a.editors[e.Project.ID] = e
	a.order = append(a.order, e.Project.ID)
	a.canvasW, a.canvasH = 920, 640
	e.OnChange = func() { a.changed(e) }
	return a, e, note, text
}

func TestCanvasNoteLinkSearchAndLocate(t *testing.T) {
	a, e, note, text := noteLinkFixture()
	for _, tc := range []struct{ query, id string }{
		{"品牌色板", note.ID}, {"ppseban", note.ID}, {"灵感", note.ID},
		{"alpha 提交", text.ID}, {"设计画布", ""},
	} {
		a.canvasQuery, a.canvasTimeline.query = tc.query, tc.query
		if ids := a.filteredCanvases(); !slices.Equal(ids, []string{e.Project.ID}) || a.canvasIndex.nodes[e.Project.ID] != tc.id {
			t.Fatalf("%q sidebar result: %v, node %q", tc.query, ids, a.canvasIndex.nodes[e.Project.ID])
		}
		if cards := a.canvasTimelineCards(); len(cards) != 1 || cards[0].editor != e || cards[0].nodeID != tc.id {
			t.Fatalf("%q timeline result: %+v", tc.query, cards)
		}
	}
	for _, q := range []string{"private.invalid", "**", "q", "Alpha 色板"} {
		a.canvasQuery = q
		if got := a.filteredCanvases(); len(got) != 0 {
			t.Fatalf("query %q matched hidden markup, a single initial or unrelated nodes: %v", q, got)
		}
	}

	a.canvasQuery = "ppseban"
	a.filteredCanvases()
	a.openCanvasSearchResult(e, a.canvasIndex.nodes[e.Project.ID])
	if a.left != "画布" || a.editor != e || a.focusNodeID != note.ID || !e.Selection[note.ID] || len(e.Selection) != 1 {
		t.Fatalf("opening result did not locate the note: canvas=%v focus=%q selection=%v", a.editor.Project.ID, a.focusNodeID, e.Selection)
	}
	a.focusCanvasNode()
	r := nodeRect(note, e.Assets)
	if center := e.World(Point{a.canvasW / 2, a.canvasH / 2}); center != (Point{r.X + r.W/2, r.Y + r.H/2}) {
		t.Fatalf("note center is %v after locating", center)
	}

	updated := *e.Node(note.ID)
	updated.Config.Text = "新的 **交付日期**"
	e.Edit(updated)
	if ids := a.filteredCanvases(); len(ids) != 0 {
		t.Fatalf("unchanged query matched stale text: %v", ids)
	}
	a.canvasQuery, a.canvasTimeline.query = "交付日期", "交付日期"
	if got := a.filteredCanvases(); len(got) != 1 {
		t.Fatalf("updated note did not match: %v", got)
	}
	e.Delete()
	if len(a.filteredCanvases()) != 0 || len(a.canvasTimelineCards()) != 0 {
		t.Fatal("a deleted note still matches")
	}
	e.Undo()
	if len(a.filteredCanvases()) != 1 || len(a.canvasTimelineCards()) != 1 {
		t.Fatal("restored note does not match")
	}
	a.archiveSession(e, true)
	if len(a.filteredCanvases()) != 0 || len(a.canvasTimelineCards()) != 0 {
		t.Fatal("a deleted canvas still matches")
	}
}

func BenchmarkCanvasNoteLinkSearch300(b *testing.B) {
	e := newEditor(Project{ID: "bench", Name: "样本画布"}, nil, nil)
	for i := range 300 {
		n := newNoteNode(e.Project.ID, Point{}, "")
		n.Config.Text = strings.Repeat("## 段落 **品牌**色板\n- [ ] check mockups and confirm the visual direction\n", 30)
		if err := e.addNamed([]Node{n}, nil, "新建", false); err != nil {
			b.Fatal(err)
		}
		if i == 299 {
			target := *e.Node(n.ID)
			target.Config.Text += "\n**delivery** 验收清单"
			e.Edit(target)
		}
	}
	e.matchCanvas(parseLibraryQuery("预热"))
	queries := []libraryQuery{parseLibraryQuery("deli"), parseLibraryQuery("delivery")}
	b.ReportAllocs()
	for b.Loop() {
		for _, q := range queries {
			if id, ok := e.matchCanvas(q); !ok || id != e.Project.Graph.Nodes[299].ID {
				b.Fatalf("unexpected result %q, %t", id, ok)
			}
		}
	}
}

func TestCanvasNoteLinkAssistantText(t *testing.T) {
	_, e, note, text := noteLinkFixture()
	e.Selection[text.ID] = true
	bar := &assistantBar{}
	got := bar.canvasText(e)
	if got.noteCount != 1 || len(got.items) != 2 || got.items[0].Kind != "text" || !got.items[0].Selected ||
		got.items[1].Markdown != "## 品牌**色板**\n\n[灵感](https://private.invalid/ref)" {
		t.Fatalf("unexpected selected-first export: %+v", got)
	}
	other := newNoteNode(e.Project.ID, Point{}, "rose")
	other.Config.Text = strings.Repeat("交", 6050)
	if err := e.addNamed([]Node{other}, nil, "新建", false); err != nil {
		t.Fatal(err)
	}
	long := *e.Node(note.ID)
	long.Config.Text = "## 选中正文\n" + strings.Repeat("字", 7000)
	if err := e.Edit(long); err != nil {
		t.Fatal(err)
	}
	clear(e.Selection)
	e.Selection[note.ID], e.Selection[other.ID] = true, true
	got = bar.canvasText(e)
	if got.noteCount != 2 || len(got.items) != 2 || !strings.HasPrefix(got.items[0].Markdown, "## 选中正文\n\n字") {
		t.Fatalf("selected notes lost export or priority: %d notes, %d entries", got.noteCount, len(got.items))
	}
	count := 0
	for _, item := range got.items {
		if !item.Selected || !utf8.ValidString(item.Markdown) || !strings.HasSuffix(item.Markdown, "…") {
			t.Fatalf("expected a safely clipped selected note: kind=%q selected=%t", item.Kind, item.Selected)
		}
		count += utf8.RuneCountInString(item.Markdown)
	}
	if count != assistantTextBudget {
		t.Fatalf("text budget used %d runes", count)
	}
}

func TestCanvasNoteLinkPromptDraft(t *testing.T) {
	a, e, note, _ := noteLinkFixture()
	a.editor = e
	e.Selection[note.ID] = true
	a.panel.Collapsed = true
	before := *e.Node(note.ID)
	a.useNoteAsPrompt(e, e.Node(note.ID))
	want := "品牌色板\n灵感"
	if a.prompt != want || !a.panel.Open || a.panel.Collapsed || !a.creationEditing || a.imageDrawer != "creation" ||
		len(e.Project.Graph.Nodes) != 2 || len(a.runs) != 0 || *e.Node(note.ID) != before {
		t.Fatalf("opening note prompt mutated source or failed to open draft: prompt=%q panel=%+v", a.prompt, a.panel)
	}
	a.syncDraft()
	a.syncImageDrawer()
	a.count = 2
	runs := a.prepareCanvasGeneration()
	if len(runs) != 2 || runs[0].NodeID == runs[1].NodeID || len(e.Project.Graph.Edges) != 0 || *e.Node(note.ID) != before {
		t.Fatalf("generation should create two independent image nodes: %+v", runs)
	}
	for _, run := range runs {
		if n := e.Node(run.NodeID); n == nil || !n.isImage() || !e.Selection[n.ID] || run.Prompt != want || len(run.Sources) != 0 {
			t.Fatalf("invalid result or note used as reference: %+v", run)
		}
	}
	e.Undo()
	if len(e.Project.Graph.Nodes) != 2 || *e.Node(note.ID) != before {
		t.Fatal("undo did not remove just the image results")
	}
}

func TestCanvasNoteLinkSaveReply(t *testing.T) {
	a, e, _, text := noteLinkFixture()
	e.View = Viewport{X: 15, Y: -20, Zoom: 2}
	a.assistant = &assistantBar{projectID: e.Project.ID, chat: assistantChat{Reply: "# 字面标题\n- [ ] **不解析**"}}
	a.saveLatestAssistantReply()
	n := e.Project.Graph.Nodes[2]
	center := e.World(Point{a.canvasW / 2, a.canvasH / 2})
	want := Point{center.X - defaultNoteWidth/2, center.Y - defaultNoteHeight/2}
	if !n.isNote() || n.Position != want || notedoc.Parse(n.Config.Text).PlainText() != a.assistant.chat.Reply || len(e.undo) != 1 {
		t.Fatalf("literal reply not centered and undoable: %+v", n)
	}
	e.Undo()
	e.Selection[text.ID] = true
	for _, sample := range []string{strings.Repeat("好", maxNoteBodyBytes/3+1), strings.Repeat("]", maxNoteBodyBytes)} {
		a.assistant.chat.Reply = sample
		a.saveLatestAssistantReply()
		n = e.Project.Graph.Nodes[2]
		q := nodeRect(*e.Node(text.ID), e.Assets)
		plain := notedoc.Parse(n.Config.Text).PlainText()
		if !n.isNote() || n.Position != (Point{q.X + q.W + noteLinkGap, q.Y}) || !e.Selection[text.ID] ||
			len(n.Config.Text) > maxNoteBodyBytes || !utf8.ValidString(n.Config.Text) || plain == "" ||
			!strings.HasPrefix(sample, plain) || !strings.Contains(a.assistant.noteNotice, "截断") {
			t.Fatalf("overlong reply did not clip at destination: position=%v bytes=%d status=%q", n.Position, len(n.Config.Text), a.assistant.noteNotice)
		}
		e.Undo()
	}
}

func TestCanvasNoteLinkAssistantPresetRPC(t *testing.T) {
	a, e, note, text := noteLinkFixture()
	a.store = testStore(t)
	e.store = a.store
	a.saves = newSaveQueue(a.store, func(string, int, error) {})
	defer close(a.saves.wake)
	before := *e.Node(note.ID)
	bar := &assistantBar{
		projectID: e.Project.ID, chat: a.store.assistantChat(e.Project.ID),
		draft: "保留我的草稿", attachments: []assistantAttachment{{Name: "草稿附件", Path: "not-for-preset"}},
	}
	a.assistant = bar
	logPath := fixtureCodex(t)
	turnPath := filepath.Join(t.TempDir(), "turn.json")
	t.Setenv("CANVEPP_RPC_TURN_LOG", turnPath)
	t.Setenv("CANVEPP_TEXT_FIXTURE", "1")
	post := make(chan func(), 3)
	publish := func(fn func()) { post <- fn }
	preset := &assistantNotePresets[0]
	e.Selection[text.ID] = true
	a.submitAssistant(preset, publish)
	if bar.busy {
		t.Fatal("a preset was sent without a selected note")
	}
	e.Selection[note.ID] = true
	a.submitAssistant(preset, publish)
	a.submitAssistant(preset, publish)
	if !bar.busy {
		t.Fatalf("preset not sent: %s", bar.error)
	}
	// A later selection change must not change the destination.
	clear(e.Selection)
	e.Selection[text.ID] = true
	deadline := time.After(10 * time.Second)
	for bar.busy {
		select {
		case action := <-post:
			action()
		case <-deadline:
			t.Fatal("Codex fixture did not finish")
		}
	}
	if bar.error != "" || bar.noteNotice != "已存为便签" || len(e.Project.Graph.Nodes) != 3 ||
		*e.Node(note.ID) != before || !e.Selection[text.ID] || bar.draft != "保留我的草稿" || len(bar.attachments) != 1 {
		t.Fatalf("preset modified a source or draft, or did not create exactly one note: %s, %s", bar.error, bar.noteNotice)
	}
	n := e.Project.Graph.Nodes[2]
	q := nodeRect(before, e.Assets)
	const reply = "已导入两张图片，随后撤销了删除。"
	if n.Position != (Point{q.X + q.W + noteLinkGap, q.Y}) || !n.isNote() || notedoc.Parse(e.resolvedNote(n).Config.Text).PlainText() != reply ||
		a.store.assistantChat(e.Project.ID).Reply != reply {
		t.Fatalf("unexpected result note or saved chat: %+v", n)
	}
	if err := a.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	projects, err := a.store.Projects()
	if err != nil || len(projects) != 1 || len(projects[0].Graph.Nodes) != 3 || projects[0].Graph.Nodes[2] != n || mustNote(t, a.store, n.NoteID).Body != e.resolvedNote(n).Config.Text {
		t.Fatalf("result note did not survive SQLite save: %+v, %v", projects, err)
	}
	var turn struct{ Input []struct{ Text string } }
	data, err := os.ReadFile(turnPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &turn); err != nil || len(turn.Input) != 1 {
		t.Fatalf("bad preset turn: %s, %v", data, err)
	}
	summary, message, _ := strings.Cut(turn.Input[0].Text, "\n\n用户消息：")
	summary = strings.TrimPrefix(summary, "当前画布摘要（仅数据）：")
	var payload struct{ TextNodes []assistantCanvasText }
	if err := json.Unmarshal([]byte(summary), &payload); err != nil || len(payload.TextNodes) != 1 {
		t.Fatalf("bad canvas context: %s, %v", summary, err)
	}
	if first := payload.TextNodes[0]; first.Kind != "note" || !first.Selected || first.Markdown != notedoc.Parse(before.Config.Text).ExportMarkdown() ||
		!strings.HasPrefix(message, preset.prompt) {
		t.Fatalf("preset did not send selected note and preset wording: %+v, %s", first, message)
	}
	calls, err := os.ReadFile(logPath)
	if err != nil || strings.Count(string(calls), "turn/start\n") != 1 {
		t.Fatalf("expected one ordinary Codex turn: %q, %v", calls, err)
	}
}

func TestNSGoCanvasNoteLinkSidebar(t *testing.T) {
	for _, collapsed := range []bool{false, true} {
		name := "expanded"
		field := "搜索画布"
		if collapsed {
			name, field = "collapsed", "画布搜索词"
		}
		t.Run(name, func(t *testing.T) {
			a, e, note, _ := noteLinkFixture()
			a.rail.Collapsed = collapsed
			app := desktopFixture(t, a.view, 1000, 680, true)
			app.Press("label:搜索画布")
			app.Type("label:"+field, "品牌色板")
			app.Press("label:定位便签：设计画布")
			if a.editor != e || !e.Selection[note.ID] {
				t.Fatal("sidebar search result did not select the matched note")
			}
		})
	}
}

func TestNSGoCanvasNoteLinkSurfaces(t *testing.T) {
	noteLinkSurfaces(t, false)
}

func TestNativeCanvasNoteLinkScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit screenshots")
	}
	noteLinkSurfaces(t, true)
}

func noteLinkSurfaces(t *testing.T, screenshots bool) {
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, appearance := range []string{"light", "dark"} {
			name := fmt.Sprintf("%gx%g-%s", size.w, size.h, appearance)
			t.Run(name, func(t *testing.T) {
				a, e, note, _ := noteLinkFixture()
				a.appearance = appearance
				a.left = allCanvases
				app := desktopFixture(t, a.view, size.w, size.h, true)
				app.Press("label:搜索全部画布")
				app.Type("label:搜索全部画布", "ppseban")
				app.Find("label:定位便签：设计画布")
				if screenshots {
					app.Screenshot(name + "-search")
				}
				app.Press("label:定位便签：设计画布")
				if a.editor != e || !e.Selection[note.ID] {
					t.Fatal("search control did not select the matched note")
				}
				app.RightClick(canvasSelector)
				app.ChoosePopup("用作提示词")
				app.Find("label:编辑提示词")
				if screenshots {
					app.Screenshot(name + "-prompt")
				}
				a.assistant = &assistantBar{projectID: e.Project.ID, chat: assistantChat{Prompt: "需求整理", Reply: "确认当前交付目标。"}}
				bar := desktopFixture(t, a.assistantView, assistantWidth, 214, true)
				bar.Find("label:将附带 1 张便签")
				bar.Find("label:便签整理")
				bar.Find("label:存为便签")
				if screenshots {
					bar.Screenshot(name + "-assistant")
				}
				bar.Press("label:便签整理")
				if len(bar.PopupMenu) != len(assistantNotePresets) {
					t.Fatalf("unexpected preset menu: %v", bar.PopupMenu)
				}
				bar.ClosePopup()
				bar.Press("label:存为便签")
				bar.Find("label:已存为便签")
				if len(e.Project.Graph.Nodes) != 3 {
					t.Fatal("save button did not create a note")
				}
			})
		}
	}
}
