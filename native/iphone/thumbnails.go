package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	_ "golang.org/x/image/webp"
)

const (
	thumbnailWorkers     = 6
	thumbnailEntries     = 128
	thumbnailLimit       = 2 << 20
	thumbnailMaxSide     = 2048
	thumbnailPixelBudget = 96 << 20
	thumbnailRetryDelay  = 5 * time.Second
	visibleThumbs        = 64
)

type thumbnailKey struct{ project, version string }
type thumbnail struct {
	source     core.ImageSource
	touched    uint64
	retryAt    time.Time
	pixelBytes int64
}

func hasImageSource(src core.ImageSource) bool {
	return (src.Pixels != nil || len(src.Data) > 0) && src.Size.Width > 0 && src.Size.Height > 0
}

func (t thumbnail) ready() bool { return hasImageSource(t.source) }

func decodeThumbnailSource(data []byte) (core.ImageSource, string, int, int, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return core.ImageSource{}, "", 0, 0, err
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 || w > thumbnailMaxSide || h > thumbnailMaxSide || w*h > 4_194_304 {
		return core.ImageSource{}, "", 0, 0, errors.New("thumbnail dimensions out of bounds")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return core.ImageSource{}, "", 0, 0, err
	}
	rect := image.Rect(0, 0, w, h)
	if im.Bounds().Size() != rect.Size() {
		return core.ImageSource{}, "", 0, 0, errors.New("thumbnail dimensions changed during decode")
	}
	rgba, ok := im.(*image.RGBA)
	if !ok || rgba.Rect != rect || rgba.Stride != 4*w || len(rgba.Pix) != 4*w*h {
		rgba = image.NewRGBA(rect)
		draw.Draw(rgba, rect, im, im.Bounds().Min, draw.Src)
	}
	return core.ImageSource{Pixels: rgba, Size: core.Size{Width: core.Points(w), Height: core.Points(h)}}, format, w, h, nil
}

type thumbnailCache struct {
	files      map[thumbnailKey]thumbnail
	fetches    map[thumbnailKey]bool
	totalBytes int64
	changed    *core.Signal[uint64]
	clock      uint64
	wakeQueued bool
	wake       func() bool
	retry      func() bool
	desired    []thumbnailKey
	loaded     map[thumbnailKey]bool
	emptyLog   string
}

func (t *thumbnailCache) init(cx *core.Scope) {
	t.changed = core.NewSignal(cx, uint64(0))
	t.clear()
}

func (t *thumbnailCache) clear() {
	t.disconnect()
	t.files = make(map[thumbnailKey]thumbnail)
	t.totalBytes = 0
	t.invalidate()
}

func (t *thumbnailCache) disconnect() {
	t.wakeQueued = false
	if t.wake != nil {
		t.wake()
		t.wake = nil
	}
	if t.retry != nil {
		t.retry()
		t.retry = nil
	}
	t.fetches = make(map[thumbnailKey]bool)
	t.desired, t.loaded, t.emptyLog = nil, nil, ""
}

func (t *thumbnailCache) invalidate() {
	t.changed.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *phone) scheduleThumbnails() {
	l, t := a.link, &a.thumbs
	if l == nil || l.client == nil || t.wakeQueued || t.wake != nil {
		return
	}
	// Mounts and input callbacks can run inside a cancellable view scope.
	// Post to the app scope before arming the shared debounce.
	t.wakeQueued = true
	a.cx.Post(func() {
		if a.link != l {
			return
		}
		t.wakeQueued = false
		t.wake = a.cx.AfterFunc(60*time.Millisecond, func() {
			t.wake = nil
			a.fetchThumbnails()
		})
	})
}

type thumbCandidate struct {
	version  string
	visible  bool
	distance float64
}

func desiredThumbs(s *boardSession) []thumbnailKey {
	var keys []thumbnailKey
	add := func(version string) {
		key := thumbnailKey{s.id, version}
		if version != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	refs := s.draftTarget().References
	for _, ref := range refs[:min(len(refs), 8)] {
		add(ref.AssetVersionID)
	}
	board := s.board.GetUntracked()
	if board == nil {
		return keys
	}
	v, size := s.view.GetUntracked(), s.size
	if size.Width <= 0 || size.Height <= 0 {
		limit := len(keys) + 16
		for _, n := range board.Nodes {
			if validGeometry(n) && n.Kind != "note" && n.Kind != "text" {
				add(n.AssetVersionID)
				if len(keys) >= limit {
					break
				}
			}
		}
		return keys
	}
	if v.Zoom == 0 {
		v = fitViewport(board, size)
	}
	var candidates []thumbCandidate
	for _, n := range board.Nodes {
		if n.AssetVersionID == "" || !validGeometry(n) || n.Kind == "note" || n.Kind == "text" {
			continue
		}
		b := v.node(n, size)
		onscreen := b.within(size)
		if onscreen && (b.w < 2 || b.h < 2) {
			continue
		}
		x := float64(b.x + b.w/2 - float32(size.Width)/2)
		y := float64(b.y + b.h/2 - float32(size.Height)/2)
		candidates = append(candidates, thumbCandidate{n.AssetVersionID, onscreen, x*x + y*y})
	}
	slices.SortStableFunc(candidates, func(i, j thumbCandidate) int {
		if i.visible != j.visible {
			if i.visible {
				return -1
			}
			return 1
		}
		return cmp.Compare(i.distance, j.distance)
	})
	for _, candidate := range candidates {
		if len(keys) >= visibleThumbs {
			break
		}
		add(candidate.version)
	}
	return keys
}

func boardAssetCount(board *companion.Board) int {
	count := 0
	if board != nil {
		for _, n := range board.Nodes {
			if n.AssetVersionID != "" {
				count++
			}
		}
	}
	return count
}

func (a *phone) fetchThumbnails() {
	l := a.link
	s := a.boards[a.active.GetUntracked()]
	if l == nil || l.client == nil || s == nil {
		return
	}
	t := &a.thumbs
	keys := desiredThumbs(s)
	if !slices.Equal(keys, t.desired) {
		t.desired = keys
		// A board can exceed the pixel budget. Attempt each version once per
		// desired set so completion and eviction cannot trigger a fetch loop.
		t.loaded = make(map[thumbnailKey]bool)
	}
	t.clock += uint64(len(keys)) + 1
	now := a.cx.Now()
	var nextRetry time.Time
	started, cached := 0, 0
	for rank, key := range keys {
		if f, ok := t.files[key]; ok {
			f.touched = t.clock - uint64(rank)
			t.files[key] = f
			if f.ready() {
				t.loaded[key] = true
				cached++
				continue
			}
			if f.retryAt.After(now) {
				if nextRetry.IsZero() || f.retryAt.Before(nextRetry) {
					nextRetry = f.retryAt
				}
				continue
			}
		}
		if !t.loaded[key] && !t.fetches[key] && len(t.fetches) < thumbnailWorkers {
			t.fetches[key] = true
			started++
			go a.loadThumbnail(l, key)
		}
	}
	a.armThumbnailRetry(nextRetry)
	if started > 0 || len(keys) == 0 && t.emptyLog != s.id && boardAssetCount(s.board.GetUntracked()) > 0 {
		a.diagf("thumbs fetch project=%s desired=%d started=%d cached=%d inflight=%d size=%.0fx%.0f zoom=%.3f",
			companion.DiagnosticID(s.id), len(keys), started, cached, len(t.fetches), s.size.Width, s.size.Height, s.view.GetUntracked().Zoom)
		if len(keys) == 0 {
			t.emptyLog = s.id
		}
	}
	if len(keys) > 0 {
		t.emptyLog = ""
	}
}

func (a *phone) armThumbnailRetry(at time.Time) {
	t := &a.thumbs
	if t.retry != nil {
		t.retry()
		t.retry = nil
	}
	if !at.IsZero() {
		t.retry = a.cx.AfterFunc(at.Sub(a.cx.Now()), func() {
			t.retry = nil
			a.fetchThumbnails()
		})
	}
}

func (a *phone) loadThumbnail(l *liveLink, key thumbnailKey) {
	ctx, stop := context.WithTimeout(l.ctx, 9*time.Second)
	defer stop()
	data, _, requestErr := l.client.Thumbnail(ctx, key.project, key.version)
	var src core.ImageSource
	var format string
	var w, h int
	stage, err := "http", requestErr
	if err == nil {
		if len(data) > thumbnailLimit {
			stage, err = "limit", errors.New("thumbnail exceeds byte limit")
		} else {
			stage = "decode"
			src, format, w, h, err = decodeThumbnailSource(data)
		}
	}
	a.cx.Post(func() {
		if a.link != l {
			return
		}
		project, version := companion.DiagnosticID(key.project), companion.DiagnosticID(key.version)
		if err == nil {
			a.diagf("thumb ok project=%s version=%s fmt=%s dims=%dx%d bytes=%d", project, version, format, w, h, len(data))
		} else {
			a.diagf("thumb failed project=%s version=%s stage=%s bytes=%d err=%s", project, version, stage, len(data), companion.ErrorReason(err))
		}
		if lostAccess(requestErr) {
			a.linkFailed(l, requestErr, 0)
			return
		}
		t := &a.thumbs
		delete(t.fetches, key)
		next := thumbnail{source: src}
		rank := slices.Index(t.desired, key)
		if rank >= 0 {
			next.touched = t.clock - uint64(rank)
		}
		if src.Pixels != nil {
			next.pixelBytes = int64(len(src.Pixels.Pix))
			if rank >= 0 {
				t.loaded[key] = true
			}
		} else {
			next.retryAt = a.cx.Now().Add(thumbnailRetryDelay)
		}
		t.totalBytes += next.pixelBytes - t.files[key].pixelBytes
		t.files[key] = next
		t.evict()
		t.invalidate()
		a.scheduleThumbnails()
	})
}

func (t *thumbnailCache) evict() {
	for len(t.files) > thumbnailEntries || t.totalBytes > thumbnailPixelBudget {
		var victim thumbnailKey
		oldest := t.clock + 1
		for key, thumb := range t.files {
			if thumb.touched < oldest {
				victim, oldest = key, thumb.touched
			}
		}
		t.totalBytes -= t.files[victim].pixelBytes
		delete(t.files, victim)
	}
}
