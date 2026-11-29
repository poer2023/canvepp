// noteeditor runs the sticky-note editor in an isolated, in-memory window.
package main

import (
	"flag"
	"fmt"
	"net/url"
	"time"

	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

const sample = "# 便签\n写一点中文和 English。试试 **粗体**、*斜体*、~~删除线~~、`代码`。\n- [ ] 核对复选框和撤销\n- 试试缩进与反缩进\n  1. 这是一个缩进项\n[NSGo](https://github.com/nsgo-dev/nsgo)"

type palette struct {
	name    string
	light   string
	dark    string
	lightBG bool
}

var palettes = []palette{
	{"奶黄", "#fff2a8", "#454029", true},
	{"玫瑰", "#ffd7df", "#48363c", true},
	{"薄荷", "#d9f7dd", "#334238", true},
	{"晴空", "#d8ecff", "#33404c", true},
	{"薰衣草", "#e7ddff", "#40384c", true},
	{"沙色", "#f0e4c8", "#463e33", true},
	{"石墨", "#31343a", "#36383e", false},
}

type demo struct {
	editor     *noteview.Editor
	source     string
	zoom       int
	dark       bool
	color      int
	lastCommit noteview.CommitReason
}

func main() {
	wide := flag.Bool("wide", false, "open at 1440 × 900")
	dark := flag.Bool("dark", false, "use dark appearance")
	flag.Parse()
	width, height := core.Points(1000), core.Points(680)
	if *wide {
		width, height = 1440, 900
	}
	nsgo.Run(func(app *core.Scope) {
		desktop.OpenWindow(app, desktop.WindowOptions{
			Title: "Canvepp · 便签编辑验证", Width: width, Height: height,
		}, func(scope *core.Scope) core.Node { return demoView(scope, *dark) })
	}, nsgo.InstanceKey("canvepp-noteeditor"))
}

func demoView(scope *core.Scope, dark bool) core.Node {
	d := &demo{dark: dark, zoom: 100}
	d.editor = noteview.NewEditor(noteview.EditorOptions{
		Markdown: sample, InitialSelection: noteview.SelectStart,
		OnChange: func(markdown string) { d.source = markdown },
		OnCommit: func(reason noteview.CommitReason) {
			d.lastCommit = reason
			d.editor.MarkCommitted(d.editor.Markdown())
		},
		OnOpenLink: func(destination string) {
			target, err := url.Parse(destination)
			if err == nil && target.Host != "" && (target.Scheme == "https" || target.Scheme == "http") {
				scope.OpenURL(destination, nil)
			}
		},
	})
	d.source = d.editor.Markdown()
	return ui.NewSurface(scope, d.view, nil).Node()
}

func (d *demo) view(c *ui.Context) {
	const inset, bar, sourceHeight = 20, 52, 166
	theme := ui.LightTheme()
	if d.dark {
		theme = ui.DarkTheme()
		theme.Background = ui.Hex("#202020")
	}
	c.SetTheme(theme)
	width, height := c.Size()
	noteWidth := max(1, min(width-2*inset, 760))
	noteHeight := max(1, height-bar-sourceHeight-inset)
	color := palettes[d.color]
	background := ui.Hex(color.light)
	if d.dark {
		background = ui.Hex(color.dark)
	}
	inkTheme := theme
	if !color.lightBG {
		inkTheme = ui.DarkTheme()
	}
	style := noteview.DefaultStyle(inkTheme)
	style.Colors.Text = ui.Hex("#202020")
	if inkTheme.Dark {
		style.Colors.Text = ui.Hex("#f4f4f4")
	}
	style.Colors.Caret = style.Colors.Text
	style.Scale = float32(d.zoom) / 100
	c.Root().Background(theme.Background).Column().Children(func() {
		d.toolbar(c, bar, inset)
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Box(c).Size(noteWidth, noteHeight).Padding(inset).Background(background).Children(func() {
				d.editor.View(c.Key("editor"), max(1, noteWidth-2*inset), max(1, noteHeight-2*inset), style)
			})
		})
		ui.Column(c).FillWidth().Height(sourceHeight).Padding(12, inset).Gap(6).Children(func() {
			ui.Text(c, "Markdown 源文").FontSize(12).TextColor(theme.TextMuted)
			ui.Scroll(c).FillWidth().Grow(1).Label("Markdown 源文").
				ThinScrollbar(2, 8, 600*time.Millisecond).Children(func() {
				ui.Text(c, d.source).FillWidth().FontSize(13)
			})
		})
	})
}

func (d *demo) toolbar(c *ui.Context, height, inset float32) {
	ui.Row(c).FillWidth().Height(height).Padding(8, inset).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Button(c, fmt.Sprintf("缩放 %d%%", d.zoom)).Label("缩放").Padding(4, 8).Menu(func(menu *ui.Menu) {
			for _, zoom := range []int{25, 50, 75, 100, 150, 200, 300, 400} {
				if menu.Item(fmt.Sprintf("%d%%", zoom)).Checked(zoom == d.zoom).Chosen() {
					d.zoom = zoom
				}
			}
		})
		label := "浅色"
		if d.dark {
			label = "深色"
		}
		ui.Button(c, label).Label("切换主题").Padding(4, 8).OnClick(func() { d.dark = !d.dark })
		ui.Button(c, palettes[d.color].name).Label("便签颜色").Padding(4, 8).Menu(func(menu *ui.Menu) {
			for i, palette := range palettes {
				if menu.Item(palette.name).Checked(i == d.color).Chosen() {
					d.color = i
				}
			}
		})
		if d.lastCommit != 0 {
			reasons := [...]string{"", "失焦", "Esc", "Command / Ctrl + Enter"}
			ui.Text(c, "已提交 · "+reasons[d.lastCommit]).FontSize(12).TextColor(c.Theme().TextMuted)
		}
	})
}
