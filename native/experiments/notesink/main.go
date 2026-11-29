// notesink is an isolated native input probe with an in-memory document.
package main

import (
	"flag"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"canvepp/native/internal/nsview"
)

const (
	inset    = 20
	fontSize = 18
	line     = 28
	logWidth = 300
)

type probe struct {
	sink       nsview.TextSinkHandle
	origin     nsview.Point
	text, mark string
	focused    bool
	events     []string
}

func main() {
	wide := flag.Bool("wide", false, "open at 1440 × 900")
	dark := flag.Bool("dark", false, "use dark appearance")
	flag.Parse()
	width, height := core.Points(1000), core.Points(680)
	if *wide {
		width, height = 1440, 900
	}
	appearance := core.AppearanceLight
	if *dark {
		appearance = core.AppearanceDark
	}
	nsgo.Run(func(app *core.Scope) {
		desktop.OpenWindow(app, desktop.WindowOptions{
			Title: "Canvepp · 便签输入验证", Width: width, Height: height,
		}, probeView)
	}, nsgo.Appearance(appearance), nsgo.InstanceKey("canvepp-notesink"))
}

func probeView(scope *core.Scope) core.Node {
	p := probe{origin: nsview.Point{X: inset, Y: inset}}
	return nsview.NewSurface(scope, p.view, nil).Node()
}

func (p *probe) log(format string, args ...any) {
	event := fmt.Sprintf(format, args...)
	fmt.Println(event)
	if len(p.events) == 80 {
		copy(p.events, p.events[1:])
		p.events = p.events[:79]
	}
	p.events = append(p.events, event)
}

func (p *probe) callbacks() nsview.TextSinkCallbacks {
	return nsview.TextSinkCallbacks{
		OnCommit: func(text string, fromIME bool) {
			p.text += text
			p.log("提交 %q  IME=%t", text, fromIME)
		},
		OnComposition: func(text string) {
			p.mark = text
			p.log("组字 %q", text)
		},
		OnPaste: func(text string) {
			p.text += text
			p.log("粘贴 %q", text)
		},
		OnKey: func(key nsview.TextKey) bool {
			p.log("按键 %s%s  重复=%t", modifierNames(key.Mods), key.Key, key.Repeat)
			switch {
			case key.Key == nsview.KeyV && key.Mods == nsview.Cmd:
				return false // The sink reports the native paste separately.
			case key.Key == nsview.KeyEnter && key.Mods == 0:
				p.text += "\n"
			case key.Key == nsview.KeyBackspace && key.Mods == 0 && p.text != "":
				_, size := utf8.DecodeLastRuneInString(p.text)
				p.text = p.text[:len(p.text)-size]
			}
			return true
		},
		OnFocus: func() { p.focused = true; p.log("聚焦") },
		OnBlur:  func() { p.focused = false; p.log("失焦") },
	}
}

func modifierNames(mods nsview.Modifiers) string {
	var name strings.Builder
	for _, mod := range []struct {
		bit  nsview.Modifiers
		name string
	}{{nsview.Cmd, "主修饰键+"}, {nsview.Ctrl, "Ctrl+"}, {nsview.Alt, "Alt+"}, {nsview.Shift, "Shift+"}} {
		if mods&mod.bit != 0 {
			name.WriteString(mod.name)
		}
	}
	return name.String()
}

func (p *probe) view(c *nsview.Context) {
	theme := c.Theme()
	width, height := c.Size()
	areaWidth := width - logWidth
	areaHeight := height - 52
	c.Root().Background(theme.Background).Column().Children(func() {
		nsview.Row(c).Height(52).Padding(8, inset).Gap(12).AlignItems(nsview.Center).Children(func() {
			nsview.Button(c, "聚焦").Label("聚焦").Padding(4, 8).OnClick(p.sink.Focus)
			nsview.Button(c, "移开焦点").Label("移开焦点").Padding(4, 8).OnClick(p.sink.Blur)
		})
		nsview.Row(c).FillWidth().Grow(1).Children(func() {
			p.canvas(c, areaWidth, areaHeight)
			nsview.Column(c).Width(logWidth).FillHeight().Shrink(0).Background(theme.Surface).Children(func() {
				nsview.Text(c, "输入事件").Bold().Padding(12, inset)
				nsview.Scroll(c).Grow(1).FillWidth().Label("输入事件流").
					ThinScrollbar(2, 8, 600*time.Millisecond).Children(func() {
					nsview.Column(c).Padding(0, inset, 12).Gap(6).Children(func() {
						for i := len(p.events) - 1; i >= 0; i-- {
							nsview.Text(c, p.events[i]).FillWidth().TextColor(theme.Text).FontSize(12)
						}
					})
				})
			})
		})
	})
}

func (p *probe) canvas(c *nsview.Context, width, height float32) {
	theme := c.Theme()
	origin := p.origin
	origin.X = min(origin.X, max(inset, width-inset))
	origin.Y = min(origin.Y, max(inset, height-line))
	rows := strings.Split(p.text, "\n")
	if len(rows) > 1 {
		origin.Y = min(origin.Y+float32(len(rows)-1)*line, max(inset, height-line))
	}
	body := rows[len(rows)-1]
	if len(body) > 1024 {
		start := len(body) - 1024
		for !utf8.RuneStart(body[start]) {
			start++
		}
		body = body[start:]
	}
	measure := func(text string) float32 {
		w, _ := c.MeasureText(0, nsview.Span{Text: text, Size: fontSize})
		return w
	}
	available := max(1, width-origin.X-inset)
	for len(body) > 0 && measure(body) > available {
		_, n := utf8.DecodeRuneInString(body)
		body = body[n:]
	}
	caret := nsview.Rect{X: origin.X + measure(body), Y: origin.Y, W: 1, H: line}
	mark, markWidth := p.mark, measure(p.mark)
	nsview.Box(c.Key("canvas")).Grow(1).FillHeight().Clip().Label("输入区域").
		Cursor(nsview.CursorPointer).HandleInput(func(ev nsview.InputEvent) bool {
		if ev.Kind != nsview.InputPointerDown || ev.Button != 1 {
			return false
		}
		p.origin = nsview.Point{X: max(inset, ev.X), Y: max(inset, ev.Y)}
		p.text = ""
		p.sink.Focus()
		return true
	}).Draw(func(paint *nsview.Painter, _ nsview.Rect) {
		paint.Text(origin.X, origin.Y, body, fontSize, theme.Text)
		if mark != "" {
			paint.Text(caret.X, caret.Y, mark, fontSize, theme.Text)
			paint.Fill(nsview.Rect{X: caret.X, Y: caret.Y + line - 3, W: markWidth, H: 1}, theme.Accent, 0)
		}
		color := theme.TextMuted
		if p.focused {
			color = theme.Accent
		}
		paint.Fill(caret, color, 0)
	}).Children(func() {
		nsview.TextSink(c.Key("sink"), &p.sink, caret, p.callbacks()).Label("便签输入")
	})
}
