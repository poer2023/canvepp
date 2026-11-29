package noteview

import (
	"slices"
	"testing"

	ui "canvepp/native/internal/nsview"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const (
	editorTestSurface = "label:测试容器"
	editorTestField   = "label:" + editorLabel
)

func requireNativeEditorHost(t *testing.T) {
	t.Helper()
	if nsgotest.Target() != "macos" {
		t.Skip("requires the AppKit test host with the staged SDK")
	}
	var input core.Input
	if _, ok := any(&input).(interface {
		SetTextSink(func(core.KeyEvent) bool, func(string, bool))
	}); !ok {
		t.Fatal("run with the staged NSGo TextSink patch")
	}
}

func startEditorHost(t *testing.T, editor *Editor, options ...nsgotest.Option) *nsgotest.App {
	return nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			c.Root().Label("测试容器").Column().Padding(20).Children(func() {
				editor.View(c.Key("editor"), 320, 250, DefaultStyle(c.Theme()))
				ui.Button(c, "移开焦点").OnClick(func() {})
			})
		}, nil).Node()
	}, append([]nsgotest.Option{
		nsgotest.Size(340, 300),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	}, options...)...)
}

func TestNativeEditorInput(t *testing.T) {
	requireNativeEditorHost(t)
	var commits []CommitReason
	e := NewEditor(EditorOptions{OnCommit: func(reason CommitReason) { commits = append(commits, reason) }})
	app := startEditorHost(t, e)
	app.Post(e.Focus)
	app.Settle()

	require := func(want string) {
		t.Helper()
		var got string
		app.Post(func() { got = e.Markdown() })
		app.Settle()
		if got != want {
			t.Fatalf("native Markdown = %q, want %q", got, want)
		}
	}
	app.Key("-")
	app.Key("space")
	app.Type(editorTestField, "task")
	require("- task")
	app.Key("mod+a")
	app.Key("mod+b")
	require("- **task**")
	if field := app.Find(editorTestField); field.Props.Value.Text != "task" || field.Props.Description != "富文本便签的正文" {
		t.Fatalf("native editor accessibility properties: %+v", field.Props)
	}
	app.Key("mod+z")
	require("- task")
	app.Key("mod+shift+z")
	require("- **task**")
	app.Key("mod+a")
	app.Compose(editorTestField, "ni")
	require("- **task**")
	app.Commit(editorTestField, "你")
	require("- **你**")
	app.Key("mod+z")
	require("- **task**")
	app.Key("escape")
	app.PressAt(editorTestSurface, core.Point{X: 50, Y: 30})
	app.Key("mod+enter")
	app.PressAt(editorTestSurface, core.Point{X: 50, Y: 30})
	app.Press("text:移开焦点")
	var got []CommitReason
	app.Post(func() { got = slices.Clone(commits) })
	app.Settle()
	if want := []CommitReason{CommitEscape, CommitShortcut, CommitBlur}; !slices.Equal(got, want) {
		t.Fatalf("native commits = %v, want %v", got, want)
	}
}

func TestEditorPasteCallback(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("synthetic PasteReport is available in the headless test driver")
	}
	var draft string
	e := NewEditor(EditorOptions{OnChange: func(text string) { draft = text }})
	app := startEditorHost(t, e)
	app.Post(e.Focus)
	app.Settle()
	app.Paste(editorTestField, core.PasteEvent{Text: "# outside\n**literal**"})
	if draft != "\\# outside\n\\*\\*literal\\*\\*" {
		t.Fatalf("PasteReport changed the external text: %q", draft)
	}
}

func TestNativeEditorPointer(t *testing.T) {
	requireNativeEditorHost(t)
	var destination string
	e := NewEditor(EditorOptions{
		Markdown:   "- [ ] task\n[site](https://example.com)\nselection",
		OnOpenLink: func(link string) { destination = link },
	})
	app := startEditorHost(t, e)
	app.PressAt(editorTestSurface, core.Point{X: 24, Y: 30})
	var checked bool
	app.Post(func() { checked = e.state.Doc.Blocks[0].Checked })
	app.Settle()
	if !checked {
		t.Fatal("native checkbox click did not toggle")
	}
	app.Key("mod+z")
	app.PressAtWith(editorTestSurface, core.Point{X: 26, Y: 52}, core.Modifiers{Platform: true})
	app.DragAt(editorTestSurface, core.Point{X: 21, Y: 76}, core.Point{X: 100})
	var selected string
	app.Post(func() {
		checked = e.state.Doc.Blocks[0].Checked
		selected = e.state.SelectedDoc().PlainText()
	})
	app.Settle()
	if checked || destination != "https://example.com" || selected != "selection" {
		t.Fatalf("native pointer: checked=%v, opened=%q, selected=%q", checked, destination, selected)
	}
}

func TestNativeEditorZoomCaret(t *testing.T) {
	requireNativeEditorHost(t)
	e := NewEditor(EditorOptions{Markdown: "中文 abc"})
	style := DefaultStyle(ui.LightTheme())
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			e.View(c.Key("editor"), 320, 240, style)
		}, nil).Node()
	}, nsgotest.Size(340, 260), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Post(e.Focus)
	app.Settle()
	for _, scale := range []float32{.25, .5, 1, 2, 4} {
		var caret ui.Rect
		app.Post(func() {
			style.Scale = scale
			e.redraw()
		})
		app.Settle()
		app.Post(func() { caret = e.caretInViewport() })
		app.Settle()
		frame := app.Find(editorTestField).Frame
		if dx, dy := float32(frame.Origin.X)-caret.X*scale, float32(frame.Origin.Y)-caret.Y*scale; dx < -.5 || dx > .5 || dy < -.5 || dy > .5 {
			t.Fatalf("zoom %.0f%%: native input at %v, drawing caret at %+v", scale*100, frame.Origin, caret)
		}
	}
}
