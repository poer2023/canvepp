package main

import (
	"math"
	"testing"
)

func TestInputPixelsUseDirectSourceAndSavedEdgeOrder(t *testing.T) {
	a := drawerFixture()
	e := a.editor
	asset := e.Assets["a"]
	asset.Width, asset.Height = 1200, 1600
	e.Assets[asset.ID] = asset
	check := func(wantW, wantH int) {
		t.Helper()
		if w, h := a.targetPixels(e, e.Node("2"), e.firstImageInputs()); w != wantW || h != wantH {
			t.Fatalf("target pixels = %dx%d, want %dx%d", w, h, wantW, wantH)
		}
	}
	// Node 2 takes the image of its immediate parent, node 1.
	check(1024, 1024)
	e.Node("1").Asset = ""
	check(1200, 1600)
	e.Node("1").Config.CreationStarted = true // legacy prompt-only draft
	check(1200, 1600)
	e.Node("1").Config.Params.Size = "900x600" // a saved pre-mode custom size
	check(900, 600)
	e.Project.Graph.Edges = append([]Edge{{Source: "0", Target: "2"}}, e.Project.Graph.Edges...)
	check(1200, 1600)
	e.Node("0").Kind = textNodeKind
	check(900, 600)
	e.Project.Graph.Edges = []Edge{{Source: "1", Target: "2"}, {Source: "2", Target: "1"}}
	e.Node("2").Asset = ""
	e.Node("1").Config.Params = defaults()
	check(1024, 1024)
}

func TestLinkedPixelBoundsAndInvalidValues(t *testing.T) {
	for i, r := range ratios {
		for _, width := range []bool{true, false} {
			for _, input := range []float64{1, 64, 1024, 8192, 9000} {
				a := testDesktop()
				a.ratio = i
				a.setPixelDimension(width, input)
				if a.width < 64 || a.width > 8192 || a.height < 64 || a.height > 8192 {
					t.Fatal("linked axis out of bounds", r, width, input, a.width, a.height)
				}
				if math.Abs(a.height-a.width*float64(r.h)/float64(r.w)) > 1.2 {
					t.Fatal("ratio drift", r, a.width, a.height)
				}
			}
		}
	}
	a := testDesktop()
	a.setPixelDimension(true, math.NaN())
	a.setPixelDimension(false, math.Inf(1))
	if a.width != 1024 || a.height != 1024 {
		t.Fatal("nonfinite input damaged dimensions")
	}
}
