package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCompanionVisualTour(t *testing.T) {
	for _, viewport := range []struct{ w, h core.Points }{{390, 844}, {320, 700}} {
		size := fmt.Sprintf("%dx%d", int(viewport.w), int(viewport.h))
		t.Run(size, func(t *testing.T) {
			testVisualTour(t, viewport.w, viewport.h, size)
		})
	}
}

func testVisualTour(t *testing.T, width, height core.Points, size string) {
	const (
		studioID    = "studio"
		commandID   = "9d430ad4-accd-4695-afb5-d5808ce05274"
		pendingID   = "52bba777-00c3-42d0-8901-041d616e8cef"
		runID       = "2784c3d8-ff62-479e-a161-125a62cbd194"
		draftPrompt = "让背景保留雾蓝，只柔化侧光"
		spoken      = "保留瓶身把画幅改成3比2宽1536来2张"
	)
	ref := companion.Reference{NodeID: "reference", AssetVersionID: "palette-v1"}
	project := companion.Project{ID: studioID, Name: "雾蓝产品摄影", Current: true, NodeCount: 4}
	params := companion.Params{Width: 1536, Height: 1024, Count: 2}
	board := &companion.Board{
		Project: project, Defaults: companion.Params{Width: 1024, Height: 1024, Count: 1, Quality: "high"},
		QualitySelectable: false,
		Nodes: []companion.Node{
			{ID: ref.NodeID, Kind: "image", Name: "雾蓝色阶", AssetVersionID: ref.AssetVersionID, Width: 135, Height: 145},
			{ID: "butter", Kind: "note", Name: "布光", Text: "保留右侧的柔和高光。", NoteColor: "butter", X: 156, Y: 12, Width: 116, Height: 96},
			{ID: "mint", Kind: "note", Name: "构图", Text: "给产品周围留白。", NoteColor: "mint", X: 16, Y: 165, Width: 112, Height: 88},
			{ID: "generating", Kind: "image", Name: "雾蓝变体", X: 156, Y: 134, Width: 116, Height: 114, TargetWidth: 1536, TargetHeight: 1024},
		},
		Edges:     []companion.Edge{{Source: ref.NodeID, Target: "butter"}, {Source: ref.NodeID, Target: "generating"}},
		Selection: companion.Selection{ProjectID: studioID, References: []companion.Reference{ref}},
		Runs: []companion.Run{
			{ID: runID, NodeID: "generating", Status: "running"},
			{ID: "50aa9709-2f67-4fcb-acc7-34793fb284ac", NodeID: ref.NodeID, Status: "succeeded"},
		},
	}
	im := image.NewRGBA(image.Rect(0, 0, 160, 96))
	for i, c := range []color.RGBA{{40, 69, 80, 255}, {87, 121, 135, 255}, {141, 171, 179, 255}, {214, 226, 220, 255}} {
		draw.Draw(im, image.Rect(i*40, 0, (i+1)*40, 96), image.NewUniform(c), image.Point{}, draw.Src)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, im); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	var p *phone
	var s *boardSession
	var before draft
	environment := core.Environment{OS: core.OSIOS, SafeArea: core.Edges{Top: 44, Bottom: 20}, ScanCode: true}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p = newPhone(cx, path)
		p.ready.Set(true)
		return p.interfaceView()
	}, nsgotest.Size(width, height), nsgotest.Environment(environment))

	shots := func(screen string) {
		if nsgotest.Target() != "macos" {
			return
		}
		prefix := size + "/"
		app.Screenshot(prefix + "iphone-redesign-" + screen + "-light")
		environment.Dark = true
		app.SetEnvironment(environment)
		app.Screenshot(prefix + "iphone-redesign-" + screen + "-dark")
		environment.Dark = false
		app.SetEnvironment(environment)
	}
	checkTargets := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			v := app.Find("id:" + id)
			f := v.Frame
			x, y := f.Origin.X, f.Origin.Y
			for parent := v.Parent; parent != nil; parent = parent.Parent {
				x += parent.Frame.Origin.X - parent.Offset.X
				y += parent.Frame.Origin.Y - parent.Offset.Y
			}
			if f.Size.Width < 44 || f.Size.Height < 44 || x < 0 || y < 0 || x+f.Size.Width > width+.5 || y+f.Size.Height > height+.5 {
				t.Errorf("%s hit target is %v at %v,%v in %s", id, f.Size, x, y, size)
			}
		}
	}
	app.Find("id:connection-page")
	checkTargets("scan-invite", "paste-invite", "toggle-manual-pair")
	if len(app.Query("id:invite-link")) != 0 {
		t.Fatal("invite field visible before disclosure")
	}
	expectFill := func(id string, color uint32) {
		t.Helper()
		if got := app.Find("id:" + id).Style.Background; got != core.RGB(color) {
			t.Errorf("%s background = %v, want #%06x", id, got, color)
		}
	}
	expectFill("scan-invite", 0x141413)
	shots("pairing")
	app.Press("id:toggle-manual-pair")
	checkTargets("invite-link", "confirm-pair")
	app.Press("id:toggle-manual-pair")
	app.WaitForGone("id:invite-link", time.Second)
	if nsgotest.Target() == "" {
		app.Clipboard = "canvepp://pair?fixture"
		app.Press("id:paste-invite")
		if got := app.Find("id:invite-link").Text; got != app.Clipboard {
			t.Fatalf("paste produced %q", got)
		}
		app.Press("id:toggle-manual-pair")
	}

	const failure = "电脑端连接服务不可用（503），请重启电脑端或重新开启连接。"
	app.Post(func() {
		p.hostFor(companion.Credentials{Fingerprint: "tour", Token: "tour", Addresses: []string{"https://studio.example:48371"}})
		p.setup.Set(true)
		p.connection.Set(offline)
		p.lastLinkError.Set(linkError(&companion.Problem{Status: 503}))
	})
	app.WaitFor("text:"+failure, time.Second)
	checkTargets("reconnect", "manual-address")
	shots("connection-offline")
	environment.Dark = true
	app.SetEnvironment(environment)
	app.Find("text:" + failure)
	environment.Dark = false
	app.SetEnvironment(environment)
	app.Post(func() {
		p.connection.Set(online)
		p.lastLinkError.Set("")
	})
	app.WaitForGone("text:"+failure, time.Second)

	app.Post(func() {
		p.setup.Set(false)
		p.hostFor(companion.Credentials{Fingerprint: "tour", Token: "tour", Addresses: []string{"https://studio.example:48371"}})
		p.connection.Set(online)
		p.setProjects([]companion.Project{project, {ID: "second", Name: "晨光练习", NodeCount: 2}})
		s = p.session(studioID)
		s.board.Set(board)
		s.selection.Set(board.Selection.References)
		before = newDraft(board.Defaults)
		before.Prompt = draftPrompt
		p.setDraft(s, before)
		p.thumbs.files[thumbnailKey{studioID, ref.AssetVersionID}] = thumbnail{
			source: core.ImageSource{Data: pngData.Bytes(), Size: core.Size{Width: 160, Height: 96}},
		}
		p.thumbs.invalidate()
		p.host.Commands = []commandRecord{
			{
				Command: companion.Command{ID: "652bba77-00c3-42d0-8901-041d616e8cef", ProjectID: studioID,
					Kind: "generate", Prompt: "生成浅色背景变体", Params: companion.Params{Width: 1024, Height: 1024, Count: 1}},
				Failure: "参考图片已被替换，请重新选择。",
			},
			{
				Command: companion.Command{ID: commandID, ProjectID: studioID, Kind: "generate",
					Prompt: "柔化侧光，保留瓶身", References: []companion.Reference{ref}, Params: params},
				Receipt: &companion.Receipt{CommandID: commandID, Status: "accepted", RunIDs: []string{runID}},
			},
		}
		p.commands.Update(func(n uint64) uint64 { return n + 1 })
	})
	app.Settle()
	checkTargets("connection-options", "desktop-microphone", "project-studio", "dir-tab-all", "dir-tab-current")
	app.WaitForGone("id:directory-connect", time.Second)
	onlineWidth := app.Find("id:desktop-microphone").Frame.Size.Width
	app.Post(func() { p.setConnection(offline) })
	app.WaitFor("id:directory-connect", time.Second)
	checkTargets("connection-options", "directory-connect")
	if width := app.Find("id:desktop-microphone").Frame.Size.Width; width >= onlineWidth {
		t.Errorf("offline microphone width %v, online %v", width, onlineWidth)
	}
	app.Post(func() { p.setConnection(online) })
	app.WaitForGone("id:directory-connect", time.Second)

	if got := len(app.Query("id:project-studio")); got != 1 {
		t.Fatalf("current canvas appears %d times", got)
	}
	app.Find("id:project-studio >> id:project-miniature")
	app.Find("id:project-second")
	app.Press("id:dir-tab-current")
	if len(app.Query("id:project-second")) != 0 || len(app.Query("id:project-studio")) != 1 {
		t.Fatal("current filter showed the wrong projects")
	}
	app.Press("id:dir-tab-all")
	app.Find("id:project-second")
	expectFill("desktop-microphone", 0x141413)
	environment.Dark = true
	app.SetEnvironment(environment)
	expectFill("desktop-microphone", 0xF5F5F2)
	environment.Dark = false
	app.SetEnvironment(environment)
	shots("directory")

	app.Press("id:project-studio")
	checkTargets("project-back", "board-tasks", "canvas-menu", "microphone", "generate", "edit-draft", "remove-reference-reference")
	expectFill("generate", 0x2463EB)
	app.WaitForGone("id:open-params", time.Second)
	app.WaitForGone("text:电脑已受理", time.Second)
	dock := "id:canvas-input-dock >> id:"
	edit, mic, send := app.Find(dock+"edit-draft"), app.Find(dock+"microphone"), app.Find(dock+"generate")
	if !(edit.Frame.Origin.X < mic.Frame.Origin.X && mic.Frame.Origin.X < send.Frame.Origin.X) {
		t.Fatal("canvas input actions are out of order")
	}

	app.WaitForGone("id:canvas-multi", time.Second)
	app.Press("id:canvas-menu")
	checkTargets("canvas-multi", "focus-desktop", "canvas-fit", "refresh-board", "canvas-zoom-in", "canvas-zoom-out")
	shots("canvas-tools")
	app.Press("id:canvas-menu")
	app.WaitForGone("id:canvas-tools", time.Second)
	app.Press("id:canvas-menu")
	app.Press("id:canvas-multi")
	app.WaitForGone("id:canvas-tools", time.Second)
	app.Press("id:canvas-menu")
	app.Press("id:canvas-fit")
	app.WaitForGone("id:canvas-tools", time.Second)
	app.Find("id:reference-reference >> role:image")
	canvas := app.Find("id:spatial-canvas")
	if canvas.Frame.Size.Height < 350 || canvas.Frame.Size.Width != width {
		t.Errorf("ready canvas must be full width and at least 350 pt tall: %v", canvas.Frame.Size)
	}
	checkSwatches := func(canvas *nsgotest.View, swatches ...uint32) {
		t.Helper()
		for _, swatch := range swatches {
			found := false
			for _, op := range canvas.Ops {
				if op.Kind == core.DrawFillColor && op.Color == core.RGB(swatch) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("missing canvas fill #%06x", swatch)
			}
		}
	}
	checkSwatches(canvas, 0xFFF2A8, 0xD9F7DD, 0xEAE9E4)
	environment.Dark = true
	app.SetEnvironment(environment)
	checkSwatches(app.Find("id:spatial-canvas"), 0x454029, 0x334238, 0x222228)
	environment.Dark = false
	app.SetEnvironment(environment)
	shots("canvas")

	if nsgotest.Target() == "" {
		// The native macOS host supplies its own keyboard geometry.
		app.Press("id:canvas-menu")
		environment.KeyboardHeight = 250
		app.SetEnvironment(environment)
		app.WaitForGone("id:canvas-tools", time.Second)
		environment.KeyboardHeight = 0
		app.SetEnvironment(environment)
		app.WaitForGone("id:canvas-tools", time.Second)
	}

	app.Press("id:edit-draft")
	app.Find("id:draft-editor")
	if len(app.Query("id:canvas-multi")) != 0 || len(app.Query("id:canvas-zoom-out")) != 0 {
		t.Fatal("canvas tools remained visible with the draft sheet open")
	}
	if len(app.Query("id:draft-editor >> text:质量")) != 0 || len(app.Query("id:quality-high")) != 0 {
		t.Fatal("subscription mode exposed the quality selector")
	}
	for _, id := range []string{"aspect-1-1", "res-1k", "count-1", "replace-references"} {
		app.WaitForGone("id:"+id, time.Second)
	}
	app.WaitForGone("text:电脑已受理", time.Second)
	assertFooter := func(container, sendID string) {
		t.Helper()
		mic, send := app.Find("id:"+container+" >> id:microphone"), app.Find("id:"+container+" >> id:"+sendID)
		if mic.Frame.Origin.X >= send.Frame.Origin.X || mic.Frame.Size.Width <= send.Frame.Size.Width || send.Props.Label != "发送" {
			t.Errorf("footer actions have incorrect bounds or label: %v, %v, %q", mic.Frame, send.Frame, send.Props.Label)
		}
	}
	assertFooter("draft-editor", "generate")
	shots("draft-collapsed")
	app.Press("id:toggle-params")
	app.Find("id:res-1k")
	app.Find("id:count-1")

	for _, ratio := range aspectPresets {
		id := fmt.Sprintf("aspect-%d-%d", ratio.x, ratio.y)
		checkTargets(id)
		if got := app.Find("id:" + id).Frame.Size.Height; got != 58 {
			t.Errorf("%s height = %v, want 58", id, got)
		}
	}
	for _, button := range app.Query("id:draft-editor >> role:button") {
		if strings.Contains(button.Props.Label, draftPrompt) {
			t.Fatal("expanded draft duplicates the prompt on a button")
		}
	}
	if len(app.Query(fmt.Sprintf("id:draft-editor >> role:button >> text:%q", draftPrompt))) != 0 {
		t.Fatal("expanded draft duplicates the prompt inside a button")
	}
	if got := app.Find("id:draft-prompt").Text; got != draftPrompt {
		t.Errorf("draft input shows %q, want %q", got, draftPrompt)
	}
	checkTargets("close-draft", "count-1", "count-2", "count-3", "count-4", "microphone", "generate",
		"clear-prompt", "toggle-params", "draft-prompt", "res-1k", "res-2k", "res-4k", "toggle-custom-px")
	expectFill("generate", 0x2463EB)
	if len(app.Query("id:draft-width")) != 0 || len(app.Query("id:draft-height")) != 0 {
		t.Fatal("custom fields were already expanded")
	}
	shots("draft")
	app.Press("id:aspect-16-9")
	app.Press("id:res-2k")
	app.Press("id:toggle-custom-px")
	checkTargets("draft-width", "draft-height")
	if app.Find("id:draft-width").Text != "2048" || app.Find("id:draft-height").Text != "1152" {
		t.Fatal("2K did not preserve 16:9")
	}
	shots("draft-custom-pixels")
	app.Press("id:aspect-1-1")
	for _, tier := range []struct{ id, pixels string }{{"res-4k", "4096"}, {"res-1k", "1024"}, {"res-2k", "2048"}} {
		app.Press("id:" + tier.id)
		if app.Find("id:draft-width").Text != tier.pixels || app.Find("id:draft-height").Text != tier.pixels {
			t.Fatalf("%s dimensions did not update", tier.id)
		}
	}
	app.Press("id:toggle-custom-px")
	app.WaitForGone("id:draft-width", time.Second)
	app.Post(func() { p.setDraft(s, before) })
	app.Settle()
	app.Post(func() {
		apiBoard := *board
		apiBoard.QualitySelectable = true
		s.board.Set(&apiBoard)
	})
	app.Settle()
	app.Find("id:draft-editor >> text:质量")
	checkTargets("quality-low", "quality-medium", "quality-high")
	app.Post(func() { s.board.Set(board) })
	app.Press("id:close-draft")
	app.WaitForGone("id:draft-editor", time.Second)

	app.Post(func() {
		p.capture = &speechCapture{board: s, target: s.selectedTarget(),
			base: voicecmd.Draft{Prompt: before.Prompt, Params: before.params()}, allowQuality: false}
		p.recording.Set(true)
	})
	app.Settle()
	app.Find("id:voice-hud")
	for _, id := range []string{"voice-ratio", "voice-pixels", "voice-count", "voice-mode-append", "voice-mode-replace"} {
		app.WaitForGone("id:"+id, time.Second)
	}
	app.Post(func() { p.speechText(p.capture, " "+spoken+" ", false) })
	app.Settle()
	app.Find(fmt.Sprintf("id:voice-hud >> text:%q", draftPrompt+"，保留瓶身"))
	expectFill("toggle-params", 0xEDF3FF)
	assertFooter("voice-hud", "voice-send")
	shots("voice-collapsed")
	app.Press("id:toggle-params")
	for _, content := range []string{"3:2", "1536×1024", "2 张", "说完立即生成"} {
		app.Find(fmt.Sprintf("id:voice-hud >> text:%q", content))
	}
	expectFill("voice-pixels", 0xEDF3FF)
	expectFill("microphone", 0x141413)
	hero := app.Find("id:voice-prompt")
	if hero.Style.Background != 0 {
		t.Errorf("voice prompt has a boxed background: %v", hero.Style.Background)
	}
	if shown := len(app.Query("id:voice-reference-preview")) != 0; shown != (height >= 740) {
		t.Errorf("voice reference preview visible = %t at height %v", shown, height)
	}
	if len(app.Query("id:canvas-multi")) != 0 || len(app.Query("id:canvas-zoom-out")) != 0 {
		t.Fatal("canvas tools remained visible while recording")
	}
	checkTargets("cancel-speech", "microphone", "voice-send", "toggle-params")
	shots("voice-hud")
	app.Press("id:cancel-speech")
	app.WaitForGone("id:voice-hud", time.Second)
	app.Post(func() {
		if got := p.transcript.GetUntracked(); got != "" {
			t.Errorf("cancel left transcript %q", got)
		}
		if got := s.draft.GetUntracked(); got != before {
			t.Errorf("partial speech or cancellation changed the draft: %+v", got)
		}
	})
	app.Settle()

	app.Post(func() {
		p.capture = &speechCapture{board: s, target: s.selectedTarget(),
			base: voicecmd.Draft{Prompt: before.Prompt, Params: before.params()}}
		p.recording.Set(true)
	})
	app.Settle()
	app.Post(func() { p.speechText(p.capture, "晨光玻璃瓶2K竖屏", true) })
	app.WaitForGone("id:voice-hud", time.Second)
	app.WaitFor("id:draft-prompt", time.Second)
	if got := app.Find("id:draft-prompt").Text; got != draftPrompt+"，晨光玻璃瓶" {
		t.Errorf("final appended speech saved %q", got)
	}
	app.Press("id:toggle-params")
	app.Press("id:toggle-custom-px")
	if got := app.Find("id:draft-width").Text; got != "1152" {
		t.Errorf("final speech width is %q", got)
	}
	if got := app.Find("id:draft-height").Text; got != "2048" {
		t.Errorf("final speech height is %q", got)
	}
	app.Press("id:close-draft")
	app.WaitForGone("id:draft-editor", time.Second)

	app.Post(func() {
		p.host.Commands = append(p.host.Commands, commandRecord{Pairing: p.pairing, Command: companion.Command{
			ID: pendingID, ProjectID: studioID, Kind: "generate", Prompt: "新构图", Params: params,
		}})
		p.commands.Update(func(n uint64) uint64 { return n + 1 })
	})
	app.Settle()
	app.Press("id:board-tasks")
	app.Find("id:task-page")
	checkTargets("tasks-back", "refresh-tasks", "task-tab-all", "task-tab-running", "task-tab-done", "locate-result-"+runID, "check-"+pendingID)
	app.Find(`text:/进行中 · 3:2 · 1536×1024 · 2 张/`)
	app.Find(`id:task-tab-done >> text:"已完成"`)
	app.Find(`text:/^失败 ·/`)
	all := len(app.Query("id:task-status"))
	app.Press("id:task-tab-running")
	if got := len(app.Query("id:task-status")); got != 2 {
		t.Fatalf("running filter returned %d tasks", got)
	}
	app.Press("id:task-tab-done")
	if got := len(app.Query("id:task-status")); got != 1 {
		t.Fatalf("done filter returned %d tasks", got)
	}
	app.Press("id:task-tab-all")
	if got := len(app.Query("id:task-status")); got != all {
		t.Fatalf("all filter returned %d tasks, expected %d", got, all)
	}
	if found := app.Query("id:task-page >> text:/[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}/i"); len(found) != 0 {
		t.Errorf("%d task elements render a raw UUID", len(found))
	}
	shots("tasks")
}
