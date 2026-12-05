package nsview

import (
	"maps"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

type shaderFill struct {
	program  *core.ShaderProgram
	uniforms core.Uniforms
	animate  bool
}

// Shader lays a fragment shader behind its children. A nil program falls back
// to the element's Background. Animated programs receive Time in seconds.
func Shader(c *Context, program *core.ShaderProgram, uniforms core.Uniforms, animate bool) Element {
	return Box(c).ShaderBackground(program, uniforms, animate)
}

// ShaderBackground can change the program of an existing surface without
// remounting its content. Declare it even in the flat configuration.
func (e Element) ShaderBackground(program *core.ShaderProgram, uniforms core.Uniforms, animate bool) Element {
	e.shader = &shaderFill{program, uniforms, animate && !e.context.Preferences().ReduceMotion}
	return e
}

// MaxSkinFrameRate caps animated background skin redraws per second.
const MaxSkinFrameRate = 20

func shaderBackdrop(get func() Element) core.Node {
	type variant struct {
		program *core.ShaderProgram
		animate bool
	}
	return core.Each(func() []variant {
		fill := get().shader
		if fill == nil || fill.program == nil {
			return nil
		}
		return []variant{{fill.program, fill.animate}}
	}, func(v variant) variant { return v }, func(cx *core.Scope, item func() variant, _ func() int) core.Node {
		v := item()
		var clock *core.AnimatedValue
		if v.animate {
			clock = core.NewAnimatedValue(cx, 0)
			timing := core.Timing(clock, 120, core.TimingConfig{Duration: 120 * time.Second})
			cx.StartAnimation(core.AtFrameRate(core.Loop(timing, 0), MaxSkinFrameRate), nil)
		}
		return core.Shader{
			Program: v.program,
			Style: core.Style{
				Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
				PointerEvents: core.PointerEventsNone,
			},
			UniformsFunc: func() core.Uniforms {
				fill := get().shader
				if fill == nil {
					return nil
				}
				if clock == nil {
					return fill.uniforms
				}
				uniforms := make(core.Uniforms, len(fill.uniforms)+1)
				maps.Copy(uniforms, fill.uniforms)
				uniforms["Time"] = clock
				return uniforms
			},
			TestID: "canvepp-shader-fill",
		}
	})
}

// Shader shades a rectangle under the current canvas transform and clip.
// Reuse a program's Paint result while its uniforms stay the same.
func (p *Painter) Shader(r Rect, paint core.ShaderPaint) {
	p.drawing.DrawShader(paint, r.X, r.Y, r.W, r.H)
}
