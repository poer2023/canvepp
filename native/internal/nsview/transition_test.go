package nsview

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPaneExitLeavesLayoutAndFocusImmediately(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		reduced bool
	}{{"motion", false}, {"reduced", true}} {
		t.Run(scenario.name, func(t *testing.T) {
			var surface *Surface
			var pane Handle
			open := true
			value := "Draft"
			const duration = 160 * time.Millisecond
			app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
				surface = NewSurface(scope, func(c *Context) {
					Row(c).Fill().Children(func() {
						if open {
							Column(c.Key("pane")).Size(130, 170).Bind(&pane).Label("Drawer").Transition(ElementTransition{
								Enter: &Motion{X: 7, Opacity: .25}, Exit: &Motion{X: -7}, Duration: duration,
							}).Children(func() { TextInput(c, &value).Label("Drawer field").Size(122, 30) })
						}
						Box(c.Key("content")).Label("Content").Grow(1).FillHeight()
					})
				}, nil)
				return surface.Node()
			}, nsgotest.Size(420, 210), nsgotest.Environment(core.Environment{
				OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: scenario.reduced,
			}))
			app.Advance(duration + 20*time.Millisecond)
			app.Focus("label:Drawer field")
			if !app.Find("label:Drawer field").Focused || app.Find("label:Content").Bounds().Origin.X != 130 {
				t.Fatal("fixture did not open next to the focused drawer")
			}
			change := func(value bool) { surface.Update(func() { open = value }); app.Advance(time.Millisecond) }
			leaving := func() Element { return findPane(surface.root.children[0].children, pane.element.path) }
			change(false)
			if app.Find("label:Content").Bounds().Origin.X != 0 || pane.element.state.ref.HoldsFocus() {
				t.Fatal("exiting pane kept its space or its keyboard focus")
			}
			if scenario.reduced {
				if leaving() != nil {
					t.Fatal("reduced motion kept the closed pane")
				}
				return
			}
			app.Advance(55 * time.Millisecond)
			out := leaving()
			if out == nil || !out.leaving || out.style.PointerEvents != core.PointerEventsNone ||
				out.style.Opacity.Value() >= 1 || out.style.Opacity.Value() <= 0 || out.style.Transform.TranslateX >= 0 {
				t.Fatal("pane did not slide and fade as an inert layer")
			}
			if out.nativeStyle().Opacity != out.style.Opacity ||
				out.children[0].nativeStyle().Opacity != out.children[0].style.Opacity {
				t.Fatal("disabling input dimmed the exiting pane before the fade finished")
			}
			alpha := out.style.Opacity.Value()
			change(true)
			if restored := leaving(); restored == nil || restored.leaving ||
				restored.style.Opacity.Value() < alpha-.1 || restored.style.Opacity.Value() > alpha+.2 {
				t.Fatal("reopening jumped away from the exit opacity")
			}
			app.Advance(duration + 20*time.Millisecond)
			if restored := leaving(); restored.style.Opacity.Value() != 1 || restored.style.Transform.TranslateX != 0 {
				t.Fatal("reopened pane did not reach its resting position")
			}
			change(false)
			app.Advance(2 * duration)
			if leaving() != nil || surface.timer != nil {
				t.Fatal("exited pane or frame timer remained live")
			}
		})
	}
}

func TestScrollOffsetsSurviveUnmountAndRespectExplicitReset(t *testing.T) {
	var surface *Surface
	var plain ScrollState
	list := ListState{KeepOffset: true}
	mode := 0
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = NewSurface(scope, func(c *Context) {
			switch mode {
			case 0:
				Scroll(c.Key("scroll")).Label("Scroll").Fill().TrackScroll(&plain).ThinScrollbar(2, 10, 650*time.Millisecond).
					Children(func() { Box(c).Height(1200).Shrink(0).FillWidth() })
			case 1:
				List(c.Key("list"), &list, 40, func(int) { Box(c).Height(42).FillWidth() }).
					Label("List").Fill().ThinScrollbar(2, 10, 650*time.Millisecond)
			}
		}, nil)
		return surface.Node()
	}, nsgotest.Size(420, 280))
	change := func(value int) { surface.Update(func() { mode = value }); app.Advance(18 * time.Millisecond) }
	app.ScrollTo("label:Scroll", core.Point{Y: 336})
	change(1)
	app.ScrollTo("id:List", core.Point{Y: 420})
	change(0)
	if got := app.Find("label:Scroll").Offset.Y; got != 336 {
		t.Fatalf("plain scroll reopened at %v, want 336", got)
	}
	change(1)
	if got := app.Find("id:List").Offset.Y; got != 420 {
		t.Fatalf("virtual list reopened at %v, want 420", got)
	}
	change(2)
	list.ScrollTo(0, Start)
	change(1)
	if got := app.Find("id:List").Offset.Y; got != 0 {
		t.Fatalf("explicit reset reopened at %v, want 0", got)
	}
}
