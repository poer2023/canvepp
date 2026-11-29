//go:build !darwin || !cgo

package main

import (
	"image"
	"image/color"
	"image/draw"

	ui "canvepp/native/internal/nsview"
	"golang.org/x/image/vector"
)

func rasterCanvasGrid(bitmap *image.RGBA, count int, pitch, dot, x0, y0 float32, ink, paper ui.Color) {
	background := image.NewUniform(color.NRGBA{R: paper.R, G: paper.G, B: paper.B, A: paper.A})
	draw.Draw(bitmap, bitmap.Bounds(), background, image.Point{}, draw.Src)
	pattern := vector.NewRasterizer(bitmap.Rect.Dx(), bitmap.Rect.Dy())
	r, tangent := dot/2, .55228475*dot/2
	for y := range count {
		for x := range count {
			cx, cy := x0+float32(x)*pitch+r, y0+float32(y)*pitch+r
			pattern.MoveTo(cx+r, cy)
			pattern.CubeTo(cx+r, cy+tangent, cx+tangent, cy+r, cx, cy+r)
			pattern.CubeTo(cx-tangent, cy+r, cx-r, cy+tangent, cx-r, cy)
			pattern.CubeTo(cx-r, cy-tangent, cx-tangent, cy-r, cx, cy-r)
			pattern.CubeTo(cx+tangent, cy-r, cx+r, cy-tangent, cx+r, cy)
			pattern.ClosePath()
		}
	}
	foreground := image.NewUniform(color.NRGBA{R: ink.R, G: ink.G, B: ink.B, A: ink.A})
	pattern.Draw(bitmap, bitmap.Bounds(), foreground, image.Point{})
}
