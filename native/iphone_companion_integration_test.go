package main

import (
	"bytes"
	"context"
	"image"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
)

func TestOnlyOneDesktopClaimsAcceptedCompanionRun(t *testing.T) {
	first := testStore(t)
	second, err := openStore(first.Dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	run := NativeRun{ID: uuid(), ProjectID: "p", Origin: "mobile", Batch: uuid(), Status: "queued"}
	if err = first.QueueRuns([]NativeRun{run}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type claim struct {
		won bool
		err error
	}
	results := make(chan claim, 2)
	for _, db := range []*Store{first, second} {
		go func() { <-start; _, won, err := db.claimRun(run.ID); results <- claim{won, err} }()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.won == b.won {
		t.Fatalf("claims: %+v %+v", a, b)
	}
}

// Exercise the mobile client across real TLS and the desktop database. Only the
// upstream image provider is replaced, using the same RPC fixture as desktop recovery.
func TestCompanionPhoneToDesktopAndBack(t *testing.T) {
	calls := fixtureCodex(t)
	s := testStore(t)
	a := testDesktop()
	a.store = s
	e := a.editor
	a.bindNoteEditor(e)
	asset, err := s.ImportImage(tinyPNG(), e.Project.ID, "0", "瓶身.png", "import", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.Assets[asset.ID] = asset
	e.Node("0").Asset = asset.ID
	if err = s.Save(e.Project, nil); err != nil {
		t.Fatal(err)
	}
	e.selectNodes(false, "0") // select at the desktop before speaking on the phone

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	batches := make(chan []NativeRun, 2)
	backend := &companionBackend{app: a, ctx: ctx, post: func(f func()) { f() }, thumbSlot: make(chan struct{}, 1), dispatch: func(r []NativeRun) { batches <- r }}
	hostDir := t.TempDir()
	h, err := companion.NewHost(hostDir, backend)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	pairing := desktopCompanion{host: h}
	pairing.newInvite()
	keys, err := companion.Pair(ctx, decodeCompanionQR(t, pairing.inviteQR), "验收 iPhone")
	if err != nil {
		t.Fatal(err)
	}
	phone, err := companion.NewClient(keys)
	if err != nil {
		t.Fatal(err)
	}
	boards, err := phone.Projects(ctx)
	if err != nil || len(boards) != 1 || !boards[0].Current {
		t.Fatalf("directory: %v %v", boards, err)
	}
	board, err := phone.Board(ctx, boards[0].ID)
	if err != nil || len(board.Selection.References) != 1 || board.Selection.References[0].AssetVersionID != asset.ID {
		t.Fatalf("desktop selection: %v %v", board.Selection, err)
	}
	pixels, _, err := phone.Thumbnail(ctx, board.ID, asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = image.Decode(bytes.NewReader(pixels)); err != nil {
		t.Fatal(err)
	}
	pinned := board.Selection.References
	if _, err = phone.Select(ctx, companion.Selection{ProjectID: board.ID}); err != nil {
		t.Fatal(err)
	}
	utterance, err := voicecmd.Parse("保留瓶身，把背景换成雾蓝色。横版三比二，宽一千五百三十六，生成两张", voicecmd.Draft{Params: board.Defaults}, board.QualitySelectable)
	if err != nil || utterance.Action != "generate" {
		t.Fatalf("transcript: %+v, %v", utterance, err)
	}
	cmd := companion.Command{ID: uuid(), Kind: utterance.Action, ProjectID: board.ID, References: pinned, Prompt: utterance.Prompt, Params: utterance.Params}
	accepted, err := phone.Execute(ctx, cmd)
	if err != nil || accepted.Status != "accepted" || len(accepted.RunIDs) != 2 {
		t.Fatalf("submission: %+v %v", accepted, err)
	}

	reconnected, err := companion.NewClient(keys)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := reconnected.Receipt(ctx, cmd.ID)
	if err != nil || !slices.Equal(receipt.RunIDs, accepted.RunIDs) {
		t.Fatalf("readback: %+v %v", receipt, err)
	}
	receipt, err = reconnected.Execute(ctx, cmd)
	if err != nil || !slices.Equal(receipt.RunIDs, accepted.RunIDs) || len(batches) != 1 {
		t.Fatalf("replay: %+v %v", receipt, err)
	}
	for _, r := range <-batches {
		if r.Prompt != "保留瓶身，把背景换成雾蓝色" || r.Params.Size != "1536x1024" || len(r.Sources) != 1 || r.Sources[0].ID != asset.ID || r.Origin != "mobile" {
			t.Fatalf("queued payload differs: %+v", r)
		}
		executeNative(ctx, s, r, false, func(NativeRun, *Asset) {})
		last, err := s.NativeRun(r.ID)
		if err != nil || last.Status != "succeeded" {
			t.Fatalf("fixture image run: %s %s %v", last.Status, last.Error, err)
		}
	}
	if err = h.Close(); err != nil {
		t.Fatal(err)
	}
	secondStore, err := openStore(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = secondStore.Close() })
	restarted, err := newDesktop(secondStore)
	if err != nil {
		t.Fatal(err)
	}
	secondBackend := &companionBackend{app: restarted, ctx: ctx, post: backend.post, thumbSlot: make(chan struct{}, 1)}
	secondHost, err := companion.NewHost(hostDir, secondBackend)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := url.Parse(keys.Addresses[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = secondHost.Start(endpoint.Host); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = secondHost.Close() })
	receipt, err = reconnected.Execute(ctx, cmd)
	if err != nil || !slices.Equal(receipt.RunIDs, accepted.RunIDs) {
		t.Fatalf("persisted receipt: %+v %v", receipt, err)
	}
	board, err = reconnected.Board(ctx, board.ID)
	if err != nil || len(board.Runs) != 2 || len(board.Nodes) != 5 || len(board.Edges) != 4 {
		t.Fatalf("reloaded board: nodes=%d edges=%d tasks=%d %v", len(board.Nodes), len(board.Edges), len(board.Runs), err)
	}
	for _, r := range board.Runs {
		i := slices.IndexFunc(board.Nodes, func(n companion.Node) bool { return n.ID == r.NodeID })
		if i < 0 || r.Status != "succeeded" || board.Nodes[i].AssetVersionID == "" || !slices.Contains(board.Edges, companion.Edge{Source: "0", Target: r.NodeID}) {
			t.Fatalf("unlinked result: %+v", r)
		}
	}
	log, err := os.ReadFile(calls)
	if err != nil || strings.Count(string(log), "turn/start\n") != 2 {
		t.Fatalf("provider submission count: %v %v", string(log), err)
	}
}
