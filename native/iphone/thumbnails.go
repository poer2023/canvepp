package main

import (
	"bytes"
	"context"
	"image/png"
	"slices"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	thumbnailWorkers = 4
	thumbnailEntries = 96
	thumbnailLimit   = 512 << 10
	visibleThumbs    = 36
)

type thumbnailKey struct{ project, version string }

type thumbnail struct {
	source  core.ImageSource
	touched uint64
	retryAt time.Time
}

type thumbnailCache struct {
	files   map[thumbnailKey]thumbnail
	fetches map[thumbnailKey]bool
	changed *core.Signal[uint64]
	clock   uint64
	wake    func() bool
}

func (t *thumbnailCache) init(cx *core.Scope) {
	t.changed = core.NewSignal(cx, uint64(0))
	t.clear()
}

func (t *thumbnailCache) clear() {
	t.disconnect()
	t.files = make(map[thumbnailKey]thumbnail)
	t.invalidate()
}

func (t *thumbnailCache) disconnect() {
	if t.wake != nil {
		t.wake()
		t.wake = nil
	}
	t.fetches = make(map[thumbnailKey]bool)
}

func (t *thumbnailCache) invalidate() {
	t.changed.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *phone) scheduleThumbnails() {
	if a.link == nil || a.link.client == nil || a.thumbs.wake != nil {
		return
	}
	a.thumbs.wake = a.cx.AfterFunc(60*time.Millisecond, func() {
		a.thumbs.wake = nil
		a.fetchThumbnails()
	})
}

type thumbCandidate struct {
	ref      companion.Reference
	distance float64
}

func desiredThumbs(s *boardSession) []thumbnailKey {
	var keys []thumbnailKey
	add := func(ref companion.Reference) {
		if ref.AssetVersionID != "" {
			key := thumbnailKey{s.id, ref.AssetVersionID}
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	refs := s.draftTarget().References
	for _, ref := range refs[:min(len(refs), 8)] {
		add(ref)
	}
	board := s.board.GetUntracked()
	v := s.view.GetUntracked()
	size := s.size
	if board == nil || v.Zoom == 0 || size.Width <= 0 || size.Height <= 0 {
		return keys
	}
	var candidates []thumbCandidate
	for _, n := range board.Nodes {
		if n.AssetVersionID == "" || !validGeometry(n) {
			continue
		}
		b := v.node(n, size)
		if b.w >= 21 && b.h >= 21 && b.within(size) {
			x := b.x + b.w/2 - float32(size.Width)/2
			y := b.y + b.h/2 - float32(size.Height)/2
			candidates = append(candidates, thumbCandidate{
				ref: companion.Reference{NodeID: n.ID, AssetVersionID: n.AssetVersionID}, distance: float64(x*x + y*y),
			})
		}
	}
	slices.SortStableFunc(candidates, func(i, j thumbCandidate) int {
		switch {
		case i.distance < j.distance:
			return -1
		case i.distance > j.distance:
			return 1
		default:
			return 0
		}
	})
	for _, candidate := range candidates[:min(visibleThumbs, len(candidates))] {
		add(candidate.ref)
	}
	return keys
}

func (a *phone) fetchThumbnails() {
	l := a.link
	s := a.boards[a.active.GetUntracked()]
	if l == nil || l.client == nil || s == nil {
		return
	}
	t := &a.thumbs
	keys := desiredThumbs(s)
	t.clock++
	now := time.Now()
	for _, key := range keys {
		if f, ok := t.files[key]; ok {
			f.touched = t.clock
			t.files[key] = f
			if f.retryAt.IsZero() || f.retryAt.After(now) {
				continue
			}
		}
		if !t.fetches[key] && len(t.fetches) < thumbnailWorkers {
			t.fetches[key] = true
			go a.loadThumbnail(l, key)
		}
	}
}

func (a *phone) loadThumbnail(l *liveLink, key thumbnailKey) {
	ctx, stop := context.WithTimeout(l.ctx, 9*time.Second)
	defer stop()
	data, _, err := l.client.Thumbnail(ctx, key.project, key.version)
	var src core.ImageSource
	if err == nil && len(data) <= thumbnailLimit {
		info, decodeErr := png.DecodeConfig(bytes.NewReader(data))
		if decodeErr == nil && info.Width > 0 && info.Height > 0 && info.Width <= 1024 && info.Height <= 1024 {
			src = core.ImageSource{Data: data, Size: core.Size{Width: core.Points(info.Width), Height: core.Points(info.Height)}}
		}
	}
	a.cx.Post(func() {
		if a.link != l {
			return
		}
		if lostAccess(err) {
			a.linkFailed(l, err, 0)
			return
		}
		t := &a.thumbs
		delete(t.fetches, key)
		next := thumbnail{source: src, touched: t.clock}
		if len(src.Data) == 0 {
			next.retryAt = time.Now().Add(10 * time.Second)
		}
		t.files[key] = next
		t.evict()
		t.invalidate()
		a.scheduleThumbnails()
	})
}

func (t *thumbnailCache) evict() {
	if len(t.files) <= thumbnailEntries {
		return
	}
	oldest := t.clock + 1
	var victim thumbnailKey
	for key, thumb := range t.files {
		if thumb.touched < oldest {
			oldest, victim = thumb.touched, key
		}
	}
	delete(t.files, victim)
}
