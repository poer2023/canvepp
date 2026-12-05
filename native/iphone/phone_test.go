package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	path := filepath.Join(t.TempDir(), "companion-state.json")
	legacy := fmt.Sprintf(`{"hosts":{%q:{"drafts":{"studio":{"prompt":"","width":"1024","height":"1024","count":"1","autoPixels":true,"target":{"nodeId":"","references":[]}}}}}}`, identity("fixture"))
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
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
		return appState.interfaceView()
	}, nsgotest.Size(320, 700), nsgotest.Environment(environment))

	app.Press("id:project-studio")
	for _, id := range []string{"microphone", "edit-draft", "generate", "project-back", "canvas-menu"} {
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
	app.WaitForGone("id:close-node-preview", time.Second)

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
	app.Press("id:toggle-params")
	app.Press("id:toggle-custom-px")
	light := app.Find("id:generate").Style.Background
	if light != core.RGB(0x2463EB) {
		t.Fatalf("light generation CTA = %v", light)
	}
	app.Screenshot("iphone-companion-workspace-light")
	environment.Dark = true
	app.SetEnvironment(environment)
	if dark := app.Find("id:generate").Style.Background; dark != core.RGB(0x6094FF) {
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
	app.Post(func() { appState.chooseNode(session, "a") })
	app.Settle()
	if got := app.Find("id:draft-width").Text; got != "1024" {
		t.Fatalf("width did not follow the newly selected image: %q", got)
	}
	app.Clear("id:draft-width")
	app.Type("id:draft-width", "960")
	app.Post(func() {
		appState.chooseNode(session, "b")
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
			s.selection.Set([]companion.Reference{b})
			p.speechText(capture, "保留瓶身。横版三比二，宽一千五百三十六，生成两张", false)
			if len(p.host.Commands) != 0 {
				t.Error("partial transcript queued a generation")
			}
			p.speechText(capture, "保留瓶身。横版三比二，宽一千五百三十六，生成两张", true)
			if got := p.visibleTarget(s).References; !slices.Equal(got, []companion.Reference{b}) {
				t.Errorf("references after speech = %v", got)
			}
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

func TestCompanionDiagnosticLogExcludesSecrets(t *testing.T) {
	dir := t.TempDir()
	d, err := openPhoneDiagLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	companion.SetLogger(d.printf)
	defer companion.SetLogger(nil)

	host, err := companion.NewHost(t.TempDir(), &paletteBoard{})
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	link, err := host.Invite(nil)
	if err != nil {
		t.Fatal(err)
	}
	const code = "secret-pairing-code"
	const device = "private-device-name"
	keys, err := companion.Pair(t.Context(), link, device)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = companion.Pair(t.Context(), "canvepp://pair#"+code, device)
	err = &url.Error{Op: "Get", URL: keys.Addresses[0] + "/v1/board?token=" + keys.Token + "#" + code, Err: context.DeadlineExceeded}
	d.printf("transport failed err=%s", companion.ErrorReason(err))
	err = &companion.Problem{Status: http.StatusServiceUnavailable, Message: link}
	d.printf("backend failed err=%s", companion.ErrorReason(err))
	d.printf("saved addresses=%v", companion.DiagnosticOrigins(append(keys.Addresses, link, "https://localhost/?token="+keys.Token)))

	path := filepath.Join(dir, "companion.log")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("diagnostic file permissions: %v, %v", info, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{keys.Token, keys.Fingerprint, code, device, "canvepp://pair#", "?token="} {
		if strings.Contains(string(data), secret) {
			t.Fatal("the diagnostic log contains sensitive input")
		}
	}
	for _, message := range []string{"pair accepted", "pair ok winner=", "pair failed", "err=timeout", "http_status=503"} {
		if !strings.Contains(string(data), message) {
			t.Errorf("missing diagnostic message %q", message)
		}
	}
}

func TestDecodeThumbnailSource(t *testing.T) {
	for _, tc := range []struct {
		name, format string
		alpha        uint8
	}{
		{"opaque PNG", "png", 255},
		{"opaque JPEG", "jpeg", 255},
		{"transparent PNG", "png", 128},
	} {
		t.Run(tc.name, func(t *testing.T) {
			im := image.NewNRGBA(image.Rect(0, 0, 4, 2))
			for y := range 2 {
				for x := range 4 {
					im.SetNRGBA(x, y, color.NRGBA{R: 200, A: tc.alpha})
				}
			}
			var data bytes.Buffer
			var err error
			if tc.format == "jpeg" {
				err = jpeg.Encode(&data, im, nil)
			} else {
				err = png.Encode(&data, im)
			}
			if err != nil {
				t.Fatal(err)
			}
			src, format, w, h, err := decodeThumbnailSource(data.Bytes())
			if err != nil || !hasImageSource(src) || src.Pixels == nil || len(src.Data) != 0 ||
				format != tc.format || w != 4 || h != 2 || src.Pixels.Stride != 16 || len(src.Pixels.Pix) != 32 {
				t.Fatal("invalid pixel-backed thumbnail", format, w, h, err)
			}
			if c := src.Pixels.RGBAAt(0, 0); c.A != tc.alpha || tc.alpha == 128 && c.R != 100 {
				t.Fatal("pixel alpha or premultiplication changed", c)
			}
			if !(thumbnail{source: core.ImageSource{Data: data.Bytes(), Size: src.Size}}).ready() ||
				hasImageSource(core.ImageSource{Data: data.Bytes()}) || hasImageSource(core.ImageSource{Size: src.Size}) {
				t.Fatal("legacy image-source readiness or size validation changed")
			}
		})
	}
	var oversized bytes.Buffer
	if err := png.Encode(&oversized, image.NewGray(image.Rect(0, 0, thumbnailMaxSide+1, 1))); err != nil {
		t.Fatal(err)
	}
	if src, _, _, _, err := decodeThumbnailSource(oversized.Bytes()); err == nil || hasImageSource(src) {
		t.Fatal("accepted oversized thumbnail")
	}
}

func TestDesiredThumbnailsBeforeLayoutAndWhileZoomedOut(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := newPhone(cx, filepath.Join(t.TempDir(), "state.json"))
		p.hostFor(companion.Credentials{Fingerprint: "fixture"})
		s := p.session("studio")
		s.board.Set(&companion.Board{Nodes: []companion.Node{
			{Kind: "image", AssetVersionID: "offscreen", X: 6000, Width: 100, Height: 80},
			{Kind: "image", AssetVersionID: "tiny-visible", X: 90, Width: 100, Height: 80},
			{Kind: "image", AssetVersionID: "center", Width: 100, Height: 80},
		}})
		preLayout := []thumbnailKey{{s.id, "offscreen"}, {s.id, "tiny-visible"}, {s.id, "center"}}
		if got := desiredThumbs(s); !slices.Equal(got, preLayout) {
			t.Error("pre-layout requests did not follow board order", got)
		}
		s.size = core.Size{Width: 400, Height: 800}
		s.view.Set(viewport{Zoom: .07})
		zoomed := []thumbnailKey{{s.id, "center"}, {s.id, "tiny-visible"}, {s.id, "offscreen"}}
		if got := desiredThumbs(s); !slices.Equal(got, zoomed) {
			t.Error("visible 7pt images should lead offscreen prefetch", got)
		}
		return core.View{}
	})
}

type retryThumbnailRemote struct {
	remote
	data     []byte
	attempts int
}

func (r *retryThumbnailRemote) Thumbnail(context.Context, string, string) ([]byte, string, error) {
	// NSGo posts the result before issuing another request for this version.
	r.attempts++
	if r.attempts == 1 {
		return nil, "", &companion.Problem{Status: 503}
	}
	return r.data, "image/png", nil
}

func TestCanvasPaintSyncsSizeAndRetriesThumbnail(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	key := thumbnailKey{"studio", "retry-version"}
	var p *phone
	var s *boardSession
	var mounted *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p = newPhone(cx, path)
		p.hostFor(companion.Credentials{Fingerprint: "fixture"})
		s = p.session(key.project)
		s.board.Set(&companion.Board{Nodes: []companion.Node{
			{ID: "picture", Kind: "image", AssetVersionID: key.version, Width: 100, Height: 80},
		}})
		p.active.Set(s.id)
		ctx, stop := context.WithCancel(t.Context())
		t.Cleanup(stop)
		p.link = &liveLink{ctx: ctx, stop: stop, client: &retryThumbnailRemote{data: data.Bytes()}}
		mounted = core.NewSignal(cx, true)
		cx.Effect(func() {
			if mounted.Get() {
				p.scheduleThumbnails()
			}
		})
		return core.Canvas{
			Style: core.Style{FlexGrow: 1},
			Draw:  func(d *core.Drawing, size core.Size) { p.paintCanvas(cx, s, d, size) },
		}
	})
	// Recompute the original caller before the request debounce expires.
	app.Post(func() { mounted.Set(false) })
	app.Settle()
	app.WaitUntil(time.Second, func() bool {
		var armed bool
		app.Post(func() { armed = p.thumbs.retry != nil })
		app.Settle()
		return armed
	})
	app.Post(func() {
		if s.size.Width <= 0 || s.size.Height <= 0 || s.view.GetUntracked().Zoom == 0 {
			t.Error("paint did not synchronize an unlaid canvas", s.size)
		}
		if p.thumbs.files[key].retryAt.IsZero() || p.thumbs.files[key].ready() {
			t.Error("failed thumbnail did not enter a retry state")
		}
	})
	app.Advance(thumbnailRetryDelay)
	app.WaitUntil(time.Second, func() bool {
		var ready bool
		app.Post(func() { ready = p.thumbs.files[key].ready() })
		app.Settle()
		return ready
	})
	app.Post(func() {
		if p.thumbs.totalBytes != 32 || !p.thumbs.files[key].retryAt.IsZero() {
			t.Error("success did not replace the failure and account for decoded pixels")
		}
		p.closeLink()
		if p.thumbs.retry != nil || p.thumbs.wake != nil || p.thumbs.wakeQueued {
			t.Error("disconnect left a thumbnail wake scheduled")
		}
	})
	app.Settle()
}

func TestComposerMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduce-motion=%t", reduced), func(t *testing.T) {
			var p *phone
			var s *boardSession
			env := core.Environment{OS: core.OSIOS, SafeArea: core.Edges{Top: 44, Bottom: 20}, ReduceMotion: reduced}
			path := filepath.Join(t.TempDir(), "state.json")
			project := companion.Project{ID: "motion", Name: "Motion"}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				p = newPhone(cx, path)
				p.hostFor(companion.Credentials{Fingerprint: "fixture", Token: "fixture"})
				p.setConnection(online)
				p.setProjects([]companion.Project{project})
				s = p.session(project.ID)
				s.board.Set(&companion.Board{Project: project, Defaults: companion.Params{Width: 1024, Height: 1024, Count: 1}, QualitySelectable: true})
				p.syncDraftDefaults(s)
				return p.interfaceView()
			}, nsgotest.Size(320, 700), nsgotest.Environment(env), nsgotest.ManualFrames())
			advance := func() { app.Advance(700 * time.Millisecond) }
			hasMounted := func(id string) bool { return len(app.QueryMounted("id:"+id)) > 0 }
			checkClosing := func(id string) {
				t.Helper()
				if hasMounted(id) == reduced {
					t.Errorf("%s mounted immediately after close = %t with Reduce Motion %t", id, hasMounted(id), reduced)
				}
				advance()
				if hasMounted(id) {
					t.Errorf("%s remained mounted after its closing transition", id)
				}
			}

			app.Press("id:project-motion")
			page := app.FindMounted("id:board-page").Parent
			if got := page.Animated.TranslateX; reduced && got != 0 || !reduced && got < 10 {
				t.Errorf("board entry starts at x=%v with Reduce Motion %t", got, reduced)
			}
			advance()
			if got := app.Find("id:board-page").Parent.Animated.TranslateX; got != 0 {
				t.Errorf("board entry ended at x=%v", got)
			}
			app.Press("id:edit-draft")
			panel := app.FindMounted("id:draft-sheet")
			if got := panel.Animated.TranslateY; reduced && got != 0 || !reduced && got < 10 {
				t.Errorf("draft entry starts at y=%v with Reduce Motion %t", got, reduced)
			}
			advance()
			app.Press("id:toggle-params")
			advance()
			for _, id := range []string{"aspect-1-1", "res-1k", "count-1", "quality-high"} {
				app.Find("id:" + id)
			}
			app.Press("id:toggle-custom-px")
			advance()
			app.Post(func() { p.paramsOpen.Set(false) })
			app.Settle()
			checkClosing("aspect-1-1")
			app.Post(func() { p.customPxOpen.Set(false) })
			app.Settle()
			if hasMounted("aspect-1-1") || hasMounted("draft-height") {
				t.Fatal("collapsing params left custom pixels mounted")
			}
			env.KeyboardHeight = 240
			app.SetEnvironment(env)
			advance()
			sheet := app.Find("id:draft-sheet").Frame
			if bottom := sheet.Origin.Y + sheet.Size.Height; bottom != 700-240-8 {
				t.Errorf("sheet bottom with keyboard = %v", bottom)
			}
			app.Press("id:close-draft")
			checkClosing("draft-sheet")

			env.KeyboardHeight = 0
			app.SetEnvironment(env)
			startSpeechFixture := func(text string) {
				app.Post(func() {
					p.capture = &speechCapture{board: s, target: s.selectedTarget(),
						base: voicecmd.Draft{Prompt: s.draft.GetUntracked().Prompt, Params: s.draft.GetUntracked().params()}}
					p.recording.Set(true)
					p.speechText(p.capture, text, false)
				})
				app.Settle()
				advance()
			}
			startSpeechFixture("蓝色玻璃瓶")
			app.Press("id:cancel-speech")
			if !reduced {
				if got := app.FindMounted("id:voice-prompt").Text; got != "蓝色玻璃瓶" {
					t.Errorf("closing voice sheet lost its transcript: %q", got)
				}
			}
			checkClosing("voice-sheet")

			startSpeechFixture("保留瓶身")
			app.Post(func() { p.speechText(p.capture, "保留瓶身", true) })
			app.Settle()
			checkClosing("voice-sheet")
			advance()
			app.Find("id:draft-prompt")
			app.Press("id:close-draft")
			advance()
			startSpeechFixture("加入雾蓝背景")
			app.Press("id:voice-send")
			app.Post(func() { p.speechText(p.capture, "加入雾蓝背景", true) })
			app.Settle()
			checkClosing("voice-sheet")
			if got := p.host.Commands; len(got) != 1 || got[0].Command.Prompt != "保留瓶身，加入雾蓝背景" {
				t.Fatalf("voice-send queued %+v", got)
			}
			app.Find("id:canvas-input-dock")
			app.Press("id:board-tasks")
			advance()
			app.Press("id:tasks-back")
			page = app.FindMounted("id:board-page").Parent
			if got := page.Animated.TranslateX; reduced && got != 0 || !reduced && got > -10 {
				t.Errorf("board return starts at x=%v with Reduce Motion %t", got, reduced)
			}
		})
	}
}
