//go:build !windows

package main

func canvasWheelNotches(dy float64, precise bool) float64 {
	// AppKit delivers wheel lines as 40 points and trackpad travel in
	// individual points. Preserve fractional travel for fine adjustments.
	if precise {
		return dy / 100
	}
	return dy / 40
}
