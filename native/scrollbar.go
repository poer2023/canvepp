package main

import (
	"time"

	ui "canvepp/native/internal/nsview"
)

const thumbWidth float32 = 2
const thumbEdge float32 = 10
const scrollIdle = 650 * time.Millisecond

func thinScroll(e ui.Element, position *ui.ScrollState) ui.Element {
	if position != nil {
		e.TrackScroll(position)
	}
	return e.ThinScrollbar(thumbWidth, thumbEdge, scrollIdle)
}
