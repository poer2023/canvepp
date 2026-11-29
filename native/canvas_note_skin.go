package main

import (
	"container/list"
	"math"

	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	noteSkinTileSide   = 64
	noteSkinCacheBytes = 64 << 20
	// All 8 skins × 7 colors × 4 seeds at one appearance fit at once.
	noteSkinSeedBuckets = 4
)

type noteSkinTileKey struct {
	id        skin.ID
	color     string
	dark      bool
	intensity float32
	seed      uint32
	scale     float32
}

type noteSkinTile struct {
	key   noteSkinTileKey
	bytes int
	owner *core.Scope
	image *core.OffscreenImage
}

type noteSkinTiles struct {
	scope *core.Scope
	items map[noteSkinTileKey]*list.Element
	lru   list.List
	bytes int
}

func (cache *noteSkinTiles) tile(p *ui.Painter, key noteSkinTileKey, s skin.Skin) core.ImageSource {
	scope, redraw := p.OffscreenContext()
	if cache.scope != scope {
		*cache = noteSkinTiles{scope: scope, items: make(map[noteSkinTileKey]*list.Element)}
	}
	if pos := cache.items[key]; pos != nil {
		cache.lru.MoveToFront(pos)
		return core.Untracked(scope, pos.Value.(*noteSkinTile).image.Source)
	}

	// Bound the backing dimensions, including on high-DPI displays.
	pixels := min(256, int(math.Ceil(noteSkinTileSide*float64(key.scale))))
	entry := &noteSkinTile{key: key, bytes: 4 * pixels * pixels}
	cache.items[key] = cache.lru.PushFront(entry)
	cache.bytes += entry.bytes
	for cache.bytes > noteSkinCacheBytes {
		last := cache.lru.Back()
		evicted := last.Value.(*noteSkinTile)
		delete(cache.items, evicted.key)
		cache.lru.Remove(last)
		cache.bytes -= evicted.bytes
		if evicted.owner != nil {
			evicted.owner.Dispose()
		}
	}
	// A Canvas.Draw computation disposes what it owns on each repaint.
	// Allocate under a persistent child so eviction can free all resources.
	scope.Post(func() {
		pos := cache.items[key]
		if pos == nil || pos.Value != entry {
			return
		}
		entry.owner = scope.Child()
		entry.owner.Post(func() {
			side := float32(pixels) / key.scale
			size := core.Size{Width: core.Points(side), Height: core.Points(side)}
			params := noteSkinParams(key.color, key.dark, key.intensity, float32(key.seed*997))
			paint := s.Program.Paint(params.Uniforms())
			entry.image = entry.owner.NewOffscreenImage(size, float64(key.scale), func(d *core.Drawing) {
				base := params.Base
				d.SetFillColor(core.RGB(uint32(base.R)<<16|uint32(base.G)<<8|uint32(base.B))).FillRect(0, 0, side, side)
				d.DrawShader(paint, 0, 0, side, side)
			})
			redraw()
		})
	})
	return core.ImageSource{}
}

func (a *desktop) paintCanvasNoteSkin(p *ui.Painter, e *Editor, n Node, rect, viewport ui.Rect, radius float32) bool {
	id := n.noteIdentity()
	var override string
	if e.store != nil {
		note, _ := e.store.Note(id)
		override = note.SkinOverride
	}
	if edit := a.notes.active; edit != nil && edit.placing && edit.node.ID == n.ID {
		override = edit.note.SkinOverride
	}
	s := resolveNoteSkin(override, a.DefaultNoteSkin())
	if s.Program == nil {
		return false
	}
	key := noteSkinTileKey{s.ID, noteSwatch(n.NoteColor).Name, p.Theme().Dark, a.SkinIntensity(), noteSkinSeed(id) % noteSkinSeedBuckets, max(1, p.Scale())}
	source := a.notes.skinTiles.tile(p, key, s)
	if source.Offscreen == nil {
		return false
	}
	paintNoteSkinTile(p, source, rect, viewport, radius, key.scale)
	return true
}

func paintNoteSkinTile(p *ui.Painter, source core.ImageSource, rect, viewport ui.Rect, radius, scale float32) {
	side := float32(source.Size.Width)
	snap := func(value float32) float32 { return float32(math.Floor(float64(value*scale))) / scale }
	x0, y0 := snap(rect.X), snap(rect.Y)
	// Keep tile joins pixel-aligned and skip tiles wholly outside the viewport.
	xStart := int(max(0, viewport.X-x0) / side)
	yStart := int(max(0, viewport.Y-y0) / side)
	right, bottom := min(rect.X+rect.W, viewport.X+viewport.W), min(rect.Y+rect.H, viewport.Y+viewport.H)
	p.Clip(rect, radius, func() {
		for row := yStart; y0+float32(row)*side < bottom; row++ {
			y := y0 + float32(row)*side
			for col := xStart; x0+float32(col)*side < right; col++ {
				x := x0 + float32(col)*side
				draw := func() {
					src := ui.Rect{W: side, H: side}
					if col != 0 || row != 0 {
						src.W = min(side, -snap(x-right))
						src.H = min(side, -snap(y-bottom))
						if col%2 != 0 {
							src.X = side - src.W
						}
						if row%2 != 0 {
							src.Y = side - src.H
						}
					}
					p.ImageSourceRegion(source, src, ui.Rect{X: x + src.X, Y: y + src.Y, W: src.W, H: src.H})
				}
				if row%2 == 0 && col%2 == 0 {
					draw()
					continue
				}
				p.Transform(ui.Transform{ScaleX: 1 - 2*float32(col%2), ScaleY: 1 - 2*float32(row%2)}, x+side/2, y+side/2, draw)
			}
		}
	})
}
