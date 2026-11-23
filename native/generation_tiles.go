package main

import (
	"math"
	"time"

	ui "canvepp/native/internal/nsview"
)

const imageRevealDuration = 560 * time.Millisecond

type imageReveal struct {
	project, asset string
	start, expires time.Time
}

func (a *desktop) beginImageReveal(e *Editor, node, asset string) {
	if a.editor != e || a.left != "画布" || a.images == nil || e.Node(node) == nil {
		return
	}
	if a.imageReveals == nil {
		a.imageReveals = make(map[string]imageReveal)
	}
	a.imageReveals[node] = imageReveal{project: e.Project.ID, asset: asset}
}

func (a *desktop) syncImageReveals(c *ui.Context, view Rect, motion bool) {
	if !motion {
		clear(a.imageReveals)
		return
	}
	e, now := a.editor, c.Now()
	for id, reveal := range a.imageReveals {
		n := e.Node(id)
		if reveal.project != e.Project.ID || n == nil || n.Asset != reveal.asset || !view.Intersects(nodeRect(*n, e.Assets)) {
			delete(a.imageReveals, id)
			continue
		}
		if reveal.expires.IsZero() {
			reveal.expires = now.Add(3 * time.Second)
		}
		if reveal.start.IsZero() && a.canvasBitmap(e.Assets[reveal.asset], e.View.Zoom) != nil {
			reveal.start = now
			reveal.expires = now.Add(imageRevealDuration)
		}
		if left := reveal.expires.Sub(now); left > 0 {
			a.imageReveals[id] = reveal
			c.After(left)
		} else {
			delete(a.imageReveals, id)
		}
	}
}

func (a *desktop) generationMotion(c *ui.Context) bool {
	return !c.Preferences().ReduceMotion && (a.win == nil || a.win.IsVisible() && !a.win.IsMinimized())
}

func paintImageTiles(p *ui.Painter, rect ui.Rect, radius float32, bitmap *ui.Bitmap, reveal float32, motion bool) {
	if min(rect.W, rect.H) < 8 {
		if bitmap == nil {
			p.Fill(rect, p.Theme().Surface, radius)
		}
		return
	}
	phase := float32(0)
	if motion {
		const cycle = 1750 * time.Millisecond
		phase = 2 * math.Pi * float32(p.Now().UnixNano()%int64(cycle)) / float32(cycle)
		if bitmap != nil {
			p.After(time.Second / 45)
		} else {
			p.After(time.Second / 26)
		}
	}
	cell := max(float32(8), min(rect.W, rect.H)/13)
	count := func(size float32) float32 { return max(1, min(24, float32(math.Round(float64(size/cell))))) }
	t := p.Theme()
	ink := t.TextMuted.Mix(ui.Hex("#9aacc5"), .48)
	cols, rows := int(count(rect.W)), int(count(rect.H))
	dx, dy := rect.W/float32(cols), rect.H/float32(rows)
	bw, bh := bitmap.Size()
	w, h := float32(bw), float32(bh)
	scale := float32(1)
	if bw > 0 && bh > 0 {
		scale = min(rect.W/w, rect.H/h)
	}
	p.Clip(rect, radius, func() {
		if bitmap == nil {
			p.Fill(rect, t.Surface, 0)
		}
		for y := 0; y < rows; y++ {
			for x := 0; x < cols; x++ {
				hash := uint32(x)*0x85ebca6b ^ uint32(y)*0x9e3779b9
				hash ^= hash >> 16
				seed := float32(hash&0xffff) / 65535
				wave := .5 + .5*float32(math.Sin(float64(phase+seed*2*math.Pi)))
				opacity := float32(1)
				if bitmap != nil {
					opacity = max(0, min(1, 1-(reveal-.14*seed)/.86))
				}
				side := .58 + (1-opacity)*.42
				area := ui.Rect{X: rect.X + (float32(x)+(1-side)/2)*dx, Y: rect.Y + (float32(y)+(1-side)/2)*dy, W: dx * side, H: dy * side}
				tile := t.Surface.Mix(ink, .15+.36*wave)
				if bitmap != nil {
					px := (dx*(float32(x)+.5) - (rect.W-w*scale)/2) / scale
					py := (dy*(float32(y)+.5) - (rect.H-h*scale)/2) / scale
					if px >= 0 && px < w && py >= 0 && py < h {
						sample := bitmap.ColorAt(int(px), int(py))
						reference := t.Surface.Mix(sample, float32(sample.A)/255)
						progress := max(0, min(1, (reveal-.14*seed)/.43))
						tile = tile.Mix(reference, progress)
					}
				}
				p.Fill(area, tile.Alpha(opacity), min(dx, dy)*.072)
			}
		}
	})
}

func paintGenerationMiniGrid(p *ui.Painter, box ui.Rect, motion bool) {
	paintImageTiles(p, box, 0, nil, -1, motion)
}
