package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

type lostResponseBackend struct {
	companion.Backend
	saved companion.Receipt
	wrote []string
}

func (b *lostResponseBackend) Receipt(_ context.Context, id string) (companion.Receipt, error) {
	if b.saved.CommandID == id {
		return b.saved, nil
	}
	return companion.Receipt{}, &companion.Problem{Status: 404}
}

func (b *lostResponseBackend) Execute(_ context.Context, cmd companion.Command) (companion.Receipt, error) {
	b.wrote = append(b.wrote, cmd.ID)
	b.saved = companion.Receipt{CommandID: cmd.ID, Status: "accepted", RunIDs: []string{"saved-run"}}
	return companion.Receipt{}, errors.New("link lost after committing")
}

func TestReceiptRecoversOriginalCommandAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	state, err := readLocalState(path)
	if err != nil {
		t.Fatal(err)
	}
	host := state.host("host")
	record := commandRecord{
		Pairing: "original-pairing",
		Command: companion.Command{ID: "b9a2cf40-7879-4d30-8109-62d87661407b", ProjectID: "board", Kind: "generate", Prompt: "保留瓶身"},
	}
	host.Commands = append(host.Commands, record)
	if err := writeLocalState(path, state); err != nil {
		t.Fatal(err)
	}

	backend := &lostResponseBackend{}
	if first := advanceCommand(t.Context(), backend, record, record.Pairing); first.err == nil || first.receipt != nil {
		t.Fatalf("lost result must stay pending: %+v", first)
	}
	restored, err := readLocalState(path)
	if err != nil {
		t.Fatal(err)
	}
	pending := restored.host("host").Commands[0]
	if pending.Command.ID != record.Command.ID || !pending.pending() {
		t.Fatalf("lost the pending command: %+v", pending)
	}
	result := advanceCommand(t.Context(), backend, pending, record.Pairing)
	if result.receipt == nil || result.receipt.RunIDs[0] != "saved-run" || !slices.Equal(backend.wrote, []string{record.Command.ID}) {
		t.Fatalf("recovery replayed or lost the command: %+v, writes %v", result, backend.wrote)
	}

	unknownBackend := &lostResponseBackend{}
	if old := advanceCommand(t.Context(), unknownBackend, pending, "different-pairing"); old.wait == "" || len(unknownBackend.wrote) != 0 {
		t.Fatalf("a new pairing may query an old command, but replayed it: %+v", old)
	}
}

func TestPhoneWorkspace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	project := companion.Project{ID: "studio", Name: "光与食物"}
	refA := companion.Reference{NodeID: "a", AssetVersionID: "version-a"}
	refB := companion.Reference{NodeID: "b", AssetVersionID: "version-b"}
	var appState *phone
	var session *boardSession
	environment := core.Environment{OS: core.OSIOS, SafeArea: core.Edges{Top: 44, Bottom: 20}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		appState = newPhone(cx, path)
		appState.hostFor(companion.Credentials{Fingerprint: "fixture", Token: "fixture"})
		appState.connection.Set(online)
		appState.setProjects([]companion.Project{project, {ID: "another", Name: "另一张画布"}})
		session = appState.session(project.ID)
		board := &companion.Board{
			Project: project,
			Nodes: []companion.Node{
				{ID: "a", Kind: "image", Name: "产品图", AssetVersionID: "version-a", Width: 140, Height: 100, TargetWidth: 1024, TargetHeight: 1024},
				{ID: "b", Kind: "image", Name: "色彩参考", AssetVersionID: "version-b", X: 160, Y: 80, Width: 110, Height: 110, TargetWidth: 1536, TargetHeight: 1024},
				{ID: "note", Kind: "note", Name: "布光", Text: "让侧光保持柔和", X: 15, Y: 155, Width: 125, Height: 95},
			},
			Edges:    []companion.Edge{{Source: "a", Target: "b"}},
			Defaults: companion.Params{Width: 1024, Height: 1024, Count: 1},
		}
		session.board.Set(board)
		session.draft.Set(newDraft(board.Defaults))
		return appState.interfaceView()
	}, nsgotest.Size(320, 700), nsgotest.Environment(environment))

	app.Press("id:project-studio")
	for _, id := range []string{"microphone", "edit-draft", "generate", "project-back", "canvas-menu", "open-params"} {
		size := app.Find("id:" + id).Frame.Size
		if size.Width < 44 || size.Height < 44 {
			t.Errorf("%s hit target is %v", id, size)
		}
	}
	canvas := app.Find("id:spatial-canvas").Frame
	if canvas.Size.Height < 350 {
		t.Fatalf("the canvas is not the main surface: %v", canvas)
	}

	tapImage := func(id string) {
		t.Helper()
		n := app.Find("id:node-" + id).Node.Bounds
		p := core.Point{X: n.Origin.X + n.Size.Width/2, Y: n.Origin.Y + n.Size.Height/2}
		app.Touch("id:canvas-touch-area", p).Lift()
	}
	node := app.Find("id:node-a").Node.Bounds
	hold := app.Touch("id:canvas-touch-area", core.Point{
		X: node.Origin.X + node.Size.Width/2, Y: node.Origin.Y + node.Size.Height/2,
	})
	app.Advance(200 * time.Millisecond)
	if appState.holdingNode.GetUntracked() != "a" {
		t.Fatal("the canvas did not identify the held image immediately")
	}
	hold.Lift()
	if appState.holdingNode.GetUntracked() != "" {
		t.Fatal("lifting before recording did not clear the hold indicator")
	}
	tapImage("b")
	if d := session.draft.GetUntracked(); d.Width != "1536" || d.Height != "1024" {
		t.Fatalf("locally selected node used stale defaults: %+v", d)
	}
	tapImage("a")
	app.Press("id:canvas-menu")
	app.Press("id:canvas-multi")
	tapImage("b")
	if got := session.selection.GetUntracked(); !slices.Equal(got, []companion.Reference{refA, refB}) {
		t.Fatalf("ordered touch selection = %v", got)
	}
	app.Find("id:reference-a")
	app.Find("id:reference-b")
	app.Press("id:node-note")
	app.Find(`text:"让侧光保持柔和"`)
	app.Press("id:close-node-preview")
	if len(app.Query("id:close-node-preview")) != 0 {
		t.Fatal("the note preview did not close")
	}

	initial := session.view.GetUntracked()
	first := app.Touch("id:canvas-touch-area", core.Point{X: 80, Y: 90})
	second := app.Touch("id:canvas-touch-area", core.Point{X: 170, Y: 90})
	second.Move(core.Point{X: 225, Y: 90})
	second.Lift()
	first.Lift()
	if session.view.GetUntracked().Zoom <= initial.Zoom || !slices.Equal(session.selection.GetUntracked(), []companion.Reference{refA, refB}) {
		t.Fatalf("pinch zoom or selection failed: %v, %v", session.view.GetUntracked(), session.selection.GetUntracked())
	}

	app.Press("id:edit-draft")
	app.Type("id:draft-prompt", "保留瓶身")
	saved, err := readLocalState(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.host(identity("fixture")).Drafts[project.ID].Prompt; got != "保留瓶身" {
		t.Fatalf("saved prompt = %q", got)
	}
	app.Press("id:toggle-custom-px")
	light := app.Find("id:generate").Style.Background
	if light != core.RGB(0x141413) {
		t.Fatalf("light generation CTA = %v", light)
	}
	app.Screenshot("iphone-companion-workspace-light")
	environment.Dark = true
	app.SetEnvironment(environment)
	if dark := app.Find("id:generate").Style.Background; dark != core.RGB(0xF5F5F2) {
		t.Fatal("the workspace did not respond to dark mode")
	}
	app.Screenshot("iphone-companion-workspace-dark")

	app.Post(func() {
		session.multi.Set(false)
		appState.chooseNode(session, "b")
	})
	app.Settle()
	if got := app.Find("id:draft-width").Text; got != "1536" || app.Find("id:draft-prompt").Text != "保留瓶身" {
		t.Fatalf("prompt-only draft did not inherit selected pixels: width %q", got)
	}
	app.Post(func() {
		appState.replaceReferences(session)
		appState.chooseNode(session, "a")
	})
	app.Settle()
	if got := app.Find("id:draft-width").Text; got != "1536" {
		t.Fatalf("changing selection modified the frozen target: width %q", got)
	}
	app.Post(func() { appState.replaceReferences(session) })
	app.Settle()
	if got := app.Find("id:draft-width").Text; got != "1024" {
		t.Fatalf("retargeted draft did not take the new default: width %q", got)
	}
	app.Clear("id:draft-width")
	app.Type("id:draft-width", "960")
	app.Post(func() {
		appState.chooseNode(session, "b")
		appState.replaceReferences(session)
	})
	app.Settle()
	if got := app.Find("id:draft-width").Text; got != "960" {
		t.Fatalf("selection replaced an explicitly entered width: %q", got)
	}
}

func TestFinalSpeechKeepsFrozenVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	a := companion.Reference{NodeID: "a", AssetVersionID: "first"}
	b := companion.Reference{NodeID: "b", AssetVersionID: "second"}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := newPhone(cx, path)
		p.hostFor(companion.Credentials{Fingerprint: "fixture", Token: "fixture"})
		p.connection.Set(online)
		s := p.session("canvas")
		s.board.Set(&companion.Board{
			Project: companion.Project{ID: "canvas"},
			Nodes:   []companion.Node{{ID: "a", AssetVersionID: "first"}, {ID: "b", AssetVersionID: "second"}},
		})
		capture := &speechCapture{
			board: s, target: selectionTarget{References: []companion.Reference{a}},
			base: voicecmd.Draft{Prompt: "雾蓝色背景", Params: companion.Params{Width: 1024, Height: 1024, Count: 1}},
		}
		return core.View{Children: []core.Node{button(cx, "finish", static("测试"), nil, true, field, nil, nil, func() {
			p.capture = capture
			p.voiceAppend.Set(true)
			s.selection.Set([]companion.Reference{b})
			p.speechText(capture, "保留瓶身。横版三比二，宽一千五百三十六，生成两张", false)
			if len(p.host.Commands) != 0 {
				t.Error("partial transcript queued a generation")
			}
			p.speechText(capture, "保留瓶身。横版三比二，宽一千五百三十六，生成两张", true)
		})}}
	})
	app.Press("id:finish")
	saved, err := readLocalState(path)
	if err != nil {
		t.Fatal(err)
	}
	commands := saved.host(identity("fixture")).Commands
	if len(commands) != 1 {
		t.Fatalf("wanted one explicit final command, got %v", commands)
	}
	got := commands[0].Command
	if !slices.Equal(got.References, []companion.Reference{a}) || got.Params.Width != 1536 || got.Params.Height != 1024 || got.Params.Count != 2 || got.Prompt != "雾蓝色背景，保留瓶身" {
		t.Fatalf("final command = %+v", got)
	}
}

func TestResolutionTiersPreserveAspect(t *testing.T) {
	for _, tc := range []struct {
		w, h         int
		tier         string
		api          bool
		wantW, wantH int
	}{
		{1024, 1024, "4K", false, 4096, 4096},
		{4096, 4096, "1K", false, 1024, 1024},
		{1024, 1024, "2K", false, 2048, 2048},
		{1536, 1024, "2K", false, 2048, 1365},
		{1024, 1536, "2K", true, 1360, 2048},
		{2048, 1360, "4K", true, 4096, 2736},
		{1920, 1080, "2K", true, 2048, 1152},
		{1080, 1920, "2K", false, 1152, 2048},
		{1800, 720, "2K", false, 2048, 819},
	} {
		d := newDraft(companion.Params{Width: tc.w, Height: tc.h, Count: 2})
		applyResolutionTier(&d, tc.tier, tc.api)
		if got := d.params(); got.Width != tc.wantW || got.Height != tc.wantH || got.Count != 2 || d.AutoPixels {
			t.Errorf("%d×%d at %s (API %t) = %+v, want %d×%d", tc.w, tc.h, tc.tier, tc.api, got, tc.wantW, tc.wantH)
		}
	}
}
