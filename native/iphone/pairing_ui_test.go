package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type paletteBoard struct {
	companion.Backend
	mu           sync.Mutex
	board        companion.Board
	image        []byte
	projectReads int
	subscribed   chan struct{}
	selected     chan companion.Selection
}

func (p *paletteBoard) Projects(context.Context) ([]companion.Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.projectReads++
	if p.projectReads == 2 {
		close(p.subscribed)
	}
	return []companion.Project{p.board.Project}, nil
}

func (p *paletteBoard) Board(context.Context, string) (companion.Board, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.board, nil
}

func (p *paletteBoard) Select(_ context.Context, s companion.Selection) (companion.Selection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.board.Selection = s
	p.selected <- s
	return s, nil
}

func (p *paletteBoard) Thumbnail(_ context.Context, projectID, version string) ([]byte, string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if projectID != p.board.ID || version != p.board.Nodes[0].AssetVersionID {
		return nil, "", &companion.Problem{Status: 404}
	}
	return p.image, "image/png", nil
}

// Exercise the app's real entry point, credential store adapter, deep link and TLS client together.
func TestPairingOpensSelectedDesktopImage(t *testing.T) {
	for _, size := range []core.Size{{Width: 390, Height: 844}, {Width: 320, Height: 700}} {
		name := fmt.Sprintf("%dx%d", int(size.Width), int(size.Height))
		t.Run(name, func(t *testing.T) { testPairing(t, size, name) })
	}
}

func testPairing(t *testing.T, size core.Size, name string) {
	const boardID = "color-study"
	const refID = "swatches"
	const version = "blue-palette-v1"
	swatches := image.NewRGBA(image.Rect(0, 0, 180, 120))
	for i, c := range []color.RGBA{{38, 65, 77, 255}, {74, 108, 121, 255}, {124, 157, 167, 255}, {179, 201, 202, 255}, {225, 225, 211, 255}} {
		draw.Draw(swatches, image.Rect(i*36, 0, (i+1)*36, 120), image.NewUniform(c), image.Point{}, draw.Src)
	}
	var thumb bytes.Buffer
	if err := png.Encode(&thumb, swatches); err != nil {
		t.Fatal(err)
	}
	fixture := &paletteBoard{image: thumb.Bytes(), subscribed: make(chan struct{}), selected: make(chan companion.Selection, 1), board: companion.Board{
		Project: companion.Project{ID: boardID, Name: "雾蓝配色", Current: true, NodeCount: 2},
		Nodes: []companion.Node{
			{ID: refID, Kind: "image", Name: "雾蓝色阶", AssetVersionID: version, Width: 200, Height: 135},
			{ID: "note", Kind: "note", Name: "背景", Text: "保留明暗关系，背景用第三格蓝灰色。", X: 155, Y: 183, Width: 163, Height: 102},
		},
		Edges:     []companion.Edge{{Source: refID, Target: "note"}},
		Selection: companion.Selection{ProjectID: boardID, References: []companion.Reference{{NodeID: refID, AssetVersionID: version}}},
		Defaults:  companion.Params{Width: 1536, Height: 1024, Count: 1},
	}}
	host, err := companion.NewHost(t.TempDir(), fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	invite, err := host.Invite(nil)
	if err != nil {
		t.Fatal(err)
	}
	env := core.Environment{OS: core.OSIOS, Lifecycle: core.LifecycleActive, ScanCode: true, SafeArea: core.Edges{Top: 44, Bottom: 20}}
	entry := runPhone
	if nsgotest.Target() == "macos" {
		// An inactive macOS test window has no iOS foreground event.
		path := filepath.Join(t.TempDir(), "companion-state.json")
		entry = func(cx *core.Scope) core.Node {
			p := newPhone(cx, path)
			p.foreground = true
			p.loadPairing()
			cx.Cleanup(p.suspend)
			return p.interfaceView()
		}
	}
	app := nsgotest.Start(t, entry, nsgotest.Size(size.Width, size.Height), nsgotest.Environment(env))
	shots := func(screen string) {
		if nsgotest.Target() != "macos" {
			return
		}
		prefix := filepath.Join("live-pairing", name, "iphone-"+screen)
		app.Screenshot(prefix + "-light")
		env.Dark = true
		app.SetEnvironment(env)
		app.Screenshot(prefix + "-dark")
		env.Dark = false
		app.SetEnvironment(env)
	}
	const timeout = 5 * time.Second
	app.WaitFor("id:scan-invite", timeout)
	if len(app.Query("id:invite-link")) != 0 {
		t.Fatal("manual pairing opened before interaction")
	}
	shots("pairing")
	app.Press("id:toggle-manual-pair")
	app.Find("id:confirm-pair")
	if app.Find("id:invite-link").Input.Masked {
		t.Fatal("the pairing link must be readable while editing")
	}
	if nsgotest.Target() == "macos" {
		app.Type("id:invite-link", invite)
	} else {
		app.Press("id:toggle-manual-pair")
		app.OpenLinks(invite)
	}
	app.WaitFor("id:confirm-pair", timeout)
	app.Press("id:confirm-pair")
	app.WaitFor("id:project-"+boardID, timeout)
	app.WaitForGone("id:directory-connect", timeout)
	app.Find("id:desktop-microphone")
	app.Press("id:connection-options")
	app.Find("id:manual-address")
	app.Find("id:scan-invite")
	app.Find("id:forget-computer")
	app.Press("id:close-connection")
	app.Press("id:project-" + boardID)
	app.WaitFor("id:reference-"+refID, timeout)
	app.Advance(100 * time.Millisecond)
	app.WaitFor("id:reference-"+refID+" >> role:image", timeout)
	shots("connected-canvas")
	app.Press("id:edit-draft")
	app.Type("id:draft-prompt", "保留明暗关系，背景换成雾蓝色")
	app.Find("id:generate")
	shots("prompt")
	app.Press("id:close-draft")
	app.WaitForGone("id:draft-editor", timeout)

	// The second projects read is triggered by the WebSocket's initial invalidation.
	app.WaitUntil(timeout, func() bool {
		select {
		case <-fixture.subscribed:
			return true
		default:
			return false
		}
	})
	fixture.mu.Lock()
	selection := fixture.board.Selection
	fixture.board.Selection.References = nil
	fixture.board.NodeCount = 3
	fixture.board.Nodes = append(fixture.board.Nodes, companion.Node{ID: "new", Kind: "note", X: 5, Y: 144, Width: 85, Height: 60})
	fixture.mu.Unlock()
	host.Broadcast(companion.Event{Type: "board", ProjectID: boardID})
	app.WaitUntil(timeout, func() bool {
		return strings.Contains(app.Find("id:board-title").Props.Label, "已连接 · 3 节点")
	})
	app.WaitForGone("id:reference-"+refID, timeout)
	app.Press("id:node-" + refID)
	app.WaitFor("id:reference-"+refID, timeout)
	select {
	case got := <-fixture.selected:
		if got.ProjectID != boardID || len(got.References) != 1 || got.References[0] != selection.References[0] {
			t.Fatalf("desktop received the wrong selection: %+v", got)
		}
	case <-time.After(timeout):
		t.Fatal("desktop did not receive the phone selection")
	}
	app.Press("id:remove-reference-" + refID)
	app.WaitForGone("id:reference-"+refID, timeout)
	select {
	case got := <-fixture.selected:
		if got.ProjectID != boardID || len(got.References) != 0 {
			t.Fatalf("desktop received the wrong deselection: %+v", got)
		}
	case <-time.After(timeout):
		t.Fatal("desktop did not receive the phone deselection")
	}
	app.Press("id:project-back")
	app.WaitFor(`id:project-`+boardID+` >> text:"桌面当前 · 3 个节点"`, timeout)
}
