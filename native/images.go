package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"

	ui "canvepp/native/internal/nsview"
	"golang.org/x/image/draw"
)

// Decoded RGBA weight, not file size. Raised once for larger libraries; the
// tier downgrade path keeps the visible set inside this budget anyway.
const imageCacheBudget = 96 << 20

// Discrete thumbnail sizes keep cache keys stable; each asset writes at most
// one file per tier under thumbnails/.
var thumbnailTiers = []int{128, 256, 512, 1024, 2048}

// thumbnailTier picks the smallest tier covering the on-screen long edge,
// capped so it never exceeds the source image's long edge.
func thumbnailTier(screenLongEdge float32, pixelRatio float32, asset Asset) int {
	need := screenLongEdge * pixelRatio
	if source := float32(max(asset.Width, asset.Height)); source > 0 && source < need {
		need = source
	}
	for _, tier := range thumbnailTiers {
		if float32(tier) >= need {
			return tier
		}
	}
	return thumbnailTiers[len(thumbnailTiers)-1]
}

func lowerTier(tier int) int {
	if i := slices.Index(thumbnailTiers, tier); i > 0 {
		return thumbnailTiers[i-1]
	}
	return thumbnailTiers[0]
}

// thumbnailBytes estimates the decoded weight of one tier.
func thumbnailBytes(asset Asset, tier int) int64 {
	w, h := asset.Width, asset.Height
	if w <= 0 || h <= 0 {
		return int64(tier) * int64(tier) * 4
	}
	scale := math.Min(float64(tier)/float64(max(w, h)), 1)
	return int64(math.Ceil(float64(w)*scale)) * int64(math.Ceil(float64(h)*scale)) * 4
}

type cachedImage struct {
	Bitmap *ui.Bitmap
	Weight int64
	Used   uint64
	Frame  uint64
	Err    string
}

type imageCacheKey struct {
	sha  string
	size int
}

func imageKey(a Asset, size int) imageCacheKey { return imageCacheKey{a.SHA, size} }

// Keep the on-disk filename stable without formatting a string on every cache hit.
func (k imageCacheKey) thumbnailName() string { return fmt.Sprintf("%s-%d.png", k.sha, k.size) }

type imageRequest struct {
	Asset   Asset
	Key     imageCacheKey
	Decoded image.Image
}

// Metadata and GPU bitmap ownership stay on the UI thread. Two workers perform
// all reads, validation, decoding and resampling before publishing immutable pixels.
type ImageCache struct {
	store   *Store
	entries map[imageCacheKey]*cachedImage
	pending map[imageCacheKey]bool
	queue   chan imageRequest
	stop    chan struct{}
	tick    uint64
	frame   uint64
	bytes   int64
	budget  int64
	publish func(func())
}

func newImageCache(s *Store, publish func(func())) *ImageCache {
	c := &ImageCache{store: s, entries: map[imageCacheKey]*cachedImage{}, pending: map[imageCacheKey]bool{}, queue: make(chan imageRequest, 64), stop: make(chan struct{}), budget: imageCacheBudget, publish: publish}
	for i := 0; i < 2; i++ {
		go c.worker()
	}
	return c
}

// BeginFrame marks the start of a view commit. Entries touched during the
// frame survive eviction, so a visible set larger than the budget stops
// thrashing instead of blanking cards.
func (c *ImageCache) BeginFrame() { c.frame++ }

func (c *ImageCache) Request(a Asset, size int) {
	c.request(a, size, nil)
}
func (c *ImageCache) request(a Asset, size int, decoded image.Image) {
	k := imageKey(a, size)
	if v := c.entries[k]; v != nil {
		c.tick++
		v.Used, v.Frame = c.tick, c.frame
		return
	}
	if c.pending[k] {
		return
	}
	// Only retain full decoded images when a worker can pick them up promptly.
	if len(c.queue) >= 2 {
		decoded = nil
	}
	select {
	case c.queue <- imageRequest{Asset: a, Key: k, Decoded: decoded}:
		c.pending[k] = true
	default:
	}
}

// Release drops the full-resolution tier of an asset, e.g. when its preview
// closes. Thumbnail tiers stay cached for the canvas.
func (c *ImageCache) Release(a Asset) {
	k := imageKey(a, 0)
	if v := c.entries[k]; v != nil {
		c.bytes -= v.Weight
		delete(c.entries, k)
	}
}

func (c *ImageCache) Get(a Asset, size int) *ui.Bitmap {
	if v := c.entries[imageKey(a, size)]; v != nil {
		c.tick++
		v.Used, v.Frame = c.tick, c.frame
		return v.Bitmap
	}
	return nil
}
func (c *ImageCache) worker() {
	for {
		select {
		case <-c.stop:
			return
		case req := <-c.queue:
			im, writeThumb, err := c.decode(req)
			var bitmap *ui.Bitmap
			var weight int64
			if err == nil {
				bitmap = ui.NewBitmap(im)
				weight = int64(im.Bounds().Dx() * im.Bounds().Dy() * 4)
			}
			c.publish(func() {
				delete(c.pending, req.Key)
				c.tick++
				v := &cachedImage{Bitmap: bitmap, Weight: weight, Used: c.tick, Frame: c.frame}
				if err != nil {
					v.Err = err.Error()
				}
				c.entries[req.Key] = v
				c.bytes += weight
				c.evict(req.Key)
			})
			if writeThumb {
				var buf bytes.Buffer
				if err := png.Encode(&buf, im); err == nil {
					_ = atomicFile(filepath.Join(c.store.Dir, "thumbnails", req.Key.thumbnailName()), buf.Bytes())
				}
			}
		}
	}
}
func (c *ImageCache) evict(keep imageCacheKey) {
	for c.bytes > c.budget && len(c.entries) > 1 {
		var key imageCacheKey
		used := uint64(math.MaxUint64)
		for k, v := range c.entries {
			if k == keep || v.Frame == c.frame {
				continue
			}
			if v.Used < used {
				key = k
				used = v.Used
			}
		}
		if used == math.MaxUint64 {
			return
		}
		c.bytes -= c.entries[key].Weight
		delete(c.entries, key)
	}
}
func (c *ImageCache) decode(r imageRequest) (image.Image, bool, error) {
	im := r.Decoded
	var file string
	if im == nil {
		var err error
		file, err = c.store.AssetPath(r.Asset)
		if err != nil {
			return nil, false, err
		}
		if r.Key.size > 0 {
			thumbs := filepath.Join(c.store.Dir, "thumbnails")
			if b, err := os.ReadFile(filepath.Join(thumbs, r.Key.thumbnailName())); err == nil {
				if cached, err := png.Decode(bytes.NewReader(b)); err == nil {
					return cached, false, nil
				}
			}
			// A larger cached tier is a cheaper source than re-reading and
			// verifying the original.
			for _, tier := range thumbnailTiers {
				if tier <= r.Key.size {
					continue
				}
				b, err := os.ReadFile(filepath.Join(thumbs, imageKey(r.Asset, tier).thumbnailName()))
				if err != nil {
					continue
				}
				bigger, err := png.Decode(bytes.NewReader(b))
				if err != nil {
					continue
				}
				if w, h := bigger.Bounds().Dx(), bigger.Bounds().Dy(); max(w, h) <= r.Key.size {
					return bigger, false, nil
				}
				im = bigger
				break
			}
		}
	}
	if im == nil {
		b, err := readBounded(file, maxStoredImageBytes)
		if err != nil {
			return nil, false, err
		}
		if digest(b) != r.Asset.SHA {
			return nil, false, fmt.Errorf("图片校验失败")
		}
		im, _, err = image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, false, err
		}
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	if r.Key.size > 0 && max(w, h) > r.Key.size {
		scale := float64(r.Key.size) / float64(max(w, h))
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))))
		draw.CatmullRom.Scale(dst, dst.Bounds(), im, im.Bounds(), draw.Src, nil)
		im = dst
	}
	return im, r.Key.size > 0, nil
}
