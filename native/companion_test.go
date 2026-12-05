package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"canvepp/native/internal/companion"
	ui "canvepp/native/internal/nsview"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type companionTestHost struct {
	devices []companion.Device
	events  []companion.Event
	closed  bool
}

const testPairingLink = "canvepp://pair#desktop-settings-fixture"

func (h *companionTestHost) Invite([]string) (string, error) { return testPairingLink, nil }
func (h *companionTestHost) Devices() []companion.Device     { return slices.Clone(h.devices) }
func (h *companionTestHost) Broadcast(e companion.Event)     { h.events = append(h.events, e) }
func (h *companionTestHost) Close() error                    { h.closed = true; return nil }
func (h *companionTestHost) Revoke(id string) error {
	h.devices = slices.DeleteFunc(h.devices, func(d companion.Device) bool { return d.ID == id })
	return nil
}

func newCompanionFixture(t *testing.T, s *Store) (*desktop, *companionBackend, []companion.Reference) {
	t.Helper()
	p := Project{ID: "phone", Name: "手机上的画布", SchemaVersion: 1, Revision: 4, LayoutRevision: 2}
	text := newNode(p.ID, Point{X: 300, Y: 260})
	text.Kind, text.Config.Text = textNodeKind, "说明\n在下一行"
	note, err := s.CreateNote(NoteContent{Title: "配色", Body: "**保留原色**", Color: "pink"})
	if err != nil {
		t.Fatal(err)
	}
	sticky := newNode(p.ID, Point{X: 350, Y: 30})
	sticky.Kind, sticky.NoteID, sticky.NoteSize = noteNodeKind, note.ID, Point{X: 290, Y: 180}

	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 1600, 800))); err != nil {
		t.Fatal(err)
	}
	var refs []companion.Reference
	for i := range 2 {
		n := newNode(p.ID, Point{X: 32 + float64(i)*310, Y: 56})
		a, err := s.ImportImage(img.Bytes(), p.ID, n.ID, "参考图", "import", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		n.Asset = a.ID
		p.Graph.Nodes = append(p.Graph.Nodes, n)
		refs = append(refs, companion.Reference{NodeID: n.ID, AssetVersionID: a.ID})
	}
	p.Graph.Nodes = append(p.Graph.Nodes, text, sticky)
	p.Graph.Edges = append(p.Graph.Edges, Edge{ID: "edge", Source: refs[0].NodeID, Target: sticky.ID})
	if err := s.Save(p, nil); err != nil {
		t.Fatal(err)
	}
	desktopBoard := Project{ID: "foreground", Name: "电脑前台画布", SchemaVersion: 1, Graph: Graph{View: Viewport{X: 23, Y: 95, Zoom: .6}}}
	n := newNode(desktopBoard.ID, Point{})
	desktopBoard.Graph.Nodes = append(desktopBoard.Graph.Nodes, n)
	if err := s.Save(desktopBoard, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("INSERT INTO native_meta VALUES('active_project',?)", desktopBoard.ID); err != nil {
		t.Fatal(err)
	}
	a, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	a.saves = newSaveQueue(s, func(string, int, error) {})
	t.Cleanup(func() {
		_ = a.saves.Flush()
		close(a.saves.wake)
	})
	a.companion.host = &companionTestHost{}
	a.companion.selections = make(map[string][]companion.Reference)
	return a, testCompanionBackend(t, a), refs
}

func testCompanionBackend(t *testing.T, a *desktop) *companionBackend {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var eventThread sync.Mutex
	return &companionBackend{
		app: a, ctx: ctx, thumbSlot: make(chan struct{}, 1), dispatch: func([]NativeRun) {},
		post: func(f func()) {
			eventThread.Lock()
			defer eventThread.Unlock()
			f()
		},
	}
}

func TestCompanionProjectNodeCountAndNoteColor(t *testing.T) {
	store := testStore(t)
	a, backend, _ := newCompanionFixture(t, store)
	e := a.editors["phone"]
	note, err := store.CreateNote(NoteContent{Title: "颜色", Color: "mint"})
	if err != nil {
		t.Fatal(err)
	}
	sticky := newNode(e.Project.ID, Point{})
	sticky.Kind, sticky.NoteID, sticky.NoteColor = noteNodeKind, note.ID, "rose"
	e.Project.Graph.Nodes = append(e.Project.Graph.Nodes, sticky)

	projects, err := backend.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(projects, func(p companion.Project) bool { return p.ID == e.Project.ID })
	if i < 0 || projects[i].NodeCount != 5 {
		t.Fatalf("visible node count: %+v", projects)
	}
	board, err := backend.Board(t.Context(), e.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	i = slices.IndexFunc(board.Nodes, func(n companion.Node) bool { return n.ID == sticky.ID })
	if i < 0 || board.Nodes[i].NoteColor != "mint" {
		t.Fatalf("expected resolved mint swatch: %+v", board.Nodes)
	}

	checkField := func(value, roundTrip any, key, want string) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if got := string(fields[key]); got != want {
			t.Errorf("%q = %q, want %q, in %s", key, got, want, data)
		}
		if err := json.Unmarshal(data, roundTrip); err != nil {
			t.Fatal(err)
		}
	}
	var project companion.Project
	checkField(companion.Project{ID: e.Project.ID, NodeCount: 5}, &project, "nodeCount", "5")
	var node companion.Node
	checkField(board.Nodes[i], &node, "noteColor", `"mint"`)
	if project.NodeCount != 5 || node.NoteColor != "mint" {
		t.Fatalf("metadata lost in round trip: %+v, %+v", project, node)
	}
	project, node = companion.Project{}, companion.Node{}
	checkField(companion.Project{ID: "empty"}, &project, "nodeCount", "")
	checkField(board.Nodes[0], &node, "noteColor", "")
	if project.NodeCount != 0 || node.NoteColor != "" {
		t.Fatalf("absent metadata decoded with non-zero values: %+v, %+v", project, node)
	}
	if err := store.TrashNote(note.ID, note.Revision); err != nil {
		t.Fatal(err)
	}
	projects, err = backend.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i = slices.IndexFunc(projects, func(p companion.Project) bool { return p.ID == e.Project.ID })
	if i < 0 || projects[i].NodeCount != 4 {
		t.Fatalf("trashed note included in visible node count: %+v", projects)
	}
}

func TestCompanionBoardSelectionAndThumbnail(t *testing.T) {
	a, b, refs := newCompanionFixture(t, testStore(t))
	e, front := a.editors["phone"], a.editor
	view := front.View
	front.selectNodes(false, front.Project.Graph.Nodes[0].ID)
	a.draftKey, a.prompt = "已有草稿", "继续编辑"
	ctx := context.Background()
	projects, err := b.Projects(ctx)
	if err != nil || len(projects) != 2 {
		t.Fatal(projects, err)
	}
	wantRefs := []companion.Reference{refs[1], refs[0]}
	e.selectNodes(false, refs[1].NodeID)
	e.selectNodes(true, refs[0].NodeID)
	board, err := b.Board(ctx, e.Project.ID)
	if err != nil || board.Revision != 4 || board.LayoutRevision != 2 || len(board.Nodes) != 4 || len(board.Edges) != 1 {
		t.Fatal(board, err)
	}
	if !slices.Equal(board.Selection.References, wantRefs) || board.Nodes[0].Kind != "image" || board.Nodes[0].AssetVersionID != refs[0].AssetVersionID ||
		board.Nodes[2].Kind != "text" || board.Nodes[2].Text != "说明\n在下一行" || board.Nodes[3].Kind != "note" || board.Nodes[3].Name != "配色" ||
		board.Nodes[3].Text != "**保留原色**" || board.Nodes[3].Width != 290 || board.Nodes[3].Height != 180 {
		t.Fatal("board lost the selection order, visible versions or text geometry", board)
	}
	selected, err := b.Select(ctx, companion.Selection{ProjectID: e.Project.ID, References: refs})
	if err != nil || !slices.Equal(selected.References, refs) || !e.Selection[refs[0].NodeID] || !e.Selection[refs[1].NodeID] {
		t.Fatal("phone selection did not reach the desktop canvas", selected, err)
	}
	if a.editor != front || front.View != view || a.focusNodeID != "" || len(front.Selection) != 1 || a.prompt != "继续编辑" || a.draftKey != "已有草稿" {
		t.Fatal("viewing and selecting on the phone interfered with the foreground")
	}
	h := a.companion.host.(*companionTestHost)
	if len(h.events) != 3 || slices.ContainsFunc(h.events, func(e companion.Event) bool { return e.Type != "selection" || e.ProjectID != "phone" }) {
		t.Fatal("desktop and phone selection changes must invalidate the same board", h.events)
	}
	data, mime, err := b.Thumbnail(ctx, e.Project.ID, refs[0].AssetVersionID)
	if err != nil || mime != "image/png" || len(data) > companionThumbnailLimit {
		t.Fatal(mime, len(data), err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != companionThumbnailSide || cfg.Height != companionThumbnailSide/2 {
		t.Fatal("thumbnail was not bounded or preserve aspect ratio", cfg, err)
	}
	for _, query := range [][2]string{{"foreground", refs[0].NodeID}, {"foreground", refs[0].AssetVersionID}, {"phone", "../assets"}, {"phone", board.Nodes[3].ID}} {
		if data, _, err = b.Thumbnail(ctx, query[0], query[1]); len(data) != 0 || companion.Status(err) != http.StatusNotFound {
			t.Fatal("thumbnail endpoint exposed a node or asset outside its active project", query, err)
		}
	}
	focus, err := b.Execute(ctx, companion.Command{ID: "focus", Kind: "focus", ProjectID: "phone", NodeID: board.Nodes[2].ID})
	if err != nil || focus.Status != "focused" || a.editor != e || a.focusNodeID != board.Nodes[2].ID || !e.Selection[board.Nodes[2].ID] {
		t.Fatal("explicit location did not select and focus the requested card", focus, err)
	}
	a.archiveSession(e, true)
	if _, err := b.Board(ctx, e.Project.ID); companion.Status(err) != http.StatusNotFound {
		t.Fatal("archived project remained accessible", err)
	}
	if projects, err := b.Projects(ctx); err != nil || len(projects) != 1 || projects[0].ID != front.Project.ID {
		t.Fatal("directory included a trashed project", projects, err)
	}
}

func TestCompanionThumbnailFormatCornersAndDiagnostics(t *testing.T) {
	store := testStore(t)
	a, b, refs := newCompanionFixture(t, store)
	e := a.editors["phone"]
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	im := image.NewRGBA(image.Rect(0, 0, 1600, 800))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{R: 96, G: 170, B: 200, A: 255}), image.Point{}, draw.Src)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, im); err != nil {
		t.Fatal(err)
	}
	n := e.Node(refs[1].NodeID)
	asset, err := store.ImportImage(encoded.Bytes(), e.Project.ID, n.ID, "private-image.png", "import", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	n.Asset = asset.ID
	n.Adobe = &adobePlacement{W: 160, H: 80, Group: "private-adobe-group"}
	e.Assets[asset.ID] = asset
	for range 2 {
		board, err := b.Board(t.Context(), e.Project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if board.Nodes[0].SharpCorners || !board.Nodes[1].SharpCorners {
			t.Fatal("only the Adobe image should have sharp corners")
		}
	}
	for _, tc := range []struct{ id, mime, format string }{
		{refs[0].AssetVersionID, "image/png", "png"},
		{asset.ID, "image/jpeg", "jpeg"},
	} {
		data, mime, err := b.Thumbnail(t.Context(), e.Project.ID, tc.id)
		if err != nil || mime != tc.mime || len(data) > companionThumbnailLimit {
			t.Fatal(mime, len(data), err)
		}
		im, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || format != tc.format || im.Bounds() != image.Rect(0, 0, 1024, 512) {
			t.Fatal("thumbnail format or aspect ratio changed", format, err)
		}
		if thumbnailOpaque(im) != (format == "jpeg") {
			t.Fatal("thumbnail alpha changed")
		}
	}
	path, err := store.AssetPath(asset)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Thumbnail(t.Context(), e.Project.ID, asset.ID); companion.Status(err) != http.StatusNotFound {
		t.Fatal("missing asset returned an unexpected status", err)
	}
	_, _, _ = b.Thumbnail(t.Context(), e.Project.ID, "../private-image.png")
	diagnostics := logs.String()
	if strings.Count(diagnostics, "board served project=phone") != 1 ||
		!strings.Contains(diagnostics, "mime=image/jpeg dims=1024x512") ||
		!strings.Contains(diagnostics, "stage=open err=*fs.PathError") {
		t.Fatal("missing or duplicated thumbnail diagnostics", diagnostics)
	}
	for _, private := range []string{asset.ID, asset.SHA, asset.File, path, "private-image.png", "private-adobe-group"} {
		if private != "" && strings.Contains(diagnostics, private) {
			t.Fatal("thumbnail diagnostics exposed a private field")
		}
	}
}

func TestCompanionGenerationAtomicReceipt(t *testing.T) {
	s := testStore(t)
	a, b, refs := newCompanionFixture(t, s)
	a.chooseFunding(false, apiFunding)
	e, front := a.editors["phone"], a.editor
	cmd := companion.Command{
		ID: "phone-command", Kind: "generate", ProjectID: e.Project.ID, References: []companion.Reference{refs[1], refs[0]},
		Prompt: "保留瓶身，把背景换成蓝色", Params: companion.Params{Width: 1536, Height: 1024, Count: 2, Quality: "medium"},
	}
	ctx := context.Background()
	if _, err := s.DB.Exec(`CREATE TRIGGER fail_second_run BEFORE INSERT ON native_runs
		WHEN EXISTS (SELECT 1 FROM native_runs) BEGIN SELECT RAISE(ABORT,'fixture rollback'); END`); err != nil {
		t.Fatal(err)
	}
	var dispatched []NativeRun
	b.dispatch = func(runs []NativeRun) { dispatched = append(dispatched, runs...) }
	if _, err := b.Execute(ctx, cmd); companion.Status(err) != http.StatusInternalServerError {
		t.Fatal("failed save was reported as accepted", err)
	}
	if _, err := b.Receipt(ctx, cmd.ID); companion.Status(err) != http.StatusNotFound {
		t.Fatal("rolled-back command has a receipt", err)
	}
	if len(e.Project.Graph.Nodes) != 4 || len(a.runs) != 0 || len(dispatched) != 0 || len(e.Events) != 0 {
		t.Fatal("the failed transaction altered the live canvas or dispatched jobs")
	}
	rows, err := s.NativeRuns()
	if err != nil || len(rows) != 0 {
		t.Fatal("the failed transaction left durable runs", rows, err)
	}
	if _, err = s.DB.Exec("DROP TRIGGER fail_second_run"); err != nil {
		t.Fatal(err)
	}
	n := *e.Node(refs[0].NodeID)
	n.Name = "桌面先修改的名称"
	if err = e.Edit(n); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var receipts [4]companion.Receipt
	var errs [4]error
	for i := range receipts {
		wg.Go(func() { receipts[i], errs[i] = b.Execute(ctx, cmd) })
	}
	wg.Wait()
	want := receipts[0]
	for i, got := range receipts {
		if errs[i] != nil || got.CommandID != cmd.ID || got.Status != "accepted" || len(got.RunIDs) != 2 || !slices.Equal(got.RunIDs, want.RunIDs) {
			t.Fatal("repeated request did not return one durable receipt", got, errs[i])
		}
	}
	if a.editor != front || len(dispatched) != 2 || len(e.Project.Graph.Nodes) != 6 || len(e.Project.Graph.Edges) != 5 {
		t.Fatal("a retry duplicated graph changes or changed foreground", len(dispatched), e.Project.Graph)
	}
	for i, run := range dispatched {
		if run.ID != want.RunIDs[i] || run.Funding != apiFunding || run.Model != apiImageModel || run.Batch != cmd.ID ||
			run.Params.Size != "1536x1024" || run.Params.Quality != "medium" || run.Prompt != cmd.Prompt ||
			len(run.Sources) != 2 || run.Sources[0].ID != refs[1].AssetVersionID || run.Sources[1].ID != refs[0].AssetVersionID {
			t.Fatal("accepted generation did not pin the funding, params, sources and order", run)
		}
		for j, ref := range cmd.References {
			edge := e.Project.Graph.Edges[1+i*len(refs)+j]
			if edge.Source != ref.NodeID || edge.Target != run.NodeID {
				t.Fatal("result linked to the wrong reference", edge)
			}
		}
	}
	other := cmd
	other.References = refs
	if _, err := b.Execute(ctx, other); companion.Status(err) != http.StatusConflict {
		t.Fatal("same command ID accepted reference order changes", err)
	}
	// A pre-claim restart retains the exact queued batch and allows the
	// client to recover even if local selection and settings are different.
	restartedStore, err := openStore(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer restartedStore.Close()
	restarted, err := newDesktop(restartedStore)
	if err != nil {
		t.Fatal(err)
	}
	restarted.chooseFunding(false, codexFunding)
	rb := testCompanionBackend(t, restarted)
	rb.dispatch = func([]NativeRun) { t.Fatal("receipt retry must not dispatch generation") }
	result, err := rb.Execute(ctx, cmd)
	if err != nil || !slices.Equal(result.RunIDs, want.RunIDs) {
		t.Fatal("restart regenerated a request or rejected the original command", result, err)
	}
	lookup, err := rb.Receipt(ctx, cmd.ID)
	if err != nil || !slices.Equal(lookup.RunIDs, want.RunIDs) {
		t.Fatal("receipt lookup after restart failed", lookup, err)
	}
	saved := restarted.editors[e.Project.ID]
	if len(saved.Project.Graph.Nodes) != 6 || len(saved.Project.Graph.Edges) != 5 || saved.Node(n.ID).Name != n.Name ||
		len(saved.Events) != 1 || saved.Events[0].Action != "generate" || len(restarted.runs) != 2 ||
		slices.ContainsFunc(restarted.runs, func(r NativeRun) bool { return !r.queuedCompanionRun() }) {
		t.Fatal("saved canvas, queued batch or operation history disagrees with the receipt", saved.Project, saved.Events, restarted.runs)
	}
}

func TestCompanionGenerationValidatesPinnedVersionsAndCapabilities(t *testing.T) {
	a, b, refs := newCompanionFixture(t, testStore(t))
	e := a.editors["phone"]
	ctx := context.Background()
	cmd := companion.Command{ID: "pinned", Kind: "generate", ProjectID: "phone", References: refs, Prompt: "照原图改成蓝色",
		Params: companion.Params{Width: 1536, Height: 1024, Count: 2}}
	b.dispatch = func([]NativeRun) { t.Fatal("an invalid command dispatched generation") }
	for _, tc := range []struct {
		name   string
		mutate func(*companion.Command)
		want   int
	}{
		{"empty prompt", func(c *companion.Command) { c.Prompt = " " }, 400},
		{"invalid size", func(c *companion.Command) { c.Params.Width = 10000 }, 400},
		{"invalid count", func(c *companion.Command) { c.Params.Count = 5 }, 400},
		{"unavailable quality", func(c *companion.Command) { c.Params.Quality = "low" }, 400},
		{"duplicate reference", func(c *companion.Command) { c.References = []companion.Reference{refs[0], refs[0]} }, 400},
		{"unknown version", func(c *companion.Command) {
			c.References = []companion.Reference{{NodeID: refs[0].NodeID, AssetVersionID: "old"}}
		}, 409},
		{"other canvas", func(c *companion.Command) { c.ProjectID = "foreground" }, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := cmd
			tc.mutate(&c)
			if _, err := b.Execute(ctx, c); companion.Status(err) != tc.want {
				t.Fatal("wrong validation response", err)
			}
		})
	}
	a.chooseFunding(false, apiFunding)
	if board, err := b.Board(ctx, e.Project.ID); err != nil || !board.QualitySelectable || board.Defaults.Quality != "high" {
		t.Fatal("API quality capability was not reflected on phone", board, err)
	}
	api := cmd
	api.Params.Width = 1535
	if _, err := b.Execute(ctx, api); companion.Status(err) != http.StatusBadRequest {
		t.Fatal("API request silently fell back to auto size", err)
	}
	n := *e.Node(refs[0].NodeID)
	n.Asset = refs[1].AssetVersionID
	if err := e.Edit(n); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Execute(ctx, cmd); companion.Status(err) != http.StatusConflict {
		t.Fatal("switching a desktop version did not invalidate the frozen reference", err)
	}
	if _, err := b.Select(ctx, companion.Selection{ProjectID: e.Project.ID, References: refs}); companion.Status(err) != http.StatusConflict {
		t.Fatal("stale desktop selection version could be restored remotely", err)
	}
	if data, _, err := b.Thumbnail(ctx, e.Project.ID, refs[0].AssetVersionID); len(data) != 0 || companion.Status(err) != http.StatusNotFound {
		t.Fatal("a previously adopted asset version remained accessible", err)
	}
	if _, err := b.Receipt(ctx, cmd.ID); companion.Status(err) != http.StatusNotFound {
		t.Fatal("rejected request created a receipt", err)
	}
}

func TestCompanionSurvivesSettingsRerender(t *testing.T) {
	store := testStore(t)
	a, _, _ := newCompanionFixture(t, store)
	parent, stop := context.WithCancel(t.Context())
	defer stop()
	var redraw *core.Signal[bool]
	var backend *companionBackend
	var renderContext context.Context
	var cancel context.CancelFunc
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		redraw = core.NewSignal(scope, false)
		return core.Dynamic(func(*core.Scope) core.Node {
			if redraw.Get() {
				return core.Text{Content: "Settings closed"}
			}
			renderContext = scope.Context()
			backend, cancel = a.newCompanionBackend(scope, parent)
			return core.Text{Content: "Settings open"}
		})
	})
	app.Find("text:Settings open")
	defer cancel()
	host, err := companion.NewHost(t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	app.Post(func() { redraw.Set(true) })
	app.WaitFor("text:Settings closed", time.Second)
	if renderContext.Err() != context.Canceled || backend.ctx.Err() != nil {
		t.Fatalf("render context = %v, companion context = %v", renderContext.Err(), backend.ctx.Err())
	}
	link, err := host.Invite(nil)
	if err != nil {
		t.Fatal(err)
	}
	pairing, err := companion.Pair(t.Context(), link, "iPhone")
	if err != nil {
		t.Fatal(err)
	}
	client, err := companion.NewClient(pairing)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		projects, err := client.Projects(t.Context())
		if err == nil && len(projects) != 2 {
			err = fmt.Errorf("project count = %d, want 2", len(projects))
		}
		result <- err
	}()
	app.WaitUntil(3*time.Second, func() bool { return len(result) > 0 })
	if err := <-result; err != nil {
		t.Fatalf("Projects after settings teardown: HTTP %d: %v", companion.Status(err), err)
	}
	stop()
	if backend.ctx.Err() != context.Canceled {
		t.Fatal("application shutdown did not cancel the companion")
	}
}

func TestCompanionCancelsWaitingUIWork(t *testing.T) {
	a, b, refs := newCompanionFixture(t, testStore(t))
	queue := make(chan func(), 1)
	b.post = func(f func()) { queue <- f }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := b.Select(ctx, companion.Selection{ProjectID: "phone", References: refs})
		done <- err
	}()
	select {
	case f := <-queue:
		cancel()
		f()
	case <-time.After(time.Second):
		t.Fatal("request did not reach the application event queue")
	}
	select {
	case err := <-done:
		if err != context.Canceled || len(a.editors["phone"].Selection) != 0 {
			t.Fatal("cancelled request mutated the canvas", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled request did not return")
	}
}

func decodeCompanionQR(t *testing.T, qr *ui.Bitmap) string {
	t.Helper()
	if qr == nil {
		t.Fatal("pairing code was not rendered")
	}
	w, h := qr.Size()
	if w != h || w < 160 {
		t.Fatal("pairing QR lacks its square symbol and quiet zone", w, h)
	}
	gray := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			gray.SetGray(x, y, color.Gray{Y: qr.ColorAt(x, y).R})
		}
	}
	bits, err := gozxing.NewBinaryBitmapFromImage(gray)
	if err != nil {
		t.Fatal(err)
	}
	code, err := qrcode.NewQRCodeReader().Decode(bits, nil)
	if err != nil {
		t.Fatal(err)
	}
	return code.GetText()
}

func TestCompanionSettingsControls(t *testing.T) {
	s := testStore(t)
	a, err := newDesktop(s)
	if err != nil || a.companion.enabled {
		t.Fatal("companion must be opt-in", err)
	}
	var redraw func()
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			redraw = c.Invalidate
			a.settingsView(c)
		}, nil).Node()
	}, nsgotest.Size(640, 430), nsgotest.Environment(core.Environment{
		OS: core.OSWindows, Idiom: core.IdiomDesktop, ReduceMotion: true,
	}))
	app.Find("label:允许 iPhone 连接")
	if len(app.Query("label:配对新设备")) != 0 {
		t.Fatal("pairing exposed before opt-in")
	}
	h := &companionTestHost{devices: []companion.Device{{ID: "iphone-a", Name: "工作 iPhone"}}}
	app.Post(func() {
		a.companion.host = h
		a.setCompanionEnabled(true)
		redraw()
	})
	app.Advance(20 * time.Millisecond)
	if decodeCompanionQR(t, a.companion.inviteQR) != testPairingLink {
		t.Fatal("pairing QR does not decode to the link")
	}
	app.Find("label:iPhone 配对二维码")
	app.Resize(850, 704)
	app.ScrollIntoView("label:iPhone 配对二维码")
	app.Screenshot("desktop-iphone-pairing")
	app.Resize(640, 430)
	app.Focus("label:复制配对链接")
	app.Key("enter")
	if app.Clipboard != testPairingLink {
		t.Fatal("keyboard did not copy the pairing link")
	}
	stored, err := newDesktop(s)
	if err != nil || !stored.companion.enabled || stored.companion.host != nil {
		t.Fatal("opt-in flag did not reload independently of listener startup", err)
	}
	for _, theme := range []string{"light", "dark"} {
		app.Post(func() { a.appearance = theme; redraw() })
		app.Advance(20 * time.Millisecond)
		r := app.Find("label:允许 iPhone 连接").Bounds()
		qr := app.Find("label:iPhone 配对二维码").Bounds()
		if r.Origin.X < 166 || qr.Size.Width < 160 || qr.Origin.X+qr.Size.Width > 640 {
			t.Fatalf("%s pairing controls exceed the settings window %v %v", theme, r, qr)
		}
	}
	app.Resize(850, 704)
	app.Press("label:撤销设备 工作 iPhone")
	app.Find("text:撤销后，该设备需要重新配对。")
	app.Press("label:确认撤销")
	if len(h.devices) != 0 {
		t.Fatal("confirming revoke did not remove the device")
	}
	stopCalled := false
	app.Post(func() { a.companion.stopDiscovery = func() { stopCalled = true } })
	app.Press("label:允许 iPhone 连接")
	if a.companion.enabled || !h.closed || !stopCalled || a.companion.invite != "" || len(app.Query("label:配对新设备")) != 0 {
		t.Fatal("turning off did not close pairing and discovery")
	}
	stored, err = newDesktop(s)
	if err != nil || stored.companion.enabled {
		t.Fatal("turning off was not persisted", err)
	}
}
