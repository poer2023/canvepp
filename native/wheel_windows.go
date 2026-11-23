package main

// NSGo reports 99 points per Windows mouse wheel notch, including fractional travel.
func canvasWheelNotches(dy float64, _ bool) float64 { return dy / 99 }
