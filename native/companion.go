package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/nsdesk"
	"golang.org/x/image/draw"
)

type companionBackend struct {
	app       *desktop
	ctx       context.Context
	post      func(func())
	dispatch  func([]NativeRun)
	thumbSlot chan struct{}
	boardLogs map[string]boardLogCounts // Accessed on the UI thread.
}

var _ companion.Backend = (*companionBackend)(nil)

func (a *desktop) publishApplication(fn func()) {
	if a.win == nil {
		return
	}
	scope := nsdesk.ApplicationScope()
	if scope == nil {
		a.publish(fn)
		return
	}
	scope.Post(func() {
		fn()
		if a.win != nil {
			a.win.Invalidate()
		}
	})
}

func companionProblem(status int, msg string) error {
	return &companion.Problem{Status: status, Message: msg}
}

func companionUnavailable() error {
	return companionProblem(http.StatusServiceUnavailable, "电脑端暂时不可用")
}

// Use the app scope, whose event loop also services a workspace hidden in
// the tray. Cancellation can skip work waiting in the UI queue. Once work
// starts, a disconnected caller can recover a committed generation by ID.
func companionOnUI[T any](ctx context.Context, b *companionBackend, fn func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	var zero T
	if err := ctx.Err(); err != nil {
		companionLog("request canceled before UI err=%s", companion.ErrorReason(err))
		return zero, err
	}
	if err := b.ctx.Err(); err != nil {
		companionLog("backend unavailable err=%s", companion.ErrorReason(err))
		return zero, companionUnavailable()
	}
	out := make(chan result, 1)
	b.post(func() {
		if ctx.Err() != nil || b.ctx.Err() != nil {
			return
		}
		if b.app.closing || b.app.closed {
			companionLog("backend unavailable closing=%t closed=%t", b.app.closing, b.app.closed)
			out <- result{err: companionUnavailable()}
			return
		}
		v, err := fn()
		out <- result{v, err}
	})
	select {
	case r := <-out:
		return r.value, r.err
	case <-b.ctx.Done():
		companionLog("backend stopped while waiting for UI err=%s", companion.ErrorReason(b.ctx.Err()))
		return zero, companionUnavailable()
	case <-ctx.Done():
		companionLog("request ended while waiting for UI err=%s", companion.ErrorReason(ctx.Err()))
		return zero, ctx.Err()
	}
}

func (a *desktop) companionEvent(kind, project string) {
	if host := a.companion.host; host != nil {
		host.Broadcast(companion.Event{Type: kind, ProjectID: project})
	}
}

func (a *desktop) companionCanvasChanged(e *Editor) {
	if e.Project.DeletedAt == "" {
		a.companionEvent("board", e.Project.ID)
		a.companionSelectionChanged(e)
	}
}

func (a *desktop) companionSelectionChanged(e *Editor) {
	c := &a.companion
	if c.host == nil || e.Project.DeletedAt != "" {
		return
	}
	id := e.Project.ID
	current := companionSelection(e).References
	if !slices.Equal(current, c.selections[id]) {
		c.selections[id] = current
		a.companionEvent("selection", id)
	}
}

func companionSelection(e *Editor) companion.Selection {
	s := companion.Selection{ProjectID: e.Project.ID, References: []companion.Reference{}}
	for _, id := range e.selectionOrder {
		if n := e.Node(id); e.Selection[id] && n != nil && n.isImage() && n.Asset != "" {
			if asset, ok := e.Assets[n.Asset]; ok && asset.ProjectID == e.Project.ID {
				s.References = append(s.References, companion.Reference{NodeID: id, AssetVersionID: n.Asset})
			}
		}
	}
	return s
}

func (b *companionBackend) Projects(ctx context.Context) ([]companion.Project, error) {
	return companionOnUI(ctx, b, func() ([]companion.Project, error) {
		projects := make([]companion.Project, 0, len(b.app.order))
		for _, id := range b.app.order {
			if e := b.app.editors[id]; e != nil && e.Project.DeletedAt == "" {
				project := companion.Project{ID: id, Name: e.Project.Name, Current: e == b.app.editor}
				for _, n := range e.Project.Graph.Nodes {
					if e.visible(n) {
						project.NodeCount++
					}
				}
				projects = append(projects, project)
			}
		}
		return projects, nil
	})
}

func (a *desktop) companionEditor(id string) (*Editor, error) {
	e := a.editors[id]
	if e == nil || e.Project.DeletedAt != "" {
		return nil, companionProblem(http.StatusNotFound, "画布不存在或已移入回收站")
	}
	return e, nil
}

type boardLogCounts struct{ nodes, images, withAsset int }

func (b *companionBackend) Board(ctx context.Context, id string) (companion.Board, error) {
	return companionOnUI(ctx, b, func() (companion.Board, error) {
		e, err := b.app.companionEditor(id)
		if err != nil {
			return companion.Board{}, err
		}
		board := b.app.companionBoard(e)
		counts := boardLogCounts{nodes: len(board.Nodes)}
		for _, n := range board.Nodes {
			if n.Kind == imageNodeKind {
				counts.images++
				if n.AssetVersionID != "" {
					counts.withAsset++
				}
			}
		}
		if previous, ok := b.boardLogs[id]; !ok || previous != counts {
			if b.boardLogs == nil {
				b.boardLogs = make(map[string]boardLogCounts)
			}
			b.boardLogs[id] = counts
			companionLog("board served project=%s nodes=%d images=%d withAsset=%d emptyAsset=%d",
				companion.DiagnosticID(id), counts.nodes, counts.images, counts.withAsset, counts.images-counts.withAsset)
		}
		return board, nil
	})
}

func (a *desktop) companionBoard(e *Editor) companion.Board {
	p := e.Project
	s := companion.Board{
		Project:           companion.Project{ID: p.ID, Name: p.Name},
		Revision:          p.Revision,
		LayoutRevision:    p.LayoutRevision,
		Selection:         companionSelection(e),
		QualitySelectable: a.funding.Image == apiFunding,
		Nodes:             make([]companion.Node, 0, len(p.Graph.Nodes)),
		Edges:             make([]companion.Edge, 0, len(p.Graph.Edges)),
		Runs:              []companion.Run{},
	}
	s.Defaults = companion.Params{Width: 1024, Height: 1024, Count: 1}
	if s.QualitySelectable {
		s.Defaults.Quality = "high"
	}
	selected := ""
	if len(s.Selection.References) == 1 {
		selected = s.Selection.References[0].NodeID
		n := e.Node(selected)
		params := n.Config.Params
		if params.N >= 1 && params.N <= 4 {
			s.Defaults.Count = params.N
		}
		if s.QualitySelectable && (params.Quality == "low" || params.Quality == "medium") {
			s.Defaults.Quality = params.Quality
		}
	}
	inputs := e.firstImageInputs()
	visible := make(map[string]bool, len(p.Graph.Nodes))
	for _, n := range e.canvasGraphSnapshot().Nodes {
		if !e.visible(n) {
			continue
		}
		visible[n.ID] = true
		r := nodeRect(n, e.Assets)
		item := companion.Node{ID: n.ID, Kind: n.Kind, Name: n.Name, X: r.X, Y: r.Y, Width: r.W, Height: r.H}
		if n.holdsText() {
			resolved := e.resolvedNote(n)
			item.Name, item.Text = resolved.Name, resolved.Config.Text
			if n.isNote() {
				item.NoteColor = noteSwatch(resolved.NoteColor).Name
			}
		} else {
			item.Kind = imageNodeKind
			item.SharpCorners = n.Adobe != nil
			w, h := a.targetPixels(e, &n, inputs)
			// Standalone nodes keep the phone's existing channel-specific defaults.
			if inputs[n.ID] == nil && !validCompanionSize(a.funding.Image, w, h) {
				w, h = 1024, 1024
			}
			item.TargetWidth, item.TargetHeight = w, h
			if n.ID == selected || len(e.Selection) == 1 && e.Selection[n.ID] && inputs[n.ID] != nil {
				s.Defaults.Width, s.Defaults.Height = w, h
			}
			if asset, ok := e.Assets[n.Asset]; ok && asset.ProjectID == p.ID {
				item.AssetVersionID = asset.ID
			}
		}
		s.Nodes = append(s.Nodes, item)
	}
	for _, edge := range p.Graph.Edges {
		if visible[edge.Source] && visible[edge.Target] {
			s.Edges = append(s.Edges, companion.Edge{Source: edge.Source, Target: edge.Target})
		}
	}
	for _, r := range a.runs {
		if r.ProjectID != p.ID {
			continue
		}
		item := companion.Run{ID: r.ID, NodeID: r.NodeID, Status: r.Status}
		if r.Cancelled && item.Status != "succeeded" {
			item.Status = "cancelled"
		}
		switch item.Status {
		case "failed":
			item.Error = "生成失败，可在电脑上查看详情"
		case "unknown":
			item.Error = "生成结果待查询"
		}
		s.Runs = append(s.Runs, item)
	}
	return s
}

func (b *companionBackend) Select(ctx context.Context, s companion.Selection) (companion.Selection, error) {
	return companionOnUI(ctx, b, func() (companion.Selection, error) {
		e, err := b.app.companionEditor(s.ProjectID)
		if err != nil {
			return companion.Selection{}, err
		}
		ids, err := companionReferenceNodes(e, s.References)
		if err != nil {
			return companion.Selection{}, err
		}
		if len(ids) != len(e.Selection) || !slices.Equal(ids, e.selectionOrder) {
			e.selectNodes(false, ids...)
			if e == b.app.editor && b.app.left == "画布" {
				b.app.draftKey = ""
				if b.app.win != nil {
					b.app.win.Invalidate()
				}
			}
		}
		return companionSelection(e), nil
	})
}

func companionReferenceNodes(e *Editor, references []companion.Reference) ([]string, error) {
	if len(references) > 8 {
		return nil, companionProblem(http.StatusBadRequest, "最多选择 8 张参考图片")
	}
	ids := make([]string, 0, len(references))
	for _, ref := range references {
		if ref.NodeID == "" || ref.AssetVersionID == "" || slices.Contains(ids, ref.NodeID) {
			return nil, companionProblem(http.StatusBadRequest, "参考图片缺少版本或重复")
		}
		n := e.Node(ref.NodeID)
		asset, ok := e.Assets[ref.AssetVersionID]
		if n == nil || !n.isImage() || n.Asset != ref.AssetVersionID || !ok || asset.ProjectID != e.Project.ID {
			return nil, companionProblem(http.StatusConflict, "参考图片已被删除或更换版本，请重新选择")
		}
		ids = append(ids, n.ID)
	}
	return ids, nil
}

func validCompanionSize(funding fundingSource, w, h int) bool {
	if w < 64 || h < 64 || w > 8192 || h > 8192 {
		return false
	}
	return funding != apiFunding || apiSize(fmt.Sprintf("%dx%d", w, h)) != "auto"
}

func companionGenerationRequest(e *Editor, funding fundingSource, cmd companion.Command) (generationRequest, error) {
	var req generationRequest
	if cmd.NodeID != "" || strings.TrimSpace(cmd.Prompt) == "" || len(cmd.Prompt) > 32<<10 {
		return req, companionProblem(http.StatusBadRequest, "请输入有效的提示词")
	}
	p := cmd.Params
	if p.Count < 1 || p.Count > 4 {
		return req, companionProblem(http.StatusBadRequest, "生成张数须为 1 至 4 张")
	}
	if !funding.subscription() && funding != apiFunding {
		return req, companionProblem(http.StatusConflict, "请在电脑设置中选择生图额度")
	}
	if !validCompanionSize(funding, p.Width, p.Height) {
		return req, companionProblem(http.StatusBadRequest, "当前生图渠道不支持此尺寸")
	}
	if p.Quality != "" && (funding != apiFunding || p.Quality != "low" && p.Quality != "medium" && p.Quality != "high") {
		return req, companionProblem(http.StatusBadRequest, "当前生图渠道不支持此质量设置")
	}
	ids, err := companionReferenceNodes(e, cmd.References)
	if err != nil {
		return req, err
	}
	for _, ref := range cmd.References {
		asset := e.Assets[ref.AssetVersionID]
		if asset.Bytes > maxImageBytes {
			return req, companionProblem(http.StatusBadRequest, "参考图片超过生成渠道的文件大小限制")
		}
	}
	req = generationRequest{
		ProjectID: cmd.ProjectID, Prompt: cmd.Prompt, Width: p.Width, Height: p.Height,
		Count: p.Count, Quality: p.Quality, References: ids, Batch: cmd.ID, Origin: "mobile",
	}
	if len(ids) == 0 {
		at := Point{}
		for _, n := range e.Project.Graph.Nodes {
			if e.visible(n) {
				r := nodeRect(n, e.Assets)
				at.X = max(at.X, r.X+r.W+120)
			}
		}
		req.Placement = &at
	}
	return req, nil
}

func validCompanionCommandID(id string) bool {
	return id != "" && len(id) <= 128 && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "\x00\r\n")
}

func (b *companionBackend) Execute(ctx context.Context, cmd companion.Command) (companion.Receipt, error) {
	if !validCompanionCommandID(cmd.ID) {
		return companion.Receipt{}, companionProblem(http.StatusBadRequest, "指令编号无效")
	}
	return companionOnUI(ctx, b, func() (companion.Receipt, error) {
		switch cmd.Kind {
		case "generate":
			return b.acceptGeneration(cmd)
		case "focus":
			return b.app.focusCompanionNode(cmd)
		default:
			return companion.Receipt{}, companionProblem(http.StatusBadRequest, "不支持的指令")
		}
	})
}

func (a *desktop) focusCompanionNode(cmd companion.Command) (companion.Receipt, error) {
	if _, _, err := a.store.companionReceipt(cmd.ID); err == nil {
		return companion.Receipt{}, companionProblem(http.StatusConflict, "指令编号已用于不同的内容")
	} else if !errors.Is(err, sql.ErrNoRows) {
		return companion.Receipt{}, companionStorageError(err)
	}
	e, err := a.companionEditor(cmd.ProjectID)
	if err != nil {
		return companion.Receipt{}, err
	}
	n := e.Node(cmd.NodeID)
	if n == nil || !e.visible(*n) {
		return companion.Receipt{}, companionProblem(http.StatusNotFound, "要定位的卡片不存在")
	}
	if len(cmd.References) != 0 || cmd.Prompt != "" || cmd.Params != (companion.Params{}) {
		return companion.Receipt{}, companionProblem(http.StatusBadRequest, "定位指令包含多余参数")
	}
	if a.gesture != "" || a.left == allNotes && a.notes.library != nil {
		return companion.Receipt{}, companionProblem(http.StatusConflict, "请先完成电脑上的编辑或拖动")
	}
	a.chooseSession(e)
	a.selectLocatedCanvasNode(e, n.ID)
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
		a.win.Invalidate()
	}
	return companion.Receipt{CommandID: cmd.ID, Status: "focused"}, nil
}

func (b *companionBackend) acceptGeneration(cmd companion.Command) (companion.Receipt, error) {
	a := b.app
	// JSON encoders can represent an empty reference list as [] or null.
	// All other content, including the order of pinned references, is bound.
	if len(cmd.References) == 0 {
		cmd.References = nil
	}
	fingerprint := digest(encode(cmd))
	receipt, recorded, err := a.store.companionReceipt(cmd.ID)
	switch {
	case err == nil:
		if fingerprint != recorded {
			return companion.Receipt{}, companionProblem(http.StatusConflict, "指令编号已用于不同的内容")
		}
		return receipt, nil
	case !errors.Is(err, sql.ErrNoRows):
		return companion.Receipt{}, companionStorageError(err)
	}
	e, err := a.companionEditor(cmd.ProjectID)
	if err != nil {
		return companion.Receipt{}, err
	}
	if len(e.drag) > 0 {
		return companion.Receipt{}, companionProblem(http.StatusConflict, "电脑正在拖动画布卡片，请稍后重试")
	}
	req, err := companionGenerationRequest(e, a.funding.Image, cmd)
	if err != nil {
		return companion.Receipt{}, err
	}
	for _, ref := range cmd.References {
		path, err := a.store.AssetPath(e.Assets[ref.AssetVersionID])
		if err == nil {
			info, statErr := os.Stat(path)
			if statErr == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxImageBytes {
				continue
			}
		}
		return companion.Receipt{}, companionProblem(http.StatusConflict, "参考图片文件已不可用，请重新选择")
	}
	plan, err := a.planGeneration(req)
	if err != nil {
		return companion.Receipt{}, companionProblem(http.StatusConflict, err.Error())
	}
	receipt = companion.Receipt{CommandID: cmd.ID, Status: "accepted"}
	for _, r := range plan.runs {
		receipt.RunIDs = append(receipt.RunIDs, r.ID)
	}
	// Stage the edit through the same graph and history path the desktop
	// uses. Only publish the result after the graph, runs and ID commit.
	project := e.Project
	project.Graph = e.canvasGraphSnapshot()
	staged := newEditor(project, nil, nil)
	staged.Do(plan.edit)
	snap := e.saveSnapshot(staged.Project)
	commit := func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO companion_commands VALUES(?,?,?)", cmd.ID, fingerprint, string(encode(receipt))); err != nil {
			return err
		}
		return queueRuns(tx, plan.runs)
	}
	if err = a.saveCompanionGeneration(snap, staged.Events, commit); err != nil {
		return companion.Receipt{}, companionStorageError(err)
	}
	e.apply(plan.edit, true)
	e.pushUndo(plan.edit)
	e.redo = nil
	e.Events = append(e.Events, staged.Events...)
	e.Project.Revision, e.Project.UpdatedAt = staged.Project.Revision, staged.Project.UpdatedAt
	a.noteLibraryCanvasRevision++
	a.canvasIndex.ids = nil
	a.onCanvasSaved(e.Project.ID, e.Project.Revision, nil)
	a.trackQueuedGeneration(plan.runs)
	a.companionCanvasChanged(e)
	if a.win != nil {
		a.win.Invalidate()
	}
	b.dispatch(plan.runs)
	return receipt, nil
}

func (a *desktop) saveCompanionGeneration(snap saveSnapshot, events []Operation, commit func(*sql.Tx) error) error {
	q := a.saves
	if q != nil {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.waitLocked()
	}
	if err := snap.saveWith(a.store, events, commit); err != nil {
		return err
	}
	if q != nil {
		delete(q.errors, snap.Project.ID)
	}
	return nil
}

func (r NativeRun) queuedCompanionRun() bool {
	return r.Status == "queued" && !r.Cancelled && r.Origin == "mobile" && r.Batch != ""
}

func (a *desktop) resumeCompanionGeneration() {
	batches := make(map[string][]NativeRun)
	for _, r := range slices.Backward(a.runs) {
		if r.queuedCompanionRun() {
			batches[r.Batch] = append(batches[r.Batch], r)
			a.running[r.ID] = true
		}
	}
	if len(batches) > 0 {
		a.runRevision++
	}
	for _, runs := range batches {
		a.dispatchQueuedGeneration(runs, nil)
	}
}

func (s *Store) companionReceipt(id string) (companion.Receipt, string, error) {
	var receipt companion.Receipt
	var raw, fingerprint string
	err := s.DB.QueryRow("SELECT fingerprint,receipt FROM companion_commands WHERE id=?", id).Scan(&fingerprint, &raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &receipt)
	}
	return receipt, fingerprint, err
}

func companionStorageError(err error) error {
	log.Printf("保存或读取手机生成回执：%v", err)
	return companionProblem(http.StatusInternalServerError, "电脑未能保存或读取生成记录")
}

func (b *companionBackend) Receipt(ctx context.Context, id string) (companion.Receipt, error) {
	if !validCompanionCommandID(id) {
		return companion.Receipt{}, companionProblem(http.StatusBadRequest, "指令编号无效")
	}
	return companionOnUI(ctx, b, func() (companion.Receipt, error) {
		r, _, err := b.app.store.companionReceipt(id)
		if errors.Is(err, sql.ErrNoRows) {
			return r, companionProblem(http.StatusNotFound, "未找到已受理的指令")
		}
		if err != nil {
			return r, companionStorageError(err)
		}
		return r, nil
	})
}

const companionThumbnailSide = 1024
const companionThumbnailLimit = 2 << 20

func (b *companionBackend) Thumbnail(ctx context.Context, project, id string) ([]byte, string, error) {
	started := time.Now()
	asset, err := companionOnUI(ctx, b, func() (Asset, error) {
		e, err := b.app.companionEditor(project)
		if err != nil {
			return Asset{}, err
		}
		// Phones cache by immutable version. Resolve it before the node lookup
		// and only expose versions used by an active image on this canvas.
		if a, ok := e.Assets[id]; ok && a.ProjectID == project {
			for _, n := range e.Project.Graph.Nodes {
				if n.isImage() && n.Asset == id {
					return a, nil
				}
			}
		} else if n := e.Node(id); n != nil && n.isImage() && n.Asset != "" {
			if a, ok := e.Assets[n.Asset]; ok && a.ProjectID == project {
				return a, nil
			}
		}
		return Asset{}, companionProblem(http.StatusNotFound, "这个画布中没有该图片")
	})
	if err != nil {
		logThumbnailFailure(project, id, "lookup", err)
		return nil, "", err
	}
	select {
	case b.thumbSlot <- struct{}{}:
		defer func() { <-b.thumbSlot }()
	case <-b.ctx.Done():
		err = companionUnavailable()
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		logThumbnailFailure(project, id, "lookup", err)
		return nil, "", err
	}
	data, mime, err := b.app.store.companionThumbnail(asset)
	if err != nil {
		return nil, "", companionProblem(http.StatusNotFound, "无法读取此图片的缩略图")
	}
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(data))
	companionLog("thumbnail served project=%s version=%s mime=%s dims=%dx%d bytes=%d dur=%d",
		companion.DiagnosticID(project), companion.DiagnosticID(asset.ID), mime, cfg.Width, cfg.Height, len(data), time.Since(started).Milliseconds())
	return data, mime, nil
}

func logThumbnailFailure(project, version, stage string, err error) {
	companionLog("thumbnail failed project=%s version=%s stage=%s err=%s",
		companion.DiagnosticID(project), companion.DiagnosticID(version), stage, companion.ErrorReason(err))
}

func (s *Store) companionThumbnail(asset Asset) ([]byte, string, error) {
	fail := func(stage string, err error) ([]byte, string, error) {
		logThumbnailFailure(asset.ProjectID, asset.ID, stage, err)
		return nil, "", err
	}
	path, err := s.AssetPath(asset)
	if err != nil {
		return fail("open", err)
	}
	// Restrict symlinks as well as the filename to the local asset directory.
	root, err := os.OpenRoot(filepath.Join(s.Dir, "assets"))
	if err != nil {
		return fail("open", err)
	}
	defer root.Close()
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return fail("open", err)
	}
	defer f.Close()
	source, err := readBoundedFile(f, maxStoredImageBytes)
	if err != nil {
		return fail("read", err)
	}
	if digest(source) != asset.SHA {
		return fail("sha", errors.New("原图校验失败"))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		return fail("decode", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return fail("limit", errors.New("原图超过像素限制"))
	}
	im, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		return fail("decode", err)
	}

	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	var out bytes.Buffer
	for _, side := range [...]int{companionThumbnailSide, 768, 512, 384, 256} {
		scaled := im
		if long := max(w, h); long > side {
			rect := image.Rect(0, 0, max(1, w*side/long), max(1, h*side/long))
			dst := image.NewRGBA(rect)
			draw.BiLinear.Scale(dst, rect, im, im.Bounds(), draw.Src, nil)
			scaled = dst
		}
		if thumbnailOpaque(scaled) {
			for _, quality := range [...]int{85, 75, 65} {
				out.Reset()
				if err := jpeg.Encode(&out, scaled, &jpeg.Options{Quality: quality}); err != nil {
					return fail("encode", err)
				}
				if out.Len() <= companionThumbnailLimit {
					return out.Bytes(), "image/jpeg", nil
				}
			}
		} else {
			out.Reset()
			if err := png.Encode(&out, scaled); err != nil {
				return fail("encode", err)
			}
			if out.Len() <= companionThumbnailLimit {
				return out.Bytes(), "image/png", nil
			}
		}
	}
	return fail("limit", errors.New("缩略图超过大小限制"))
}

func thumbnailOpaque(im image.Image) bool {
	if opaque, ok := im.(interface{ Opaque() bool }); ok {
		return opaque.Opaque()
	}
	bounds := im.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := im.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}
