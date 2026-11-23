package main

import (
	"math"
	"testing"
)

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
