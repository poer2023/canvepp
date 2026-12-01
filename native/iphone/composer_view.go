package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func (a *phone) composerView(cx *core.Scope, s *boardSession) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if a.recording.Get() {
			return a.voiceHUD(cx)
		}
		if a.composerOpen.Get() {
			return modalStage(cx, a.draftEditor(cx, s))
		}
		paramLabel := func() string {
			p := s.draft.Get().params()
			size := resolutionTier(p.Width, p.Height)
			if size == "" {
				size = fmt.Sprintf("%d×%d", p.Width, p.Height)
			}
			return fmt.Sprintf("%s · %s · %d张", ratioLabel(p.Width, p.Height), size, max(1, p.Count))
		}
		params := button(cx, "open-params", paramLabel, nil, false, field, nil, nil, a.openComposer)
		params.Style.CornerRadius, params.Style.Padding, params.Style.Gap = 22, core.Symmetric(0, 7), 4
		summary := text(cx, paramLabel, 11, core.FontWeightSemibold, 1, ink)
		summary.Style.FontVariant = core.FontTabularNums
		params.Children = []core.Node{summary, ui.Icon(lucide.SlidersHorizontal, 13, func() core.Color { return muted(cx) })}
		dock := optionsRow(a.referenceStrip(cx, s), insetButton(params, 36, 18, func() core.Style { return floatSurface(cx) }))
		return core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{Position: core.Absolute, Left: core.Pt(14), Right: core.Pt(14), Bottom: core.Pt(8), Gap: 6},
			Children:      []core.Node{caption(cx, func() string { return a.composerStatus(s) }), dock, a.readyDock(cx, s)},
		}
	})
}

func modalStage(cx *core.Scope, children ...core.Node) core.View {
	return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), JustifyContent: core.JustifyEnd},
		StyleFunc: func() core.Style {
			veil := core.RGBA(0xF7F7F5, .50)
			if colors(cx).dark {
				veil = core.RGBA(0, .45)
			}
			return core.Style{Background: veil, BackdropFilters: []core.Filter{core.Blur(10)}}
		},
		OnPress:  func(core.PressEvent) {},
		Children: children}
}

func draftPromptEmpty(s *boardSession) bool { return strings.TrimSpace(s.draft.Get().Prompt) == "" }

func (a *phone) dockMic(cx *core.Scope, s *boardSession, compact bool) core.View {
	kind, name := field, "语音补充"
	if compact {
		kind, name = primary, "语音输入"
	}
	mic := button(cx, "microphone", static(name), lucide.Mic, !compact, kind,
		func() bool { return s.board.Get() == nil }, nil, func() { a.startCapture(s, s.draftTarget()) })
	if compact {
		mic.Style.Height, mic.Style.Width, mic.Style.CornerRadius = core.Pt(54), core.Pt(54), 20
	} else {
		mic = insetButton(mic, 36, 18, func() core.Style { return core.Style{Background: colors(cx).cardBg} })
	}
	return mic
}

func (a *phone) generateButton(cx *core.Scope, s *boardSession, compact bool) core.View {
	pending := func() bool {
		_ = a.commands.Get()
		return a.pendingFor(s.id)
	}
	label := func() string {
		if pending() {
			return "待确认"
		}
		return fmt.Sprintf("在电脑上生成 · %d 张", max(1, s.draft.Get().params().Count))
	}
	icon := lucide.ArrowUp
	b := button(cx, "generate", label, icon, !compact, primary, func() bool {
		return pending() || s.board.Get() == nil || draftPromptEmpty(s)
	}, nil, func() {
		a.cx.DismissKeyboard()
		a.submit(s, s.draftTarget())
	})
	b.Style.Height, b.Style.CornerRadius = core.Pt(52), 26
	if compact {
		b.Style.Height, b.Style.Width, b.Style.CornerRadius = core.Pt(44), core.Pt(44), 22
	}
	return b
}

func (a *phone) readyDock(cx *core.Scope, s *boardSession) core.View {
	summary := core.View{TestID: "edit-draft", Role: core.RoleButton, Accessible: true, Label: "编辑生图草稿",
		OnPress: func(core.PressEvent) { a.openComposer() },
		Style: core.Style{FlexGrow: 1, FlexShrink: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(44), Height: core.Pt(44),
			Padding: core.Edges{Left: 12}, CornerRadius: 22, JustifyContent: core.JustifyCenter},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Active: &core.Style{Background: p.cardHover}, FocusVisible: &core.Style{OutlineWidth: 1.5, OutlineColor: p.ink}}
		},
		Children: []core.Node{text(cx, func() string {
			if p := strings.TrimSpace(s.draft.Get().Prompt); p != "" {
				first, _, _ := strings.Cut(p, "\n")
				return first
			}
			return "说出或输入画面描述…"
		}, 14, core.FontWeightMedium, 1, func(cx *core.Scope) core.Color {
			if draftPromptEmpty(s) {
				return muted(cx)
			}
			return ink(cx)
		})},
	}
	prompt := optionsRow(summary, a.generateButton(cx, s, true))
	prompt.Style.FlexGrow, prompt.Style.FlexBasis, prompt.Style.MinWidth = 1, core.Pt(0), core.Pt(0)
	prompt.Style.Height, prompt.Style.CornerRadius, prompt.Style.Padding, prompt.Style.Gap = core.Pt(54), 27, core.All(5), 4
	prompt.StyleFunc = func() core.Style { return floatSurface(cx) }
	row := optionsRow(prompt, a.dockMic(cx, s, true))
	row.Style.Gap = 10
	return row
}

func (a *phone) pinnedTarget(s *boardSession) *selectionTarget {
	if a.recording.Get() && a.capture != nil && a.capture.board == s {
		return &a.capture.target
	}
	return s.draft.Get().Target
}

func (a *phone) visibleTarget(s *boardSession) selectionTarget {
	if target := a.pinnedTarget(s); target != nil {
		return *target
	}
	return s.selectedTarget()
}

func (a *phone) referenceStrip(cx *core.Scope, s *boardSession) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if len(a.visibleTarget(s).References) == 0 {
			return growing(core.View{})
		}
		chips := core.Each(func() []companion.Reference { return a.visibleTarget(s).References },
			func(r companion.Reference) string { return r.NodeID }, func(cx *core.Scope, item func() companion.Reference, index func() int) core.Node {
				return a.referenceChip(cx, s, item, index)
			})
		return core.Scroll{Horizontal: true, HideIndicator: true,
			Style:    core.Style{FlexGrow: 1, FlexShrink: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Height: core.Pt(44)},
			Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter}, Children: []core.Node{chips}}}}
	})
}

func (a *phone) syncReferenceButton(cx *core.Scope, s *boardSession) core.View {
	b := button(cx, "replace-references", static("同步电脑"), lucide.RefreshCw, true, plain,
		func() bool {
			selected, current := s.selectedTarget(), a.visibleTarget(s)
			return s.board.Get() == nil || a.pinnedTarget(s) != nil && selected.NodeID == current.NodeID && slices.Equal(selected.References, current.References)
		}, nil, func() { a.replaceReferences(s) })
	b.Style.Padding, b.Style.Gap = core.Symmetric(0, 3), 4
	return b
}

func (a *phone) cachedThumbnail(cx *core.Scope, s *boardSession, version func() string, size core.Points, fallback func() *core.SVG, radius core.Points) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		_ = a.thumbs.changed.Get()
		src := a.thumbs.files[thumbnailKey{s.id, version()}].source
		style := core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: radius, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden,
			FlexShrink: 0, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
		if len(src.Data) != 0 {
			return core.Image{Source: src, Style: style, ResizeMode: core.Cover}
		}
		return core.View{Style: style, StyleFunc: func() core.Style { return core.Style{Background: colors(cx).cardBg} },
			Children: []core.Node{ui.Icon(fallback, min(18, size), func() core.Color { return muted(cx) })}}
	})
}

func (a *phone) referenceChip(cx *core.Scope, s *boardSession, item func() companion.Reference, index func() int) core.Node {
	stale := func() bool {
		board := s.board.Get()
		n, ok := findNode(board, item().NodeID)
		return board != nil && (!ok || n.AssetVersionID != item().AssetVersionID)
	}
	name := func() string {
		if stale() {
			return "图片版本已改变"
		}
		if n, ok := findNode(s.board.Get(), item().NodeID); ok {
			return nodeTitle(n)
		}
		return "参考图"
	}
	shortLabel := text(cx, name, 12.5, core.FontWeightMedium, 1, func(cx *core.Scope) core.Color {
		if stale() {
			return colors(cx).warningText
		}
		return ink(cx)
	})
	shortLabel.Style.MaxWidth = core.Pt(34)
	locate := core.View{Role: core.RoleButton, Accessible: true, LabelFunc: func() string { return referenceLabel(index()) + " " + name() },
		Disabled: func() bool { return s.board.Get() == nil || stale() }, OnPress: func(core.PressEvent) { a.focusPhone(s, item().NodeID) },
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(44), MinWidth: core.Pt(44),
			Padding: core.Edges{Left: 5}, Gap: 4, CornerRadius: 18, BorderCurve: core.BorderCurveContinuous},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Active: &core.Style{Background: p.cardHover}, FocusVisible: &core.Style{OutlineWidth: 1.5, OutlineColor: p.ink}}
		},
		Children: []core.Node{
			a.cachedThumbnail(cx, s, func() string { return item().AssetVersionID }, 24, lucide.Image, 7),
			text(cx, func() string { return referenceLabel(index()) }, 12, core.FontWeightBold, 1, ink),
			shortLabel,
		}}
	remove := button(cx, "remove-reference-"+item().NodeID, func() string { return "移除参考图 " + name() }, lucide.X, false, plain, nil, nil,
		func() { a.removeReference(s, item()) })
	pill := core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Position: core.Absolute,
		Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(4), Bottom: core.Pt(4), CornerRadius: 18},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).cardBg} }}
	return core.View{TestID: "reference-" + item().NodeID,
		Style: core.Style{Direction: core.Row, Height: core.Pt(44), FlexShrink: 0}, Children: []core.Node{pill, locate, remove}}
}

func (a *phone) removeReference(s *boardSession, remove companion.Reference) {
	target := a.visibleTarget(s)
	target.References = slices.DeleteFunc(slices.Clone(target.References), func(r companion.Reference) bool { return r == remove })
	if target.NodeID == remove.NodeID {
		target.NodeID = ""
		if last := len(target.References) - 1; last >= 0 {
			target.NodeID = target.References[last].NodeID
		}
	}
	d := s.draft.GetUntracked()
	if board := s.board.GetUntracked(); board != nil && d.AutoPixels {
		p := targetDefaults(board, target)
		d.Width, d.Height = numberText(p.Width), numberText(p.Height)
	}
	d.Target = &target
	a.setDraft(s, d)
}

func (a *phone) voiceWaveform(cx *core.Scope, transcript func() string) core.Node {
	bars := core.Canvas{
		Style: core.Style{FlexGrow: 1, MinWidth: core.Pt(0), Height: core.Pt(26)},
		Draw: func(d *core.Drawing, size core.Size) {
			p := colors(cx)
			txt := transcript()
			n := 16
			gap := float32(size.Width) / float32(n)
			barW := min(float32(3), gap*0.56)
			active := 4
			if l := len([]rune(txt)); l > 0 {
				active = min(n, max(6, 5+(l%12)))
			}
			midY := float32(size.Height) / 2
			for i := 0; i < n; i++ {
				seed := (i*7 + len(txt)*3) % 11
				amp := 5 + float32(seed)*1.5
				if i%3 == 0 {
					amp = min(float32(size.Height)-2, amp+4)
				}
				c := p.tertiary.Faded(.45)
				if i < active {
					c = p.ink
				}
				x := float32(i)*gap + (gap-barW)/2
				d.SetFillColor(c).BeginPath().RoundRect(x, midY-amp/2, barW, amp, barW/2).Fill()
			}
		},
	}
	tag := text(cx, func() string {
		if t := transcript(); t != "" {
			return fmt.Sprintf("%d 字", len([]rune(t)))
		}
		return "LIVE"
	}, 11.5, core.FontWeightSemibold, 1, muted)
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Height: core.Pt(52),
			Padding: core.Edges{Left: 10, Right: 12}, CornerRadius: 26, BorderCurve: core.BorderCurveContinuous},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).cardBg} },
		Children:  []core.Node{bars, tag},
	}
}

func (a *phone) voiceHUD(cx *core.Scope) core.Node {
	c := a.capture
	heading := func() string {
		if msg := a.speech.Get(); msg != "" {
			return msg
		}
		return "正在聆听"
	}
	cancel := circleButton(cx, "cancel-speech", "取消录音", lucide.X, true, a.cancelSpeech)
	var lock core.Node = core.View{}
	var preview core.Node
	if c != nil && len(c.target.References) != 0 {
		ref := c.target.References[0]
		badge := neutralPill(cx, static("已锁定桌面参考图"))
		badge.Style.Direction, badge.Style.AlignItems, badge.Style.Gap = core.Row, core.AlignCenter, 6
		badge.Children = append([]core.Node{dot(func() core.Color { return colors(cx).success }, 7)}, badge.Children...)
		lock = badge
		preview = core.Show{When: func() bool { return cx.Env().Window().Height >= 740 && availableHeight(cx) >= 620 }, Then: func(cx *core.Scope) core.Node {
			name := func() string {
				if n, ok := findNode(c.board.board.Get(), ref.NodeID); ok {
					return "A · " + nodeTitle(n)
				}
				return "A · 参考图"
			}
			card := core.View{TestID: "voice-reference-preview",
				Style:     core.Style{AlignSelf: core.AlignCenter, AlignItems: core.AlignCenter, CornerRadius: 24, Gap: 8, Padding: core.All(10)},
				StyleFunc: func() core.Style { return floatSurface(cx) },
				Children: []core.Node{a.cachedThumbnail(cx, c.board, static(ref.AssetVersionID), 120, lucide.Image, 17),
					text(cx, name, 12, core.FontWeightSemibold, 1, ink)},
			}
			return card
		}}
	}
	stage := optionsRow(growing(lock), cancel)
	stage.Style.Position, stage.Style.Top, stage.Style.Left, stage.Style.Right = core.Absolute, core.Pt(8), core.Pt(14), core.Pt(14)

	listening := optionsRow(dot(func() core.Color { return colors(cx).record }, 8),
		growing(text(cx, heading, 15, core.FontWeightSemibold, 1, ink)))
	listening.Style.FlexGrow, listening.Style.Gap = 1, 6
	top := optionsRow(listening)
	if c != nil && strings.TrimSpace(c.base.Prompt) != "" {
		switcher := specChips(cx,
			segment{"voice-mode-append", "补充", a.voiceAppend.Get, func() { a.voiceAppend.Set(true) }},
			segment{"voice-mode-replace", "重写", func() bool { return !a.voiceAppend.Get() }, func() { a.voiceAppend.Set(false) }},
		)
		switcher.Style.Gap = 2
		top.Children = append(top.Children, switcher)
	}

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		result := voicecmd.Draft{}
		value := a.transcript.Get()
		var err error
		if c != nil {
			result = c.base
			if value != "" {
				result, err = c.parse(value, a.voiceAppend.Get())
			}
		}
		prompt, hint := result.Prompt, "语音会实时提取提示词和生成参数"
		if value == "" {
			prompt = "说出想要修改的画面或生成参数…"
		} else if prompt == "" {
			prompt = "提示词为空"
		}
		switch result.Action {
		case "generate":
			hint = "说完立即生成"
		case "focus":
			hint = "完成后在电脑上定位选中节点"
		default:
			if value != "" {
				hint = "完成后保存到生图草稿"
			}
		}
		if err != nil {
			hint = err.Error()
		}
		color := ink
		if value == "" || result.Prompt == "" {
			color = muted
		}
		hero := text(cx, static(prompt), 19, core.FontWeightMedium, 4, color)
		hero.TestID = "voice-prompt"
		hero.Style.MinHeight = core.Pt(48)
		var changes voicecmd.ChangeSummary
		if c != nil {
			changes = voicecmd.ParseChanges(c.base, result)
		}
		p := result.Params
		pixels := fmt.Sprintf("%d×%d", p.Width, p.Height)
		if tier := resolutionTier(p.Width, p.Height); tier != "" {
			pixels += " · " + tier
		}
		pills := optionsRow(
			voiceParam(cx, "voice-ratio", "画幅", ratioLabel(p.Width, p.Height), changes.RatioChanged, 1),
			voiceParam(cx, "voice-pixels", "像素", pixels, changes.SizeChanged, 1.65),
			voiceParam(cx, "voice-count", "张数", fmt.Sprintf("%d 张", p.Count), changes.CountChanged, .9),
		)
		pills.Style.Gap = 6
		confirm := "完成"
		if result.Action == "generate" {
			confirm = fmt.Sprintf("生成 %d 张", p.Count)
		}
		stop := button(cx, "microphone", static(confirm), lucide.Check, true, primary,
			func() bool { return a.speech.Get() != "" }, nil, a.finishSpeech)
		stop.Style.Height, stop.Style.CornerRadius, stop.Style.Padding = core.Pt(52), 26, core.Symmetric(0, 16)
		footer := optionsRow(growing(a.voiceWaveform(cx, a.transcript.Get)), stop)
		footer.Style.Gap = 10
		return core.View{Style: core.Style{Gap: 12}, Children: []core.Node{hero, label(cx, hint), pills, footer}}
	})
	center := core.View{PointerEvents: core.PointerEventsNone,
		Style:    core.Style{FlexGrow: 1, JustifyContent: core.JustifyCenter, Padding: core.Edges{Top: 54}},
		Children: []core.Node{preview},
	}
	return modalStage(cx, center, stage, floatingSheet(cx, "voice-hud", top, body))
}

func voiceParam(cx *core.Scope, id, labelText, value string, changed bool, weight float32) core.View {
	fg := ink
	if changed {
		fg = func(cx *core.Scope) core.Color { return colors(cx).accentInk }
	}
	valueLabel := text(cx, static(value), 13, core.FontWeightBold, 1, fg)
	valueLabel.Style.FontVariant = core.FontTabularNums
	return core.View{TestID: id, Style: core.Style{FlexGrow: weight, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
		MinHeight: core.Pt(50), JustifyContent: core.JustifyCenter, Padding: core.Symmetric(5, 8), Gap: 1, CornerRadius: 16},
		StyleFunc: func() core.Style {
			p := colors(cx)
			if changed {
				return core.Style{Background: p.accentSoft, Borders: core.All(1), BorderColor: p.accentBorder}
			}
			return core.Style{Background: p.cardBg}
		},
		Children: []core.Node{text(cx, static(labelText), 11, core.FontWeightMedium, 1, muted), valueLabel}}
}

var aspectPresets = [...]struct{ x, y int }{{1, 1}, {3, 2}, {2, 3}, {16, 9}, {9, 16}}

func matchesAspect(w, h, x, y int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	short, ideal := min(w, h), float64(max(w, h))*float64(min(x, y))/float64(max(x, y))
	if (w > h) != (x > y) || (h > w) != (y > x) {
		return false
	}
	return math.Abs(float64(short)-ideal) <= 1 ||
		w%16 == 0 && h%16 == 0 && math.Abs(float64(short)-ideal) <= 8
}

func ratioLabel(w, h int) string {
	if w <= 0 || h <= 0 {
		return "1:1"
	}
	for _, ratio := range aspectPresets {
		if matchesAspect(w, h, ratio.x, ratio.y) {
			return fmt.Sprintf("%d:%d", ratio.x, ratio.y)
		}
	}
	a, b := w, h
	for b != 0 {
		a, b = b, a%b
	}
	return fmt.Sprintf("%d:%d", w/a, h/a)
}

func qualitySelectable(s *boardSession) bool {
	b := s.board.Get()
	return b != nil && b.QualitySelectable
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

type segment struct {
	id, name string
	selected func() bool
	press    func()
}

// insetButton keeps the visual pill inside its 44 pt hit target.
func insetButton(b core.View, height, radius core.Points, surface func() core.Style) core.View {
	base := b.StyleFunc
	inner := core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Height: core.Pt(height), CornerRadius: radius,
		Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: b.Style.Gap, Padding: b.Style.Padding},
		StyleFunc: surface, Children: b.Children}
	b.Style.Padding = core.Edges{}
	b.StyleFunc = func() core.Style {
		style := base()
		style.Background = core.Color(0)
		return style
	}
	b.Children = []core.Node{inner}
	return b
}

func specChips(cx *core.Scope, segments ...segment) core.View {
	children := make([]core.Node, 0, len(segments))
	for _, item := range segments {
		cell := button(cx, item.id, static(item.name), nil, false, plain, nil, item.selected, item.press)
		cell.Style.Width, cell.Style.CornerRadius = core.Pt(44), 12
		cell.Children = []core.Node{text(cx, static(item.name), 12, core.FontWeightSemibold, 1, func(cx *core.Scope) core.Color {
			p := colors(cx)
			if item.selected() {
				return p.onPrimary
			}
			return p.secondary
		})}
		cell = insetButton(cell, 36, 12, func() core.Style {
			p := colors(cx)
			bg := p.cardBg
			if item.selected() {
				bg = p.ink
			}
			return core.Style{Width: core.Pt(44), Background: bg}
		})
		children = append(children, cell)
	}
	row := optionsRow(children...)
	row.Style.Gap = 4
	return row
}

func aspectTiles(cx *core.Scope, segments []segment) core.View {
	children := make([]core.Node, 0, len(segments))
	for i, item := range segments {
		ratio := aspectPresets[i]
		color := func(cx *core.Scope) core.Color {
			if item.selected() {
				return ink(cx)
			}
			return muted(cx)
		}
		w, h := 20*float32(ratio.x)/float32(max(ratio.x, ratio.y)), 20*float32(ratio.y)/float32(max(ratio.x, ratio.y))
		if ratio.x == ratio.y {
			w, h = 15, 15
		}
		icon := core.Canvas{Style: core.Style{Width: core.Pt(24), Height: core.Pt(22)}, Draw: func(d *core.Drawing, _ core.Size) {
			d.SetStrokeColor(color(cx)).SetLineWidth(1.6).BeginPath().RoundRect((24-w)/2, (22-h)/2, w, h, 2.5).Stroke()
		}}
		caption := text(cx, static(item.name), 11, core.FontWeightMedium, 1, color)
		caption.StyleFunc = func() core.Style {
			weight := core.FontWeightMedium
			if item.selected() {
				weight = core.FontWeightBold
			}
			return core.Style{Color: color(cx), FontWeight: weight}
		}
		cell := button(cx, item.id, static(item.name), nil, false, field, nil, item.selected, item.press)
		cell.Style.Direction, cell.Style.Height, cell.Style.CornerRadius = core.Column, core.Pt(58), 16
		cell.Style.FlexGrow, cell.Style.FlexShrink, cell.Style.FlexBasis, cell.Style.Gap = 1, 1, core.Pt(0), 4
		base := cell.StyleFunc
		cell.StyleFunc = func() core.Style {
			style := base()
			if item.selected() {
				p := colors(cx)
				style.Background, style.Borders, style.BorderColor = p.surfaceElevated, core.All(1.5), p.ink
			}
			return style
		}
		cell.Children = []core.Node{icon, caption}
		children = append(children, cell)
	}
	row := optionsRow(children...)
	row.Style.Gap = 6
	return row
}

func optionsRow(children ...core.Node) core.View {
	return core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter}, Children: children}
}

func growing(node core.Node) core.View {
	return core.View{Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0)}, Children: []core.Node{node}}
}

func sheetGrabber(cx *core.Scope) core.View {
	return core.View{PointerEvents: core.PointerEventsNone,
		Style:     core.Style{Width: core.Pt(36), Height: core.Pt(4.5), CornerRadius: 2.5, BorderCurve: core.BorderCurveContinuous, AlignSelf: core.AlignCenter, FlexShrink: 0},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).tertiary.Faded(.45)} }}
}

func floatingSheet(cx *core.Scope, id string, children ...core.Node) core.View {
	return core.View{
		TestID: id,
		Style: core.Style{Gap: 10, Padding: core.Edges{Top: 12, Left: 16, Right: 16, Bottom: 16}, Margin: core.Edges{Left: 10, Right: 10, Bottom: 8},
			FlexShrink: 0, CornerRadius: 32, BorderCurve: core.BorderCurveContinuous},
		StyleFunc: func() core.Style {
			return floatSurface(cx)
		},
		Children: children,
	}
}

func (a *phone) draftEditor(cx *core.Scope, s *boardSession) core.Node {
	edit := func(change func(*draft)) {
		d := s.draft.GetUntracked()
		change(&d)
		s.message.Set("")
		a.setDraft(s, d)
	}
	prompt := core.Input{TestID: "draft-prompt", Label: "生图提示词", Placeholder: "描述想要修改或生成的内容…", Multiline: true,
		Value:    func() string { return s.draft.Get().Prompt },
		OnChange: func(v string) { edit(func(d *draft) { d.Prompt = v }) },
		Style:    core.Style{Height: core.Pt(72), FontSize: 16},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Color: p.ink, PlaceholderColor: p.secondary}
		}}
	clear := button(cx, "clear-prompt", static("清空"), nil, true, plain, func() bool { return draftPromptEmpty(s) }, nil,
		func() { edit(func(d *draft) { d.Prompt = "" }) })
	promptFooter := optionsRow(a.dockMic(cx, s, false), clear)
	promptFooter.Style.JustifyContent = core.JustifySpaceBetween
	promptWell := core.View{Style: core.Style{Gap: 4},
		Children: []core.Node{label(cx, "生图提示词"), prompt, promptFooter, separator(cx)}}

	number := func(name, id string, value func(draft) string, change func(*draft, string)) core.Input {
		return core.Input{TestID: id, Label: name, Value: func() string { return value(s.draft.Get()) },
			KeyboardType: core.KeyboardNumber, MaxLength: 5,
			OnChange: func(v string) { edit(func(d *draft) { change(d, v) }) },
			Style: core.Style{FontSize: 15, Height: core.Pt(44), MinWidth: core.Pt(44), FlexGrow: 1, FlexShrink: 1,
				FlexBasis: core.Pt(0), TextAlign: core.TextAlignCenter, CornerRadius: 14, BorderCurve: core.BorderCurveContinuous},
			StyleFunc: func() core.Style {
				style := inputStyle(cx)
				style.Background = colors(cx).cardBg
				return style
			}}
	}
	var aspect, count []segment
	for _, ratio := range aspectPresets {
		aspect = append(aspect, segment{fmt.Sprintf("aspect-%d-%d", ratio.x, ratio.y), fmt.Sprintf("%d:%d", ratio.x, ratio.y),
			func() bool { p := s.draft.Get().params(); return matchesAspect(p.Width, p.Height, ratio.x, ratio.y) },
			func() { edit(func(d *draft) { applyAspect(d, ratio.x, ratio.y, qualitySelectable(s)) }) }})
	}
	for i := 1; i <= 4; i++ {
		count = append(count, segment{fmt.Sprintf("count-%d", i), fmt.Sprint(i),
			func() bool { return s.draft.Get().params().Count == i }, func() { edit(func(d *draft) { d.Count = numberText(i) }) }})
	}
	spec := func(name core.Node, control core.Node) core.View {
		row := optionsRow(growing(name), control)
		row.Style.Gap = 4
		return core.View{Children: []core.Node{separator(cx), row}}
	}
	quality := core.Show{When: func() bool { return qualitySelectable(s) }, Then: func(cx *core.Scope) core.Node {
		var options []segment
		for _, key := range []string{"low", "medium", "high"} {
			options = append(options, segment{"quality-" + key, qualityName(key), func() bool { return s.draft.Get().Quality == key },
				func() { edit(func(d *draft) { d.Quality = key }) }})
		}
		return spec(label(cx, "质量"), specChips(cx, options...))
	}}
	pixels := optionsRow(
		number("宽度 px", "draft-width", func(d draft) string { return d.Width }, func(d *draft, v string) { d.Width, d.AutoPixels = v, false }),
		label(cx, "×"),
		number("高度 px", "draft-height", func(d draft) string { return d.Height }, func(d *draft, v string) { d.Height, d.AutoPixels = v, false }),
	)
	pixelText := func() string {
		p := s.draft.Get().params()
		return fmt.Sprintf("%d×%d", p.Width, p.Height)
	}
	aspectHeading := optionsRow(label(cx, "画幅"), text(cx, func() string {
		p := s.draft.Get().params()
		return ratioLabel(p.Width, p.Height) + " · " + pixelText()
	}, 12, core.FontWeightMedium, 1, muted))
	aspectHeading.Style.JustifyContent = core.JustifySpaceBetween
	aspectSection := core.View{Style: core.Style{Gap: 8}, Children: []core.Node{aspectHeading, aspectTiles(cx, aspect)}}
	var tiers []segment
	for _, tier := range []string{"1K", "2K", "4K"} {
		tiers = append(tiers, segment{"res-" + strings.ToLower(tier), tier, func() bool {
			p := s.draft.Get().params()
			return resolutionTier(p.Width, p.Height) == tier
		}, func() { edit(func(d *draft) { applyResolutionTier(d, tier, qualitySelectable(s)) }) }})
	}
	togglePx := circleButton(cx, "toggle-custom-px", "自定义宽高像素", func() *core.SVG {
		if a.customPxOpen.Get() {
			return lucide.ChevronUp()
		}
		return lucide.ChevronDown()
	}, false, func() {
		if a.customPxOpen.GetUntracked() {
			a.cx.DismissKeyboard()
		}
		a.customPxOpen.Set(!a.customPxOpen.GetUntracked())
	})
	togglePx.Expanded, togglePx.Expandable = a.customPxOpen.Get, func() bool { return true }
	tierChips := specChips(cx, tiers...)
	tierChips.Style.Gap = 2
	tierRow := optionsRow(tierChips, togglePx)
	tierRow.Style.Gap = 2
	dimensions := text(cx, func() string { return pixelText() + " px" }, 10.5, core.FontWeightMedium, 1, muted)
	dimensions.Style.FontVariant = core.FontTabularNums
	sizeLabel := core.View{Children: []core.Node{label(cx, "分辨率"), dimensions}}
	body := core.Scroll{Style: core.Style{MinHeight: core.Pt(0), FlexShrink: 1},
		StyleFunc: func() core.Style {
			return core.Style{MaxHeight: core.Pt(max(56, availableHeight(cx)-160))}
		},
		Children: []core.Node{core.View{Style: core.Style{Gap: 10, Padding: core.Edges{Bottom: 2}}, Children: []core.Node{
			promptWell, aspectSection, spec(sizeLabel, tierRow),
			core.Show{When: a.customPxOpen.Get, Then: func(*core.Scope) core.Node { return pixels }},
			spec(label(cx, "张数"), specChips(cx, count...)), quality,
		}}}}
	done := circleButton(cx, "edit-draft", "关闭设置面板", lucide.X, false, func() {
		a.cx.DismissKeyboard()
		a.closeComposer()
	})
	header := optionsRow(a.referenceStrip(cx, s), a.syncReferenceButton(cx, s), done)
	header.Style.Gap = 4
	return floatingSheet(cx, "draft-editor", sheetGrabber(cx), header, body, a.generateButton(cx, s, false),
		caption(cx, func() string { return a.composerStatus(s) }))
}

func resolutionTier(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	switch max(w, h) {
	case 1024:
		return "1K"
	case 2048:
		return "2K"
	case 4096:
		return "4K"
	default:
		return ""
	}
}

func applyResolutionTier(d *draft, tier string, apiSizes bool) {
	long := 0
	switch tier {
	case "1K":
		long = 1024
	case "2K":
		long = 2048
	case "4K":
		long = 4096
	default:
		return
	}
	p := d.params()
	w, h := p.Width, p.Height
	if min(w, h) <= 0 {
		w, h = 1, 1
	}
	for _, ratio := range aspectPresets {
		if matchesAspect(w, h, ratio.x, ratio.y) {
			w, h = ratio.x, ratio.y
			break
		}
	}
	applyLongEdge(d, w, h, long, apiSizes)
}

func applyLongEdge(d *draft, x, y, long int, apiSizes bool) {
	grid := 1
	if apiSizes {
		grid = 16
	}
	dimension := func(side int) string {
		pixels := int(math.Round(float64(long)*float64(side)/float64(max(x, y))/float64(grid))) * grid
		return numberText(max(64, pixels))
	}
	d.Width, d.Height, d.AutoPixels = dimension(x), dimension(y), false
}

func applyAspect(d *draft, x, y int, apiSizes bool) {
	d.AutoPixels = false
	p := d.params()
	if resolutionTier(p.Width, p.Height) != "" {
		applyLongEdge(d, x, y, max(p.Width, p.Height), apiSizes)
		return
	}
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
