package skin

import (
	"math"
	"testing"

	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

func TestRegistry(t *testing.T) {
	all := All()
	if len(all) != 9 || all[0].ID != "" || all[0].Program != nil || all[0].Animated {
		t.Fatalf("expected flat plus eight programs: %+v", all)
	}
	ids := map[ID]bool{}
	animated := 0
	for i, s := range all {
		if ids[s.ID] || s.Name == "" || i > 0 && s.Program == nil {
			t.Fatalf("invalid entry: %+v", s)
		}
		ids[s.ID] = true
		if got, ok := Lookup(s.ID); !ok || got != s {
			t.Errorf("lookup(%q) = %+v, %v", s.ID, got, ok)
		}
		if s.Animated {
			animated++
		}
	}
	if animated != 4 {
		t.Errorf("animated skins = %d, want 4", animated)
	}
	all[0].Name = "modified"
	if got, ok := Lookup("missing"); ok || got.ID != "" || got.Name != "扁平" {
		t.Fatalf("unknown ID fallback = %+v, %v", got, ok)
	}
}

func TestUniformsNormalizeAndEncode(t *testing.T) {
	p := Params{Base: ui.Hex("#ff8040"), Ink: ui.Hex("#101010"), Dark: true, Intensity: 2, Seed: 13}
	u := p.Uniforms()
	if u["Intensity"] != float32(1) || u["Dark"] != true || u["Time"] != 0.0 || u["Seed"] != float32(13) {
		t.Fatalf("unexpected uniforms: %v", u)
	}
	if rgb := u["Base"].([]float32); len(rgb) != 3 || rgb[0] != 1 || rgb[1] != float32(128)/255 {
		t.Fatalf("invalid base lanes: %v", rgb)
	}
	for _, s := range All()[1:] {
		var draw core.Drawing
		draw.DrawShader(s.Program.Paint(u), 0, 0, 100, 100)
		if len(draw.Ops) != 1 || !draw.Shaded() {
			t.Errorf("%s could not encode a canvas shader rectangle", s.ID)
		}
	}
	p.Intensity, p.Seed = float32(math.NaN()), float32(math.Inf(1))
	if normalized := p.Uniforms(); normalized["Intensity"] != float32(0) || normalized["Seed"] != float32(0) {
		t.Fatalf("nonfinite inputs were preserved: %v", normalized)
	}
}
