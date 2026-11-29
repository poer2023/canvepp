package richtext

import (
	"fmt"
	"math"
	"slices"
	"testing"

	ui "canvepp/native/internal/nsview"
	rich "github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const field = "role:textbox"
const eventText = "text:等待输入"

func startProbe(t testing.TB, source string, width, height core.Points, platform core.OS, dark bool, events *[]string, options ...nsgotest.Option) (*nsgotest.App, *rich.Session, *core.Signal[core.Points]) {
	t.Helper()
	var status *core.Signal[string]
	report := func(event string) {
		status.Set(event)
		if events != nil {
			*events = append(*events, event)
		}
	}
	session, err := newSession(source, report)
	if err != nil {
		t.Fatal(err)
	}
	var zoom *core.Signal[core.Points]
	options = append(options, nsgotest.Size(width, height), nsgotest.Environment(core.Environment{OS: platform, Idiom: core.IdiomDesktop, Dark: dark}))
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		zoom = core.NewSignal(cx, core.Points(1))
		status = core.NewSignal(cx, "等待输入")
		return probeView(cx, session, zoom, status, report, new(rich.Ref))
	}, options...)
	return app, session, zoom
}

func TestHostEmbedAndEvents(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless component and keymap model")
	}
	// The nsview wrapper can frame a backend component. No editor is
	// registered for core.Native, so this is only a component mount request.
	model := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return ui.NewSurface(cx, func(c *ui.Context) {
			ui.Native(c, core.Native{Component: "richeditor", TestID: "native-slot"}).Absolute().Left(40).Top(140).Width(920).Height(508)
		}, nil).Node()
	}, nsgotest.Size(1000, 680))
	slot := model.Find("id:native-slot")
	if slot.Component != "richeditor" || slot.Frame.Origin != (core.Point{X: 40, Y: 140}) || len(slot.Children) != 0 {
		t.Fatalf("unexpected backend mount request: component=%s frame=%+v children=%d", slot.Component, slot.Frame, len(slot.Children))
	}
	for _, platform := range []struct {
		name string
		os   core.OS
	}{{"MacKeys", core.OSMacOS}, {"WindowsKeys", core.OSWindows}} {
		t.Run(platform.name, func(t *testing.T) {
			var events []string
			app, session, _ := startProbe(t, "before", 1000, 680, platform.os, false, &events)
			app.Find(eventText)
			box := app.Find("id:r1-rich").Frame
			if box.Origin != (core.Point{X: 40, Y: 140}) || box.Size != (core.Size{Width: 920, Height: 508}) {
				t.Fatalf("editor frame %+v", box)
			}
			app.Press("text:before")
			app.Key("escape")
			app.Key("mod+enter")
			app.Press("text:编辑器外")
			if !slices.Equal(events, []string{"Focus", "Esc", "Mod+Enter", "Blur"}) || session.Text() != "before" {
				t.Fatalf("events=%v, document=%q", events, session.Text())
			}
			t.Logf("frame=%+v events=%v", box, events)
		})
	}
}

func TestZoomThemeAndTypography(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless layout model")
	}
	for _, size := range []struct{ w, h core.Points }{{1000, 680}, {1440, 900}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%gx%g/dark=%v", size.w, size.h, dark), func(t *testing.T) {
				app, session, zoom := startProbe(t, "# Head\n\nAlpha 画布🌱\n\nBeta `code`", size.w, size.h, core.OSMacOS, dark, nil)
				app.Press("text:Alpha 画布🌱")
				var bodyPos int
				session.State().Doc.Descendants(func(node *rich.Node, at int, _ *rich.Node, _ int) bool {
					if node.Type.Name == "paragraph" && node.TextContent() == "Alpha 画布🌱" {
						bodyPos = at + 1
					}
					return true
				})
				colors := notePalette(dark)
				for _, scale := range zoomLevels {
					app.Post(func() {
						zoom.Set(scale)
						doc := session.State().Doc
						session.Dispatch(session.State().Tr().SetSelection(rich.TextSelectionAt(doc, bodyPos+2, bodyPos+2)))
					})
					app.Settle()
					body := app.Find("text:Alpha 画布🌱")
					second := app.Find("text:Beta code")
					code := app.SpanStyle(`text:"code"`)
					gap := second.Frame.Origin.Y - (body.Frame.Origin.Y + body.Frame.Size.Height)
					if body.TextStyle.Font.Size != 16*scale || body.TextStyle.LineHeight != 24*scale || body.TextStyle.Font.Family != "Georgia" || body.TextStyle.Color != colors.text ||
						app.Find("text:Head").TextStyle.Font.Size != 26*scale || code.Font.Size != 14*scale || code.Font.Family != "Menlo" || code.LineHeight != 24*scale || math.Abs(float64(gap-10*scale)) > 1 {
						t.Fatalf("zoom %g: body=%+v code=%+v gap=%g", scale, body.TextStyle, code, gap)
					}
					caret := app.Find("id:rich-editor-caret")
					where, ok := session.PageCoordsAtPos(bodyPos + 2)
					sink := app.Find(field).Frame.Origin
					pos, hit := session.PosAtPageCoords(where.X, where.Y+where.Height/2)
					if !ok || !hit || pos != bodyPos+2 || math.Abs(float64(caret.Frame.Origin.X+editorLeft)-where.X) > 1 || math.Abs(float64(caret.Frame.Origin.Y+editorTop)-where.Y) > 1 ||
						caret.Frame.Origin != sink || caret.Style.Background != colors.caret {
						t.Fatalf("zoom %g: coords=%+v pos=%d hit=%v caret=%+v sink=%+v", scale, where, pos, hit, caret.Frame, sink)
					}
					app.Key("shift+right")
					selection := app.Find("id:rich-editor-selection")
					if selection.Style.Background != colors.selected || selection.Frame.Size.Width <= 0 {
						t.Fatalf("zoom %g: selection=%+v color=%#x", scale, selection.Frame, selection.Style.Background)
					}
					t.Logf("zoom=%g%% font=%g line=%g gap=%g caret=(%.2f,%.2f) text=%#08x selection=%#08x cursor=%#08x",
						scale*100, body.TextStyle.Font.Size, body.TextStyle.LineHeight, gap, where.X, where.Y, colors.text, colors.selected, colors.caret)
				}
			})
		}
	}
}

func TestSyntheticComposition(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless composition events")
	}
	for _, priorTyping := range []bool{false, true} {
		t.Run(fmt.Sprintf("priorTyping=%v", priorTyping), func(t *testing.T) {
			app, session, _ := startProbe(t, "ab", 1000, 680, core.OSMacOS, false, nil)
			app.Press("text:ab")
			app.Post(func() {
				doc := session.State().Doc
				session.Dispatch(session.State().Tr().SetSelection(rich.TextSelectionAt(doc, 2, 2)))
			})
			app.Settle()
			prefix := "a"
			if priorTyping {
				app.Key("x")
				prefix += "x"
			}
			app.Compose(field, "nihao")
			app.Find("text:" + prefix + "nihaob")
			if session.Text() != prefix+"b" {
				t.Fatalf("composition changed the document: %q", session.Text())
			}
			app.Commit(field, "你好")
			if session.Text() != prefix+"你好b" || rich.UndoDepth(session.State()) != 1 {
				t.Fatalf("commit=%q undo depth=%d", session.Text(), rich.UndoDepth(session.State()))
			}
			app.Key("mod+z")
			if session.Text() != "ab" {
				t.Fatalf("pinned SDK undo behavior changed: %q", session.Text())
			}
			t.Logf("composition stays out of document; commit=%q; one undo=%q", prefix+"你好b", session.Text())
		})
	}
}
