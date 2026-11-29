package main

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"canvepp/native/internal/nsview"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestNativeTextSink(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("requires the AppKit test host with the staged SDK")
	}
	var input core.Input
	if _, ok := any(&input).(interface {
		SetTextSink(func(core.KeyEvent) bool, func(string, bool))
	}); !ok {
		t.Fatal("run with the staged NSGo TextSink patch")
	}

	var sink nsview.TextSinkHandle
	var events []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		caret := nsview.Rect{X: 21, Y: 32, W: 1, H: 24}
		return nsview.NewSurface(cx, func(c *nsview.Context) {
			nsview.TextSink(c.Key("sink"), &sink, caret, nsview.TextSinkCallbacks{
				OnCommit: func(text string, ime bool) {
					events = append(events, fmt.Sprintf("commit:%s:%t", text, ime))
					caret.X += 20
				},
				OnComposition: func(text string) { events = append(events, "mark:"+text) },
				OnKey: func(key nsview.TextKey) bool {
					events = append(events, modifierNames(key.Mods)+string(key.Key))
					// Unhandled navigation must still stay out of the hidden input.
					return key.Key != nsview.KeyTab && key.Key != nsview.KeyLeft
				},
				OnFocus: func() { events = append(events, "focus") },
				OnBlur:  func() { events = append(events, "blur") },
			}).Label("sink")
		}, nil).Node()
	}, nsgotest.Size(320, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	const field = "label:sink"
	app.Post(sink.Focus)
	app.Settle()
	app.Type(field, "a")
	app.Compose(field, "ni")
	for _, name := range []string{"left", "right", "up", "down", "backspace"} {
		app.Key(name)
	}
	app.Commit(field, "你好")
	app.Compose(field, "shu")
	app.Compose(field, "")
	app.Compose(field, "cancel")
	app.Key("escape")
	app.Compose(field, "keep")
	app.Key("enter")
	app.Type(field, "b")
	keys := []struct{ sent, want string }{
		{"left", "left"}, {"right", "right"}, {"up", "up"}, {"down", "down"},
		{"home", "home"}, {"end", "end"}, {"backspace", "backspace"}, {"delete", "delete"},
		{"enter", "enter"}, {"tab", "tab"}, {"escape", "escape"},
		{"shift+left", "Shift+left"}, {"alt+right", "Alt+right"},
		{"ctrl+alt+shift+home", "Ctrl+Alt+Shift+home"},
		{"mod+b", "主修饰键+b"}, {"mod+i", "主修饰键+i"}, {"mod+z", "主修饰键+z"},
		{"mod+shift+z", "主修饰键+Shift+z"}, {"mod+a", "主修饰键+a"},
		{"mod+c", "主修饰键+c"}, {"mod+x", "主修饰键+x"}, {"mod+v", "主修饰键+v"},
		{"mod+enter", "主修饰键+enter"}, {"shift+tab", "Shift+tab"},
	}
	want := []string{"focus", "commit:a:false", "mark:ni", "mark:", "commit:你好:true", "mark:shu", "mark:",
		"mark:cancel", "mark:", "mark:keep", "mark:", "commit:keep:true", "commit:b:false"}
	for _, key := range keys {
		app.Key(key.sent)
		want = append(want, key.want)
	}
	app.Type(field, "c")
	want = append(want, "commit:c:false", "blur")
	app.Post(sink.Blur)
	app.Settle()
	var got []string
	app.Post(func() { got = slices.Clone(events) })
	app.Settle()
	if !slices.Equal(got, want) {
		t.Fatalf("events = %q\n  want = %q", got, want)
	}
}

func TestNativeNoteSinkScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("requires the AppKit test host")
	}
	for _, size := range []struct{ w, h core.Points }{{1000, 680}, {1440, 900}} {
		for _, dark := range []bool{false, true} {
			name := fmt.Sprintf("%s-%gx%g-dark-%t", runtime.GOOS, size.w, size.h, dark)
			t.Run(name, func(t *testing.T) {
				app := nsgotest.Start(t, probeView, nsgotest.Size(size.w, size.h),
					nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: dark}))
				app.Press("label:聚焦")
				app.Type("label:便签输入", "Canvepp")
				app.Compose("label:便签输入", "nihao")
				app.Screenshot(name)
			})
		}
	}
}
