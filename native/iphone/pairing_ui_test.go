package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type paletteBoard struct {
	companion.Backend
	board companion.Board
	image []byte
}

func (p *paletteBoard) Projects(context.Context) ([]companion.Project, error) {
	return []companion.Project{p.board.Project}, nil
}

func (p *paletteBoard) Board(context.Context, string) (companion.Board, error) {
	return p.board, nil
}

func (p *paletteBoard) Thumbnail(_ context.Context, projectID, version string) ([]byte, string, error) {
	if projectID != p.board.ID || version != p.board.Nodes[0].AssetVersionID {
		return nil, "", &companion.Problem{Status: 404}
	}
	return p.image, "image/png", nil
}

// Exercise the app's real entry point, credential store adapter, deep link and TLS client together.
func TestPairingOpensSelectedDesktopImage(t *testing.T) {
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
	fixture := &paletteBoard{image: thumb.Bytes(), board: companion.Board{
		Project: companion.Project{ID: boardID, Name: "雾蓝配色", Current: true},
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
	env := core.Environment{OS: core.OSIOS, Lifecycle: core.LifecycleActive, SafeArea: core.Edges{Top: 44, Bottom: 20}}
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
	app := nsgotest.Start(t, entry, nsgotest.Size(390, 844), nsgotest.Environment(env))
	const timeout = 5 * time.Second
	app.WaitFor("id:confirm-pair", timeout)
	app.Screenshot("iphone-pairing")
	if nsgotest.Target() == "macos" {
		app.Type("id:invite-link", invite)
	} else {
		app.OpenLinks(invite)
	}
	app.Press("id:confirm-pair")
	app.WaitFor("id:project-"+boardID, timeout)
	app.Find("id:desktop-microphone")
	app.Press("id:project-" + boardID)
	app.WaitFor("id:reference-"+refID, timeout)
	app.Advance(100 * time.Millisecond)
	app.WaitFor("id:reference-"+refID+" >> role:image", timeout)
	app.Screenshot("iphone-connected-canvas")
	app.Press("id:edit-draft")
	app.Type("id:draft-prompt", "保留明暗关系，背景换成雾蓝色")
	app.Find("id:generate")
	app.Screenshot("iphone-prompt")
}
