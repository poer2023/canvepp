package nsview

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTextSinkHeadless(t *testing.T) {
	var sink TextSinkHandle
	var events []string
	var caret = Rect{X: 31, Y: 38, W: 2, H: 24}
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return NewSurface(scope, func(c *Context) {
			TextSink(c.Key("sink"), &sink, caret, TextSinkCallbacks{
				OnCommit: func(text string, ime bool) {
					events = append(events, fmt.Sprintf("commit:%s:%t", text, ime))
					caret.X += 14
				},
				OnPaste: func(text string) { events = append(events, "paste:"+text) },
				OnFocus: func() { events = append(events, "focus") },
				OnBlur:  func() { events = append(events, "blur") },
			}).Label("sink")
		}, nil).Node()
	}, nsgotest.Size(240, 160))
	const field = "label:sink"
	original := app.Find(field)
	app.Post(sink.Focus)
	app.Type(field, "a")
	// Headless Type models an edit to a regular field. PasteReport must
	// leave that model alone in both SDK variants.
	beforePaste := app.Find(field).Text
	app.Paste(field, core.PasteEvent{Text: "粘贴\n二行"})
	current := app.Find(field)
	if current.ID != original.ID || current.Bounds().Origin.X != 45 || !current.Focused {
		t.Fatalf("moved input: id=%v, bounds=%v, focused=%t", current.ID, current.Bounds(), current.Focused)
	}
	if current.Text != beforePaste {
		t.Errorf("paste changed the native value: before %q, after %q", beforePaste, current.Text)
	}
	app.Post(sink.Blur)
	app.Settle()
	want := []string{"focus", "commit:a:false", "paste:粘贴\n二行", "blur"}
	if !slices.Equal(events, want) {
		t.Errorf("events = %q, want %q", events, want)
	}
}

func TestTextSinkFallbackComposition(t *testing.T) {
	var events []string
	s := textSinkFallback{
		commit: func(text string, ime bool) {
			if text != "" {
				events = append(events, fmt.Sprintf("commit:%s:%t", text, ime))
			}
		},
		composition: func(text string) { events = append(events, "mark:"+text) },
	}
	s.changed("a")
	s.composed(core.Composition{Composing: true, Text: "ni"})
	s.changed("ni")
	s.composed(core.Composition{Composing: true, Text: "ni hao"})
	s.changed("ni hao")
	s.changed("你好")
	s.composed(core.Composition{})
	s.changed("b")
	s.composed(core.Composition{Composing: true, Text: "qi"})
	s.changed("qi")
	s.composed(core.Composition{})
	want := []string{"commit:a:false", "mark:ni", "mark:ni hao", "mark:", "commit:你好:true", "commit:b:false", "mark:qi", "mark:"}
	if !slices.Equal(events, want) {
		t.Errorf("events = %q, want %q", events, want)
	}
}
