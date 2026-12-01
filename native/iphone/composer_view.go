package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func (a *phone) composerView(cx *core.Scope, s *boardSession) core.Node {
	recording := func() bool { return a.speech.Get() != "" }
	pending := func() bool {
		_ = a.commands.Get()
		return a.pendingFor(s.id)
	}
	mic := core.Dynamic(func(cx *core.Scope) core.Node {
		if recording() {
			return button(cx, "microphone", static("结束录音"), lucide.Square, false, field, nil, recording, a.finishSpeech)
		}
		return button(cx, "microphone", static("开始录音"), lucide.Mic, false, field,
			func() bool { return s.board.Get() == nil }, nil, func() { a.microphone(s) })
	})
	composeToggle := core.View{
		Role: core.RoleButton, TestID: "edit-draft", Label: "编辑创作草稿", Accessible: true,
		Disabled: recording, Expanded: a.composing.Get, Expandable: func() bool { return true },
		OnPress: func(core.PressEvent) {
			if a.composing.GetUntracked() {
				a.cx.DismissKeyboard()
			}
			a.composing.Set(!a.composing.GetUntracked())
		},
		Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0), Height: core.Pt(44), Gap: 1,
			Padding: core.Symmetric(0, 10), CornerRadius: 8, JustifyContent: core.JustifyCenter},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Background: p.field, Active: &core.Style{Background: p.down},
				FocusVisible: &core.Style{OutlineWidth: 2, OutlineColor: p.accent}}
		},
		Children: []core.Node{
			text(cx, func() string {
				if p := strings.TrimSpace(s.draft.Get().Prompt); p != "" {
					first, _, _ := strings.Cut(p, "\n")
					return first
				}
				return "写提示词"
			}, 13, core.FontWeightMedium, 1, ink),
			text(cx, func() string { return draftSummary(s.draft.Get(), qualitySelectable(s)) }, 11, core.FontWeightNormal, 1, muted),
		},
	}
	generate := button(cx, "generate", func() string {
		if pending() {
			return "待确认"
		}
		if n := s.draft.Get().params().Count; n >= 1 && n <= 4 {
			return fmt.Sprintf("生成 %d 张", n)
		}
		return "生成"
	}, nil, true, primary, func() bool {
		return recording() || pending() || s.board.Get() == nil || strings.TrimSpace(s.draft.Get().Prompt) == ""
	}, nil, func() {
		a.cx.DismissKeyboard()
		a.submit(s, s.draftTarget())
	})
	bottom := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
		Children: []core.Node{mic, composeToggle, generate}}
	editor := core.Show{When: a.composing.Get, Then: func(cx *core.Scope) core.Node { return a.draftEditor(cx, s) }}
	return core.View{
		Style: core.Style{FlexShrink: 1, MinHeight: core.Pt(0), Gap: 6, Padding: core.Edges{Left: 12, Right: 12, Top: 7, Bottom: 6},
			Borders: core.Edges{Top: 1}},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Background: p.surface, BorderColor: p.rule}
		},
		Children: []core.Node{a.referenceRow(cx, s), editor, bottom, caption(cx, func() string { return a.composerStatus(s) })},
	}
}

func qualitySelectable(s *boardSession) bool {
	b := s.board.Get()
	return b != nil && b.QualitySelectable
}

func draftSummary(d draft, quality bool) string {
	p := d.params()
	var parts []string
	if p.Width > 0 && p.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d × %d", p.Width, p.Height))
	}
	if p.Count > 0 {
		parts = append(parts, fmt.Sprintf("%d 张", p.Count))
	}
	if quality && p.Quality != "" {
		parts = append(parts, qualityName(p.Quality)+"质量")
	}
	return strings.Join(parts, " · ")
}

func qualityName(key string) string {
	switch key {
	case "low":
		return "低"
	case "medium":
		return "中"
	case "high":
		return "高"
	default:
		return key
	}
}

func (a *phone) composerStatus(s *boardSession) string {
	if speech := a.speech.Get(); speech != "" {
		return speech
	}
	if msg := a.storeError.Get(); msg != "" {
		return msg
	}
	if msg := s.message.Get(); msg != "" {
		return msg
	}
	_ = a.commands.Get()
	for _, record := range slices.Backward(a.host.Commands) {
		if record.Command.ProjectID == s.id {
			return a.recordStatus(record)
		}
	}
	return ""
}

func (a *phone) draftEditor(cx *core.Scope, s *boardSession) core.Node {
	edit := func(change func(*draft)) {
		d := s.draft.GetUntracked()
		change(&d)
		s.message.Set("")
		a.setDraft(s, d)
	}
	locked := func() bool { return a.speech.Get() != "" }
	prompt := core.Input{
		TestID: "draft-prompt", Label: "创作提示词", Placeholder: "输入或口述提示词",
		Multiline: true, ReadonlyFunc: locked,
		Value: func() string { return s.draft.Get().Prompt },
		OnChange: func(v string) {
			if !locked() {
				edit(func(d *draft) { d.Prompt = v })
			}
		},
		Style:     core.Style{Height: core.Pt(80), FontSize: 15, Padding: core.All(10)},
		StyleFunc: func() core.Style { return inputStyle(cx) },
	}
	number := func(name, id string, value func(draft) string, change func(*draft, string)) core.Node {
		return core.View{Style: core.Style{FlexBasis: core.Pt(0), FlexGrow: 1, Gap: 4}, Children: []core.Node{
			label(cx, name),
			core.Input{TestID: id, Label: name, Value: func() string { return value(s.draft.Get()) }, KeyboardType: core.KeyboardNumber,
				ReadonlyFunc: locked, MaxLength: 5,
				OnChange: func(v string) {
					if !locked() {
						edit(func(d *draft) { change(d, v) })
					}
				},
				Style:     core.Style{FontSize: 15, Height: core.Pt(44), Padding: core.Symmetric(0, 9)},
				StyleFunc: func() core.Style { return inputStyle(cx) }},
		}}
	}
	aspect := []core.Node{label(cx, "画幅")}
	for _, ratio := range []struct{ x, y int }{{1, 1}, {3, 2}, {2, 3}, {16, 9}, {9, 16}} {
		isSelected := func() bool {
			p := s.draft.Get().params()
			return p.Width > 0 && p.Height > 0 && math.Abs(float64(p.Height)-float64(p.Width)*float64(ratio.y)/float64(ratio.x)) <= 1
		}
		aspect = append(aspect, button(cx, fmt.Sprintf("aspect-%d-%d", ratio.x, ratio.y), static(fmt.Sprintf("%d:%d", ratio.x, ratio.y)),
			nil, true, field, locked, isSelected, func() {
				edit(func(d *draft) {
					applyAspect(d, ratio.x, ratio.y, qualitySelectable(s))
				})
			}))
	}
	quality := core.Show{When: func() bool { return qualitySelectable(s) }, Then: func(cx *core.Scope) core.Node {
		options := []core.Node{label(cx, "质量")}
		for _, key := range []string{"low", "medium", "high"} {
			options = append(options, button(cx, "quality-"+key, static(qualityName(key)), nil, true, field, locked,
				func() bool { return s.draft.Get().Quality == key }, func() { edit(func(d *draft) { d.Quality = key }) }))
		}
		return core.View{Style: core.Style{Direction: core.Row, Gap: 5, AlignItems: core.AlignCenter}, Children: options}
	}}
	return core.Scroll{
		TestID: "draft-editor", Style: core.Style{FlexShrink: 1, MinHeight: core.Pt(0)},
		StyleFunc: func() core.Style {
			h := cx.Env().Window().Height - core.Insets(cx).Top - max(cx.Env().KeyboardHeight(), core.Insets(cx).Bottom)
			return core.Style{Height: core.Pt(min(max(h-190, 70), 224))}
		},
		Children: []core.Node{
			core.View{Style: core.Style{Gap: 8, Padding: core.Edges{Top: 4, Bottom: 5}}, Children: []core.Node{
				prompt,
				core.Scroll{Horizontal: true, HideIndicator: true, Style: core.Style{Height: core.Pt(44)},
					Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5}, Children: aspect}}},
				core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: []core.Node{
					number("宽度 px", "draft-width", func(d draft) string { return d.Width }, func(d *draft, v string) { d.Width, d.AutoPixels = v, false }),
					number("高度 px", "draft-height", func(d draft) string { return d.Height }, func(d *draft, v string) { d.Height, d.AutoPixels = v, false }),
					number("张数", "draft-count", func(d draft) string { return d.Count }, func(d *draft, v string) { d.Count = v }),
				}},
				quality,
			}},
		},
	}
}

func applyAspect(d *draft, x, y int, apiSizes bool) {
	d.AutoPixels = false
	p := d.params()
	if apiSizes {
		// Keep both axes on the API's 16 px grid while retaining an exact ratio.
		dx, dy := x*16, y*16
		units := max(int(math.Round(1024/float64(min(dx, dy)))), 1)
		p.Width, p.Height = dx*units, dy*units
	} else {
		slope := float64(y) / float64(x)
		width := float64(p.Width)
		if width == 0 {
			width = 1024
		}
		width = min(max(width, 64, math.Ceil(64/slope)), 8192, math.Floor(8192/slope))
		p.Width, p.Height = int(width), int(math.Round(width*slope))
	}
	d.Width, d.Height = numberText(p.Width), numberText(p.Height)
}

func (a *phone) recordStatus(record commandRecord) string {
	switch {
	case record.Failure != "":
		return record.Failure
	case record.Receipt != nil:
		if record.Receipt.Status == "accepted" {
			return "电脑已受理"
		}
		return commandProblem(&companion.Problem{Message: record.Receipt.Message}, "电脑拒绝了这条指令。")
	case a.connection.Get() != online:
		return "正在等电脑上线，指令已保留。"
	case a.commandNote[record.Command.ID] != "":
		return a.commandNote[record.Command.ID]
	default:
		return "正在确认电脑回执…"
	}
}
