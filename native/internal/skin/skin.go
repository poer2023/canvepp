// Package skin provides surface textures shared by workspaces and notes.
package skin

import (
	"math"
	"slices"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

// ID is the persistent identifier of a skin. The zero ID is flat.
type ID string

type Skin struct {
	ID       ID
	Name     string
	Animated bool
	Program  *core.ShaderProgram
}

var registry = []Skin{
	{Name: "扁平"},
	{"paper", "纸张", false, core.MustCompileShader(common + paper)},
	{"grain", "细颗粒", false, core.MustCompileShader(common + grain)},
	{"dots", "点阵", false, core.MustCompileShader(common + dots)},
	{"soft-light", "柔光", false, core.MustCompileShader(common + softLight)},
	{"aurora", "极光", true, core.MustCompileShader(common + aurora)},
	{"fluid", "流体", true, core.MustCompileShader(common + fluid)},
	{"lights", "光点", true, core.MustCompileShader(common + lights)},
	{"caustics", "焦散", true, core.MustCompileShader(common + caustics)},
}

func All() []Skin { return slices.Clone(registry) }

func Lookup(id ID) (Skin, bool) {
	for _, s := range registry {
		if s.ID == id {
			return s, true
		}
	}
	return registry[0], false
}

type Params struct {
	Base, Ink       ui.Color
	Dark            bool
	Intensity, Seed float32
}

// Uniforms returns a fixed frame. An optional platform clock can drive Time
// with a 120-second period. Seed offsets the pattern in local surface points.
func (p Params) Uniforms() core.Uniforms {
	intensity, seed := p.Intensity, p.Seed
	if math.IsNaN(float64(intensity)) {
		intensity = 0
	}
	if math.IsNaN(float64(seed)) || math.IsInf(float64(seed), 0) {
		seed = 0
	}
	rgb := func(c ui.Color) [3]float32 {
		return [3]float32{float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255}
	}
	// Outline each vec3's lanes as a slice for NSGo's uniform encoder.
	base, ink := rgb(p.Base), rgb(p.Ink)
	return core.Uniforms{
		"Base": base[:], "Ink": ink[:], "Dark": p.Dark,
		"Intensity": max(0, min(1, intensity)), "Seed": float32(math.Mod(float64(seed), 4096)),
		"Time": 0.0,
	}
}
