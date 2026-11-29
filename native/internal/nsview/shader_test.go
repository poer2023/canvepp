package nsview

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

var testShader = core.MustCompileShader(`package main
var Time float
func Fragment(dst vec4, pos vec2) vec4 {
	return vec4(fract(Time), 0.2, 0.4, 1)
}
`)

func TestShaderViewClockAndChildren(t *testing.T) {
	const selector = "id:canvepp-shader-fill"
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	animate := false
	var renders, paints, presses int
	var surface *Surface
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = NewSurface(scope, func(c *Context) {
			renders++
			Shader(c, testShader, core.Uniforms{"Time": 0.0}, animate).Fill().Children(func() {
				ButtonBase(c).Size(100, 32).Label("Shader child").OnClick(func() { presses++ })
				Box(c).Size(60, 30).Draw(func(*Painter, Rect) { paints++ })
			})
		}, nil)
		return surface.Node()
	}, nsgotest.Size(500, 300), nsgotest.Environment(env))
	app.Advance(250 * time.Millisecond)
	child := app.Find("label:Shader child")
	if b := child.Bounds(); b.Size.Width != 100 || b.Size.Height != 32 {
		t.Fatalf("shader changed child layout: %v", b)
	}
	app.Press("label:Shader child")
	if presses != 1 {
		t.Fatalf("child presses = %d", presses)
	}
	checkIdle := func(name string, moves bool) {
		t.Helper()
		sh := app.Find(selector).Shader
		startRenders, startPaints := renders, paints
		if moves != (len(sh.Nodes) == 1) {
			t.Fatalf("%s: animated lanes = %v", name, sh.Nodes)
		}
		if moves {
			node := sh.Nodes[0].Node
			start := app.AnimatedValue(node)
			app.Advance(2 * time.Second)
			if end := app.AnimatedValue(node); end-start < 1.8 || end-start > 2.2 {
				t.Fatalf("platform clock advanced from %f to %f", start, end)
			}
		} else {
			app.Advance(2 * time.Second)
		}
		t.Logf("%s over 2s: %d Go view renders, %d Go canvas paints", name, renders-startRenders, paints-startPaints)
		if renders != startRenders || paints != startPaints {
			t.Fatalf("%s: idle shader invalidated Go view or canvas", name)
		}
	}
	checkIdle("static", false)
	animate = true
	surface.Invalidate()
	app.Advance(250 * time.Millisecond)
	checkIdle("dynamic", true)
	env.ReduceMotion = true
	app.SetEnvironment(env)
	app.Advance(250 * time.Millisecond)
	checkIdle("reduced motion", false)
	env.ReduceMotion = false
	app.SetEnvironment(env)
	animate = false
	surface.Invalidate()
	app.Advance(250 * time.Millisecond)
	checkIdle("disabled motion", false)
}

func TestPainterShaderUsesCanvasTransformAndClip(t *testing.T) {
	var drawing core.Drawing
	p := &Painter{drawing: &drawing}
	r := Rect{X: 12, Y: 24, W: 48, H: 60}
	p.Transform(Transform{ScaleX: 1.2, ScaleY: 1.2}, r.X, r.Y, func() {
		p.Clip(r, 6, func() { p.Shader(r, testShader.Paint(core.Uniforms{"Time": .25})) })
	})
	clipped, shaded := false, false
	for _, op := range drawing.Ops {
		switch op.Kind {
		case core.DrawClip:
			clipped = true
		case core.DrawShader:
			shaded = clipped && op.X == r.X && op.Y == r.Y && op.W == r.W && op.H == r.H
		}
	}
	if !shaded || !drawing.Shaded() {
		t.Fatal("shader draw did not use the clipped canvas rectangle")
	}
}

func TestShaderKeepsOpaqueControlSurfaces(t *testing.T) {
	base, panel := Hex("#202020"), Hex("#334238")
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			c = c.WithControlBackground(base)
			Shader(c, testShader, nil, false).Fill().Background(base).Children(func() {
				ButtonBase(c).Label("On the skin").Size(100, 32)
				Box(c).Background(panel).Children(func() {
					ButtonBase(c).Label("On a solid panel").Size(100, 32)
				})
			})
		}, nil).Node()
	}, nsgotest.Size(500, 300))
	if got := app.Find("label:On the skin").Style.Background; got != base.native() {
		t.Errorf("control exposed to the skin: background=%v", got)
	}
	if got := app.Find("label:On a solid panel").Style.Background; got != 0 {
		t.Errorf("control obscured its opaque panel: background=%v", got)
	}
}
