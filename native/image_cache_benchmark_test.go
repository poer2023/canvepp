package main

import (
	"fmt"
	"testing"

	ui "canvepp/native/internal/nsview"
)

func TestImageCacheTierIdentityAndRelease(t *testing.T) {
	cache := newImageCache(nil, nil)
	defer close(cache.stop)
	original := Asset{ID: "a", SHA: digest([]byte("one"))}
	alias := Asset{ID: "b", SHA: original.SHA}
	full, thumb := &ui.Bitmap{}, &ui.Bitmap{}
	cache.entries[imageKey(original, 0)] = &cachedImage{Bitmap: full, Weight: 24}
	cache.entries[imageKey(original, 128)] = &cachedImage{Bitmap: thumb, Weight: 8}
	cache.bytes = 32
	if cache.Get(alias, 0) != full || cache.Get(alias, 128) != thumb || cache.Get(alias, 256) != nil {
		t.Fatal("cache identity must use content and tier")
	}
	if cache.Get(Asset{SHA: digest([]byte("two"))}, 128) != nil {
		t.Fatal("different content shared a thumbnail")
	}
	cache.Release(alias)
	if cache.Get(original, 0) != nil || cache.Get(original, 128) != thumb || cache.bytes != 8 {
		t.Fatal("releasing an original should preserve thumbnail tiers")
	}
}

func BenchmarkCanvasImageCache(b *testing.B) {
	for _, count := range []int{200, 500} {
		for _, available := range []int{256, 128} {
			b.Run(fmt.Sprintf("%d/request256-hit%d", count, available), func(b *testing.B) {
				cache := newImageCache(nil, nil)
				defer close(cache.stop)
				a := desktop{images: cache}
				assets := make([]Asset, count)
				bitmap := &ui.Bitmap{}
				for i := range assets {
					asset := Asset{SHA: digest([]byte(fmt.Sprint(i)))}
					assets[i] = asset
					cache.entries[imageKey(asset, available)] = &cachedImage{Bitmap: bitmap}
					if available != 256 {
						cache.pending[imageKey(asset, 256)] = true
					}
				}
				b.ReportAllocs()
				for b.Loop() {
					cache.BeginFrame()
					for _, asset := range assets {
						cache.Request(asset, 256)
						if a.canvasBitmap(asset, 256) != bitmap {
							b.Fatal("missing cached bitmap")
						}
					}
				}
			})
		}
	}
}
