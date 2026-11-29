package richtext

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestNativeScreenshots(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	for _, size := range []struct{ w, h core.Points }{{1000, 680}, {1440, 900}} {
		for _, theme := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				var events []string
				app, _, _ := startProbe(t, sample, size.w, size.h, core.OSMacOS, theme == "dark", &events)
				app.Press("text:第二段文字用于检查段间距、换行和光标。")
				app.Find("id:rich-editor-caret")
				app.Screenshot(name)
				app.Key("shift+left")
				app.Find("id:rich-editor-selection")
				app.Key("escape")
				app.Key("mod+enter")
				app.Press("text:编辑器外")
				var captured []string
				app.Post(func() { captured = slices.Clone(events) })
				app.Settle()
				if !slices.Equal(captured, []string{"Focus", "Esc", "Mod+Enter", "Blur"}) {
					t.Fatalf("native host events: %v", captured)
				}
			})
		}
	}
}
