package nsview

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestFileDropsReachTheDeclaredSurface(t *testing.T) {
	var canvas, assistant []string
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			c.Root().Row()
			area := Box(c.Key("canvas")).Label("Canvas surface").FillHeight().Width(160)
			canvas = append(canvas, area.DroppedFiles()...)
			Box(c.Key("assistant")).Label("Assistant attachments").FillHeight().Width(160)
		}, func(paths []string) {
			assistant = append(assistant, paths...)
		}).Node()
	}, nsgotest.Size(360, 200))

	app.DropFiles("label:Canvas surface", "file:///C:/Canvepp/picture%20A.png", "https://example.test/image.png")
	app.DropFiles("label:Assistant attachments", "file:///C:/Canvepp/notes.txt")
	if len(canvas) != 1 || filepath.Base(canvas[0]) != "picture A.png" || len(assistant) != 1 ||
		filepath.Base(assistant[0]) != "notes.txt" || slices.Equal(canvas, assistant) {
		t.Fatalf("drop routed to the wrong surface: canvas=%v assistant=%v", canvas, assistant)
	}
}
