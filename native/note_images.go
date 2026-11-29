package main

import (
	"bytes"
	"image"
	"strings"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"golang.org/x/image/draw"
)

const (
	noteImageBudget = 32 << 20
	noteImageLimit  = 256
)

type noteImageKey struct {
	note, source string
	tier         int
}

type noteImageEntry struct {
	content noteview.ImageContent
	weight  int64
	used    uint64
}

// noteImages is shared by all note hosts. Only the UI thread accesses
// metadata and cached bitmaps.
type noteImages struct {
	entries             map[noteImageKey]noteImageEntry
	pending             map[noteImageKey]bool
	bytes               int64
	tick                uint64
	version             uint64
	evictions, released uint64
	retryAfter          time.Time
	postResult          func(func())
}

type noteImageView struct {
	resolver     *noteview.ImageResolver
	noteID       string
	width, scale float32
	pixels       float32
	version      uint64
	attrs        []notedoc.ImageAttrs
}

func (a *desktop) noteImageStyle(view *noteImageView, style noteview.Style, id string, width, scale, pixelRatio float32, attrs []notedoc.ImageAttrs) noteview.Style {
	if a.store == nil || id == "" || a.notes.images == nil || len(attrs) == 0 {
		view.attrs = nil
		return style
	}
	cache := a.notes.images
	if !cache.retryAfter.IsZero() && !time.Now().Before(cache.retryAfter) {
		cache.retryAfter = time.Time{}
		cache.version++
	}
	view.attrs = attrs
	if view.resolver == nil || view.noteID != id || view.width != width || view.scale != scale ||
		view.pixels != pixelRatio || view.version != cache.version {
		resolve := noteview.ImageResolver(func(src string) noteview.ImageContent {
			return a.noteImageAtSize(view, id, src)
		})
		view.resolver, view.noteID, view.width, view.scale = &resolve, id, width, scale
		view.pixels, view.version = pixelRatio, cache.version
	}
	style.ResolveImage = view.resolver
	return style
}

func (a *desktop) noteImageAtSize(view *noteImageView, id, src string) noteview.ImageContent {
	c := a.notes.images
	// Intrinsic dimensions and a nearby tier survive a zoom transition
	// while the worker prepares the exact display tier.
	var nearest noteview.ImageContent
	var prior noteImageKey
	for _, tier := range thumbnailTiers {
		key := noteImageKey{id, src, tier}
		if found, ok := c.entries[key]; ok {
			if found.content.Bitmap == nil {
				return found.content
			}
			nearest, prior = found.content, key
		}
	}
	var need float32
	for _, attrs := range view.attrs {
		if attrs.Src != src {
			continue
		}
		w := noteview.ImageDisplayWidth(attrs, view.width, nearest.Width, nearest.Height)
		long := w
		if nearest.Width > 0 {
			long = max(w, w*float32(nearest.Height)/float32(nearest.Width))
		}
		need = max(need, long)
	}
	tier := thumbnailTier(need*view.scale, view.pixels, Asset{Width: nearest.Width, Height: nearest.Height})
	if content := a.resolveNoteImage(noteImageKey{id, src, tier}); content.Bitmap != nil {
		return content
	}
	if nearest.Bitmap != nil {
		return a.resolveNoteImage(prior)
	}
	return noteview.ImageContent{}
}

func (a *desktop) resolveNoteImage(key noteImageKey) noteview.ImageContent {
	c := a.notes.images
	if cached, ok := c.entries[key]; ok {
		c.tick++
		cached.used = c.tick
		c.entries[key] = cached
		return cached.content
	}
	if c.pending[key] || len(c.pending) >= 2 || time.Now().Before(c.retryAfter) {
		return noteview.ImageContent{}
	}
	if file, ok := strings.CutPrefix(key.source, "note-asset:"); !ok {
		return noteview.ImageContent{}
	} else if _, ok := noteAssetName(file); !ok {
		return noteview.ImageContent{}
	}

	c.pending[key] = true
	store := a.store
	go func() {
		content, weight := decodeNoteImage(store, key)
		c.postResult(func() {
			delete(c.pending, key)
			c.put(key, content, weight)
			a.invalidateNoteImages()
		})
	}()
	return noteview.ImageContent{}
}

func (c *noteImages) put(key noteImageKey, content noteview.ImageContent, weight int64) {
	c.tick++
	c.bytes += weight - c.entries[key].weight
	c.entries[key] = noteImageEntry{content, weight, c.tick}
	for c.bytes > noteImageBudget || len(c.entries) > noteImageLimit {
		var oldest noteImageKey
		used := c.tick + 1
		for k, v := range c.entries {
			if v.used < used {
				oldest, used = k, v.used
			}
		}
		c.bytes -= c.entries[oldest].weight
		delete(c.entries, oldest)
		c.evictions++
		c.retryAfter = time.Now().Add(300 * time.Millisecond)
	}
	c.version++
}

func decodeNoteImage(store *Store, key noteImageKey) (noteview.ImageContent, int64) {
	asset, data, err := store.readOwnedNoteAsset(key.note, key.source)
	if err != nil {
		return noteview.ImageContent{}, 0
	}
	im, err := noteThumbnail(data, asset, key.tier)
	if err != nil {
		return noteview.ImageContent{}, 0
	}
	bounds := im.Bounds()
	return noteview.ImageContent{Bitmap: ui.NewBitmap(im), Width: asset.Width, Height: asset.Height}, int64(bounds.Dx()) * int64(bounds.Dy()) * 4
}

func decodeAndScaleNoteThumbnail(data []byte, _ NoteAsset, tier int) (image.Image, error) {
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	if long := max(w, h); long > tier {
		ratio := float64(tier) / float64(long)
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*ratio)), max(1, int(float64(h)*ratio))))
		draw.CatmullRom.Scale(dst, dst.Bounds(), im, im.Bounds(), draw.Src, nil)
		return dst, nil
	}
	return im, nil
}

func (a *desktop) prepareNoteImages(c *ui.Context) {
	if a.store == nil || a.notes.images != nil {
		return
	}
	scope := nsdesk.ApplicationScope()
	testSurface := scope == nil
	if testSurface {
		scope = c.DesktopScope()
	}
	a.notes.images = &noteImages{
		entries: make(map[noteImageKey]noteImageEntry),
		pending: make(map[noteImageKey]bool),
		postResult: func(fn func()) {
			scope.Post(func() {
				if !a.closed {
					fn()
					if testSurface {
						c.Invalidate()
					}
				}
			})
		},
	}
}

func (a *desktop) invalidateNoteImages() {
	c := a.notes.images
	if c.evictions != c.released {
		// Offscreen cards may hold previous layouts. Drop their references to
		// evicted bitmaps even when the cards will not be drawn this frame.
		for _, e := range a.editors {
			for _, entry := range e.noteLayouts {
				if entry.style.ResolveImage != nil {
					entry.layout, entry.cache = nil, noteview.Cache{}
				}
			}
		}
		c.released = c.evictions
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	for id := range a.noteWindows.open {
		a.invalidateNoteWindow(id)
	}
}
