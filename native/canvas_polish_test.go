package main

import (
	ui "canvepp/native/internal/nsview"
	"testing"
)

func TestImageConnectionsFaceSidesAndAvoidPictures(t *testing.T) {
	for _, boxes := range [][2]ui.Rect{
		{{X: 0, Y: 60, W: 180, H: 240}, {X: 420, Y: 10, W: 240, H: 160}},
		{{X: 420, Y: 10, W: 240, H: 160}, {X: 0, Y: 60, W: 180, H: 240}},
		{{X: 0, Y: 0, W: 180, H: 200}, {X: 0, Y: 280, W: 180, H: 200}},
		{{X: 120, Y: 0, W: 180, H: 200}, {X: 0, Y: 260, W: 180, H: 200}},
		{{X: 0, Y: 0, W: 180, H: 200}, {X: 183, Y: 260, W: 180, H: 200}},
	} {
		s, d := boxes[0], boxes[1]
		route := imageConnection(s, d)
		if route[0][1] != s.Y+s.H/2 || route[3][1] != d.Y+d.H/2 || route[0][1] != route[1][1] || route[2][1] != route[3][1] {
			t.Fatal("connection lost horizontal side tangents", route)
		}
		var buf [257][2]float32
		points := route.points(buf[:0])
		for _, pt := range points {
			for _, box := range boxes {
				if pt[0] > box.X && pt[0] < box.X+box.W && pt[1] > box.Y && pt[1] < box.Y+box.H {
					t.Fatal("curve crosses a picture", pt, box, route)
				}
			}
		}
		if len(points) > len(buf) || !route.visible(ui.Rect{X: -100, Y: -100, W: 1000, H: 1000}) || route.visible(ui.Rect{X: 4000, Y: 4000, W: 100, H: 100}) {
			t.Fatal("unbounded or incorrectly culled path")
		}
		if n := testing.AllocsPerRun(100, func() { imageConnection(s, d).points(buf[:0]) }); n != 0 {
			t.Fatal("routing allocated during pointer movement", n)
		}
	}
}
