package nsview

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestGridColumnsFollowSurfaceWidth(t *testing.T) {
	var grid GridState
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			GridView(c, &grid, 6, 180, 75, func(index int) {
				Text(c, fmt.Sprintf("Item %d", index))
			}).Fill().Gap(10)
		}, nil).Node()
	}, nsgotest.Size(620, 350))

	bounds := func(i int) core.Bounds {
		return app.Find(fmt.Sprintf("text:Item %d", i)).Bounds()
	}
	if a, b := bounds(0), bounds(2); a.Origin.Y != b.Origin.Y || b.Origin.X <= a.Origin.X {
		t.Fatal("three items should share the first row at 620 points", a, b)
	}
	app.Resize(420, 350)
	if a, b := bounds(0), bounds(2); b.Origin.Y <= a.Origin.Y {
		t.Fatal("the third item should move to a second row at 420 points", a, b)
	}
}
