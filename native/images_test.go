package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestThumbnailTierTable(t *testing.T) {
	square := Asset{Width: 4096, Height: 4096}
	for _, tc := range []struct {
		edge  float32
		ratio float32
		asset Asset
		want  int
	}{
		{240, 1, square, 256},
		{240, 2, square, 512},
		{480, 2, square, 1024},
		{960, 2, square, 2048},
		{4000, 2, square, 2048},
		{960, 2, Asset{Width: 300, Height: 300}, 512},
		{240, 2, Asset{Width: 200, Height: 200}, 256},
		{960, 2, Asset{Width: 60, Height: 40}, 128},
		{240, 2, Asset{}, 512},
		{0, 2, square, 128},
		{1024, 1, square, 1024},
	} {
		if got := thumbnailTier(tc.edge, tc.ratio, tc.asset); got != tc.want {
			t.Fatalf("thumbnailTier(%v, %v, %+v) = %d, want %d", tc.edge, tc.ratio, tc.asset, got, tc.want)
		}
	}
	for from, want := range map[int]int{2048: 1024, 1024: 512, 512: 256, 256: 128, 128: 128} {
		if got := lowerTier(from); got != want {
			t.Fatalf("lowerTier(%d) = %d", from, got)
		}
	}
}

func TestDowngradeTiersSharesBudgetAcrossVisibleSet(t *testing.T) {
	asset := Asset{Width: 8192, Height: 8192}
	make := func(n, tier int) []thumbRequest {
		out := make([]thumbRequest, n)
		for i := range out {
			out[i] = thumbRequest{asset: asset, tier: tier}
		}
		return out
	}
	tiers := func(requests []thumbRequest) (int, bool) {
		same := true
		for _, r := range requests {
			if r.tier != requests[0].tier {
				same = false
			}
		}
		return requests[0].tier, same
	}
	budget := int64(64 << 20)
	// 60 × 1 MB at 512 just over 80% of budget: drop one shared step.
	requests := make(60, 512)
	downgradeTiers(requests, budget)
	if tier, same := tiers(requests); tier != 256 || !same {
		t.Fatalf("expected a shared drop to 256, got %d same=%v", tier, same)
	}
	// 40 × 1 MB already fits.
	requests = make(40, 512)
	downgradeTiers(requests, budget)
	if tier := requests[0].tier; tier != 512 {
		t.Fatalf("unnecessary downgrade to %d", tier)
	}
	// 500 squares settle on the floor tier, about 33 MB.
	requests = make(500, 2048)
	downgradeTiers(requests, budget)
	if tier, same := tiers(requests); tier != 128 || !same {
		t.Fatalf("expected the whole set at 128, got %d same=%v", tier, same)
	}
	// Even a set that cannot fit stays coherent at the floor.
	requests = make(5000, 2048)
	downgradeTiers(requests, budget)
	if tier, same := tiers(requests); tier != 128 || !same {
		t.Fatalf("floor set diverged to %d", tier)
	}
}

// runCache serializes cache access on one goroutine, like the UI thread.
func runCache(s *Store) (*ImageCache, chan func()) {
	ops := make(chan func())
	c := newImageCache(s, func(fn func()) { ops <- fn })
	go func() {
		for fn := range ops {
			fn()
		}
	}()
	return c, ops
}

func waitFor(t *testing.T, ops chan func(), condition func(*ImageCache) bool, c *ImageCache) {
	t.Helper()
	done := make(chan bool, 1)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("cache condition not met")
		case ops <- func() { done <- condition(c) }:
			if <-done {
				return
			}
		}
	}
}

func distinctPNG(i int) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, 8, 6))
	im.SetNRGBA(i%8, i%6, color.NRGBA{R: uint8(i + 1), A: 255})
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}

func TestVisibleSetRequestsOnceAndDrains(t *testing.T) {
	s := testStore(t)
	e := fixture()
	assets := make([]Asset, 200)
	for i := range assets {
		asset, err := s.ImportImage(distinctPNG(i), e.Project.ID, "0", "img.png", "import", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		assets[i] = asset
	}
	c, ops := runCache(s)
	frame := func() {
		c.BeginFrame()
		for _, a := range assets {
			c.Request(a, 128)
		}
	}
	// Requests beyond the worker queue are dropped, so keep issuing frames
	// like the live view does until the whole set is cached.
	for i := 0; i < 400; i++ {
		done := make(chan struct{})
		ops <- func() { frame(); close(done) }
		<-done
		ok := make(chan bool, 1)
		ops <- func() { ok <- len(c.entries) == 200 }
		if <-ok {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	waitFor(t, ops, func(c *ImageCache) bool { return len(c.entries) == 200 }, c)
	// A settled frame issues no new decode work.
	report := make(chan [3]int, 1)
	ops <- func() {
		frame()
		report <- [3]int{len(c.queue), len(c.pending), len(c.entries)}
	}
	got := <-report
	if got[0] != 0 || got[1] != 0 || got[2] != 200 {
		t.Fatalf("settled frame requeued work: %v", got)
	}
}

func TestEvictProtectsEntriesTouchedThisFrame(t *testing.T) {
	s := testStore(t)
	c, ops := runCache(s)
	done := make(chan struct{})
	ops <- func() {
		defer close(done)
		c.budget = 100
		c.BeginFrame()
		oldA, oldB, visible := imageCacheKey{"old-a", 128}, imageCacheKey{"old-b", 128}, imageCacheKey{"visible", 128}
		for _, key := range []imageCacheKey{oldA, visible, oldB} {
			c.tick++
			c.entries[key] = &cachedImage{Weight: 60, Used: c.tick}
			c.bytes += 60
		}
		c.entries[visible].Frame = c.frame
		c.evict(imageCacheKey{"new", 128})
		if c.entries[visible] == nil {
			t.Error("frame-touched entry was evicted")
		}
		if c.entries[oldA] != nil {
			t.Error("oldest untouched entry survived")
		}
		if c.bytes > c.budget+60 {
			t.Errorf("bytes %d over soft budget", c.bytes)
		}
	}
	<-done
}

func TestSmallerTierDecodesFromLargerThumbFile(t *testing.T) {
	s := testStore(t)
	e := fixture()
	asset, err := s.ImportImage(tinyPNG(), e.Project.ID, "0", "img.png", "import", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// A cached 1024 file holds 64×48 pixels; the source is 8×6.
	big := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	var b bytes.Buffer
	_ = png.Encode(&b, big)
	if err := os.WriteFile(filepath.Join(s.Dir, "thumbnails", asset.SHA+"-1024.png"), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	c, ops := runCache(s)
	ops <- func() { c.Request(asset, 256) }
	waitFor(t, ops, func(c *ImageCache) bool { return c.entries[imageKey(asset, 256)] != nil }, c)
	report := make(chan [2]int, 1)
	ops <- func() {
		w, h := c.Get(asset, 256).Size()
		report <- [2]int{w, h}
	}
	if got := <-report; got != [2]int{64, 48} {
		t.Fatalf("smaller tier re-read the original: %v", got)
	}
}
