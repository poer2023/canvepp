package richtext

import (
	"fmt"

	ui "canvepp/native/internal/nsview"
	rich "github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	uirich "github.com/nsgo-dev/nsgo/ui/richeditor"
)

const sample = `# 富文本验证 / Rich editor

混合文字 ABC 中文 emoji 🌱，**粗体**、*斜体*、~~删除线~~、` + "`行内代码`" + `和[链接](https://example.com)。

第二段文字用于检查段间距、换行和光标。

- 无序列表
  1. 有序子项

- [ ] 未完成
  - [x] 已完成
`

const editorLeft, editorTop = 40, 140

var zoomLevels = []core.Points{0.25, 0.5, 1, 2, 4}

type palette struct{ page, paper, text, selected, caret core.Color }

func notePalette(dark bool) palette {
	if dark {
		return palette{core.RGB(0x151515), core.RGB(0x222222), core.RGB(0xf2eadc), core.RGB(0x494264), core.RGB(0xe4ac6b)}
	}
	return palette{core.RGB(0xf7f7f7), core.RGB(0xffffff), core.RGB(0x282628), core.RGB(0xe1d7ff), core.RGB(0x804019)}
}

func noteStyles(scale core.Points, colors palette) rich.Styles {
	return rich.Styles{
		Content: core.Style{Background: colors.paper, Color: colors.text, FontFamily: "Georgia",
			FontSize: 16 * scale, LineHeight: 24 * scale, Gap: 10 * scale, Padding: core.All(12 * scale)},
		Nodes: map[string]core.Style{
			"heading[level=1]": {FontSize: 26 * scale, LineHeight: 34 * scale, Margin: core.Edges{Top: 4 * scale}},
			"heading[level=2]": {FontSize: 22 * scale, LineHeight: 29 * scale, Margin: core.Edges{Top: 4 * scale}},
			"heading[level=3]": {FontSize: 18 * scale, LineHeight: 25 * scale, Margin: core.Edges{Top: 4 * scale}},
		},
		Marks:     map[string]core.Style{"code": {FontFamily: "Menlo", FontSize: 14 * scale, LineHeight: 24 * scale}},
		Caret:     core.Style{Background: colors.caret},
		Selection: core.Style{Background: colors.selected},
	}
}

// probeView uses an NSGo sibling over the nsview surface. core.Native takes a
// registered backend component name; it cannot take a Go core.Node.
func probeView(cx *core.Scope, session *rich.Session, zoom *core.Signal[core.Points], status *core.Signal[string], report func(string), ref *rich.Ref) core.Node {
	surface := ui.NewSurface(cx, func(c *ui.Context) {
		ui.Row(c).Absolute().Left(editorLeft).Top(26).Gap(8).Children(func() {
			for _, scale := range zoomLevels {
				ui.Button(c.Key(scale), fmt.Sprintf("%g%%", scale*100)).OnClick(func() { zoom.Set(scale) })
			}
			ui.Button(c.Key("theme"), "切换明暗").OnClick(func() {
				if cx.Dark() {
					cx.SetAppearance(core.AppearanceLight)
				} else {
					cx.SetAppearance(core.AppearanceDark)
				}
			})
			ui.Button(c.Key("blur"), "编辑器外").OnClick(ref.Blur)
		})
		ui.Text(c, status.Get()).Absolute().Left(editorLeft).Top(82)
	}, nil)
	editor := uirich.View{
		Editor: session, Label: "便签正文", TestID: "r1-rich", Ref: ref,
		OnFocus: func() { report("Focus") }, OnBlur: func() { report("Blur") },
		StyleFunc: func() core.Style {
			return core.Style{Position: core.Absolute, Left: core.Pt(editorLeft), Right: core.Pt(editorLeft),
				Top: core.Pt(editorTop), Bottom: core.Pt(32), Overflow: core.Hidden}
		},
		StylesFunc: func() rich.Styles { return noteStyles(zoom.Get(), notePalette(cx.Dark())) },
	}
	return core.View{StyleFunc: func() core.Style {
		return core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: notePalette(cx.Dark()).page}
	}, Children: []core.Node{surface.Node(), editor}}
}
