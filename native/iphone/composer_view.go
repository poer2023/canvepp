package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func (a *phone) canvasDock(cx *core.Scope, s *boardSession) core.Node {
	return core.Show{When: func() bool { return !a.composerOpen.Get() && !a.recording.Get() }, Then: func(cx *core.Scope) core.Node {
		return core.View{PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(10), Right: core.Pt(10), Bottom: core.Pt(8), Gap: 6},
			Children: []core.Node{
				caption(cx, func() string { return a.composerStatus(s) }),
				core.Show{When: func() bool { return len(a.visibleTarget(s).References) > 0 }, Then: func(cx *core.Scope) core.Node {
					return a.referenceStrip(cx, s, true, func() selectionTarget { return a.visibleTarget(s) })
				}},
				a.readyDock(cx, s),
			},
		}
	}}
}

func draftPromptEmpty(s *boardSession) bool { return strings.TrimSpace(s.draft.Get().Prompt) == "" }

func (a *phone) dockMic(cx *core.Scope, s *boardSession, compact bool) core.View {
	mic := button(cx, "microphone", static("语音输入"), lucide.Mic, !compact, primary,
		func() bool { return s.board.Get() == nil }, nil, func() { a.startCapture(s, s.draftTarget()) })
	return composerAction(mic, compact, true)
}

func composerAction(b core.View, compact, wide bool) core.View {
	b.Style.Height, b.Style.CornerRadius = core.Pt(52), 26
	if compact {
		b.Style.Height, b.Style.Width, b.Style.CornerRadius = core.Pt(44), core.Pt(44), 22
	} else if wide {
		b.Style.FlexGrow, b.Style.FlexBasis, b.Style.FlexShrink = 1, core.Pt(0), 1
	} else {
		b.Style.MinWidth, b.Style.Padding = core.Pt(96), core.Symmetric(0, 18)
	}
	return b
}

func (a *phone) sendingPending(project string) bool {
	_ = a.commands.Get()
	return a.pendingFor(project)
}

func (a *phone) generateButton(cx *core.Scope, s *boardSession, compact bool) core.View {
	pending := func() bool { return a.sendingPending(s.id) }
	label := func() string {
		if pending() {
			return "待确认"
		}
		return "发送"
	}
	b := button(cx, "generate", label, lucide.ArrowUp, !compact, accentAction, func() bool {
		return pending() || s.board.Get() == nil || draftPromptEmpty(s)
	}, nil, func() {
		a.cx.DismissKeyboard()
		a.sendDraft(s, s.draftTarget())
	})
	return composerAction(b, compact, false)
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
	dock := optionsRow(summary, a.dockMic(cx, s, true), a.generateButton(cx, s, true))
	dock.TestID = "canvas-input-dock"
	dock.Style.Height, dock.Style.CornerRadius, dock.Style.Padding, dock.Style.Gap = core.Pt(56), 28, core.All(6), 6
	dock.Style.BorderCurve = core.BorderCurveContinuous
	dock.StyleFunc = func() core.Style { return floatSurface(cx) }
	return dock
}

func (a *phone) pinnedTarget(s *boardSession) *selectionTarget {
	if a.recording.Get() && a.capture != nil && a.capture.board == s {
		return &a.capture.target
	}
	return nil
}

func (a *phone) visibleTarget(s *boardSession) selectionTarget {
	if target := a.pinnedTarget(s); target != nil {
		return *target
	}
	return s.selectedTarget()
}

func (a *phone) referenceStrip(cx *core.Scope, s *boardSession, floating bool, target func() selectionTarget) core.Node {
	references := func() []companion.Reference { return target().References }
	chips := core.Each(references, func(r companion.Reference) string { return r.NodeID }, func(cx *core.Scope, item func() companion.Reference, index func() int) core.Node {
		return a.referenceChip(cx, s, item, index, floating)
	})
	strip := core.Scroll{Horizontal: true, HideIndicator: true,
		Style:    core.Style{FlexShrink: 1, MinWidth: core.Pt(0), Height: core.Pt(44)},
		Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter}, Children: []core.Node{chips}}}}
	if !floating {
		strip.Style.FlexGrow, strip.Style.FlexBasis = 1, core.Pt(0)
		return strip
	}
	// Give the scroller only the room the chips use, leaving the rest of the row open to canvas gestures.
	strip.Style.Width = core.Pt(0)
	strip.StyleFunc = func() core.Style {
		width := core.Points(0)
		for _, ref := range references() {
			width += a.referenceWidth(s, ref) + 107
		}
		return core.Style{Width: core.Pt(width)}
	}
	return core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{Direction: core.Row}, Children: []core.Node{strip}}
}

func referenceName(s *boardSession, ref companion.Reference) (string, bool) {
	board := s.board.Get()
	n, ok := findNode(board, ref.NodeID)
	switch {
	case board != nil && (!ok || n.AssetVersionID != ref.AssetVersionID):
		return "图片版本已改变", true
	case ok:
		return nodeTitle(n), false
	default:
		return "参考图", false
	}
}

func (a *phone) referenceWidth(s *boardSession, ref companion.Reference) core.Points {
	name, _ := referenceName(s, ref)
	return min(108, core.Points(a.cx.MeasureText(name, core.Font{Size: 12.5, Weight: core.FontWeightMedium}).Width))
}

func (a *phone) cachedThumbnail(cx *core.Scope, s *boardSession, version func() string, size core.Points, fallback func() *core.SVG, radius core.Points) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		_ = a.thumbs.changed.Get()
		src := a.thumbs.files[thumbnailKey{s.id, version()}].source
		style := core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: radius, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden,
			FlexShrink: 0, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
		if hasImageSource(src) {
			return core.Image{Source: src, Style: style, ResizeMode: core.Cover}
		}
		return core.View{Style: style, StyleFunc: func() core.Style { return core.Style{Background: colors(cx).cardBg} },
			Children: []core.Node{ui.Icon(fallback, min(18, size), func() core.Color { return muted(cx) })}}
	})
}

func (a *phone) referenceChip(cx *core.Scope, s *boardSession, item func() companion.Reference, index func() int, floating bool) core.Node {
	name := func() string { title, _ := referenceName(s, item()); return title }
	stale := func() bool { _, stale := referenceName(s, item()); return stale }
	shortLabel := text(cx, name, 12.5, core.FontWeightMedium, 1, func(cx *core.Scope) core.Color {
		if stale() {
			return colors(cx).warningText
		}
		return ink(cx)
	})
	shortLabel.Style.MaxWidth = core.Pt(108)
	badge := pill(cx, func() string { return referenceLabel(index()) }, func(p palette) core.Color { return p.onAccent }, func(p palette) core.Color { return p.accent })
	badge.Style.Width, badge.Style.Height, badge.Style.CornerRadius = core.Pt(20), core.Pt(20), 10
	badge.Style.AlignSelf, badge.Style.AlignItems = core.AlignCenter, core.AlignCenter
	badge.Style.JustifyContent, badge.Style.Padding = core.JustifyCenter, core.Edges{}
	locate := core.View{Role: core.RoleButton, Accessible: true, LabelFunc: func() string { return referenceLabel(index()) + " " + name() },
		Disabled: func() bool { return s.board.Get() == nil || stale() }, OnPress: func(core.PressEvent) { a.focusPhone(s, item().NodeID) },
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(44), MinWidth: core.Pt(44),
			Padding: core.Edges{Left: 5}, Gap: 4, CornerRadius: 18, BorderCurve: core.BorderCurveContinuous},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Active: &core.Style{Background: p.cardHover}, FocusVisible: &core.Style{OutlineWidth: 1.5, OutlineColor: p.ink}}
		},
		Children: []core.Node{badge, a.cachedThumbnail(cx, s, func() string { return item().AssetVersionID }, 24, lucide.Image, 7), shortLabel}}
	remove := button(cx, "remove-reference-"+item().NodeID, func() string { return "移除参考图 " + name() }, lucide.X, false, plain,
		a.recording.Get, nil, func() { a.removeReference(s, item()) })
	surface := core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Position: core.Absolute,
		Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(4), Bottom: core.Pt(4), CornerRadius: 18},
		StyleFunc: func() core.Style {
			p := colors(cx)
			style := core.Style{Background: p.cardBg}
			if floating {
				style = floatSurface(cx)
			}
			style.Borders, style.BorderColor = core.All(1), p.accentBorder
			return style
		}}
	return core.View{TestID: "reference-" + item().NodeID,
		Style: core.Style{Direction: core.Row, Height: core.Pt(44), FlexShrink: 0}, Children: []core.Node{surface, locate, remove}}
}

func (a *phone) removeReference(s *boardSession, remove companion.Reference) {
	refs := slices.DeleteFunc(slices.Clone(s.selection.GetUntracked()), func(r companion.Reference) bool { return r == remove })
	if len(refs) != len(s.selection.GetUntracked()) {
		a.haptic(core.HapticLight)
		a.setSelection(s, refs)
	}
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
		return ""
	}, 11.5, core.FontWeightSemibold, 1, muted)
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Height: core.Pt(52),
			Padding: core.Edges{Left: 10, Right: 12}, CornerRadius: 26, BorderCurve: core.BorderCurveContinuous},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).cardBg} },
		Children:  []core.Node{bars, tag},
	}
}

func paramsSummary(p companion.Params, quality bool) string {
	size := resolutionTier(p.Width, p.Height)
	if size == "" {
		size = fmt.Sprintf("%d×%d", p.Width, p.Height)
	}
	summary := fmt.Sprintf("%s · %s · %d 张", ratioLabel(p.Width, p.Height), size, max(1, p.Count))
	if quality && p.Quality != "" {
		summary += " · " + qualityName(p.Quality)
	}
	return summary
}

func (a *phone) parameterDrawer(cx *core.Scope, open func() bool, summary func() string, changed func() bool, content core.Node) core.Node {
	toggle := button(cx, "toggle-params", func() string { return "参数，" + summary() }, nil, false, field, nil, nil, func() {
		a.haptic(core.HapticSelection)
		next := !a.paramsOpen.GetUntracked()
		if !next {
			a.customPxOpen.Set(false)
			a.cx.DismissKeyboard()
		}
		a.paramsOpen.Set(next)
	})
	toggle.Expandable, toggle.Expanded = func() bool { return true }, open
	toggle.Style.Padding, toggle.Style.JustifyContent = core.Symmetric(0, 10), core.JustifyStart
	fg := func(cx *core.Scope) core.Color {
		if changed != nil && changed() {
			return colors(cx).accentInk
		}
		return colors(cx).secondary
	}
	style := toggle.StyleFunc
	toggle.StyleFunc = func() core.Style {
		st := style()
		if changed != nil && changed() {
			p := colors(cx)
			st.Background, st.Borders, st.BorderColor = p.accentSoft, core.All(1), p.accentBorder
		}
		return st
	}
	value := text(cx, summary, 12, core.FontWeightSemibold, 1, fg)
	value.Style.FontVariant = core.FontTabularNums
	value.Style.TextAlign = core.TextAlignEnd
	chevron := core.View{StyleFunc: func() core.Style {
		style := transition(cx, 200*time.Millisecond, core.TransitionTransform)
		if open() {
			style.Transform = core.Transform{Rotate: 180}
		}
		return style
	}, Children: []core.Node{ui.Icon(lucide.ChevronDown, 16, func() core.Color { return fg(cx) })}}
	toggle.Children = []core.Node{ui.Icon(lucide.SlidersHorizontal, 16, func() core.Color { return fg(cx) }),
		text(cx, static("参数"), 13, core.FontWeightSemibold, 1, fg), growing(value), chevron}
	return base.Collapsible{TestID: "composer-params", Open: open, Reveal: func() bool { return true },
		Style: core.Style{Gap: 6}, Children: []core.Node{toggle}, Content: content}
}

type speechDisplay struct {
	transcript, status string
	paramsOpen         bool
}

func (a *phone) voiceHUD(cx *core.Scope, c *speechCapture) core.Node {
	display := core.NewMemo(cx, func() speechDisplay {
		if !a.recording.Get() || a.capture != c {
			return c.exit
		}
		return speechDisplay{a.transcript.Get(), a.speech.Get(), a.paramsOpen.Get()}
	})
	transcript := func() string { return display.Get().transcript }
	heading := func() string {
		if status := display.Get().status; status != "" {
			return status
		}
		return "正在聆听"
	}
	type parsedSpeech struct {
		draft voicecmd.Draft
		err   error
	}
	parsed := core.NewMemo(cx, func() parsedSpeech {
		if t := transcript(); t != "" {
			d, err := c.parse(t)
			return parsedSpeech{d, err}
		}
		return parsedSpeech{draft: c.base}
	})
	params := func() companion.Params { return parsed.Get().draft.Params }
	changes := func() voicecmd.ChangeSummary { return voicecmd.ParseChanges(c.base, parsed.Get().draft) }
	prompt := func() string {
		if transcript() == "" {
			return "说出想要修改的画面或生成参数…"
		}
		if p := parsed.Get().draft.Prompt; p != "" {
			return p
		}
		return "提示词为空"
	}
	hint := func() string {
		result := parsed.Get()
		if result.err != nil {
			return result.err.Error()
		}
		switch result.draft.Action {
		case "generate":
			return "说完立即生成"
		case "focus":
			return "完成后在电脑上定位选中节点"
		default:
			return ""
		}
	}
	hero := text(cx, prompt, 18, core.FontWeightMedium, 4, ink)
	hero.TestID = "voice-prompt"
	hero.Style.MinHeight = core.Pt(48)

	pills := optionsRow(
		voiceParam(cx, "voice-ratio", "画幅", func() string { p := params(); return ratioLabel(p.Width, p.Height) }, func() bool { return changes().RatioChanged }, 1),
		voiceParam(cx, "voice-pixels", "分辨率", func() string { p := params(); return fmt.Sprintf("%d×%d", p.Width, p.Height) }, func() bool { return changes().SizeChanged }, 1.6),
		voiceParam(cx, "voice-count", "张数", func() string { return fmt.Sprintf("%d 张", params().Count) }, func() bool { return changes().CountChanged }, .9),
	)
	pills.Style.Gap = 6
	if c.allowQuality {
		pills.Children = append(pills.Children, voiceParam(cx, "voice-quality", "质量", func() string { return qualityName(params().Quality) },
			func() bool { return changes().QualityChanged }, .9))
	}
	drawer := a.parameterDrawer(cx, func() bool { return display.Get().paramsOpen },
		func() string { return paramsSummary(params(), c.allowQuality) }, func() bool {
			d := changes()
			return d.RatioChanged || d.SizeChanged || d.CountChanged || d.QualityChanged
		}, pills)
	stopping := func() bool { return !a.recording.Get() || display.Get().status != "" }
	stop := button(cx, "microphone", func() string {
		if display.Get().status != "" {
			return "正在转写…"
		}
		return "完成语音输入"
	}, lucide.Check, true, primary, stopping, nil, a.finishSpeech)
	send := button(cx, "voice-send", static("发送"), lucide.ArrowUp, true, accentAction, func() bool {
		result := parsed.Get()
		return stopping() || result.err != nil || result.draft.Action == "focus" ||
			strings.TrimSpace(result.draft.Prompt) == "" || strings.TrimSpace(transcript()) == "" || a.sendingPending(c.board.id)
	}, nil, func() {
		c.sendOnFinish = true
		a.finishSpeech()
	})
	footer := optionsRow(composerAction(stop, false, true), composerAction(send, false, false))
	footer.Style.Gap = 10
	top := optionsRow(dot(func() core.Color { return colors(cx).record }, 8), growing(text(cx, heading, 15, core.FontWeightSemibold, 1, ink)))
	top.Style.FlexGrow = 1
	header := optionsRow(top, circleButton(cx, "cancel-speech", "取消录音", lucide.X, false, a.cancelSpeech))
	if len(c.target.References) > 0 {
		header.Children[0] = a.referenceStrip(cx, c.board, false, func() selectionTarget { return c.target })
	}
	content := []core.Node{hero, caption(cx, hint), drawer, a.voiceWaveform(cx, transcript)}
	if len(c.target.References) > 0 {
		content = append([]core.Node{top}, content...)
	}
	body := core.Scroll{Style: core.Style{MinHeight: core.Pt(0), FlexShrink: 1}, StyleFunc: func() core.Style {
		return core.Style{MaxHeight: core.Pt(max(56, availableHeight(cx)-185))}
	}, Children: []core.Node{core.View{Style: core.Style{Gap: 8}, Children: content}}}
	hud := floatingSheet(cx, "voice-hud", sheetGrabber(cx), header, body, footer)
	return hud
}

func voiceParam(cx *core.Scope, id, labelText string, value func() string, changed func() bool, weight float32) core.View {
	valueLabel := text(cx, value, 13, core.FontWeightBold, 1, func(cx *core.Scope) core.Color {
		if changed() {
			return colors(cx).accentInk
		}
		return ink(cx)
	})
	valueLabel.Style.FontVariant = core.FontTabularNums
	return core.View{TestID: id, Style: core.Style{FlexGrow: weight, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
		MinHeight: core.Pt(50), JustifyContent: core.JustifyCenter, Padding: core.Symmetric(5, 6), Gap: 1, CornerRadius: 14},
		StyleFunc: func() core.Style {
			p := colors(cx)
			if changed() {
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
	return s.message.Get()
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
		cell := button(cx, item.id, static(item.name), nil, false, plain, nil, item.selected, func() { cx.PlayHaptic(core.HapticSelection); item.press() })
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
			return core.Style{Width: core.Pt(44), Background: bg, Transition: controlTransition(cx)}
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
		cell := button(cx, item.id, static(item.name), nil, false, field, nil, item.selected, func() { cx.PlayHaptic(core.HapticSelection); item.press() })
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
		Style: core.Style{Gap: 10, Padding: core.Edges{Top: 12, Left: 16, Right: 16, Bottom: 16},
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
	promptHeading := optionsRow(growing(label(cx, "生图提示词")), clear)
	promptWell := core.View{Style: core.Style{Gap: 4},
		Children: []core.Node{promptHeading, prompt, separator(cx)}}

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
		a.haptic(core.HapticSelection)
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
	controls := core.View{Style: core.Style{Gap: 6}, Children: []core.Node{
		aspectSection, spec(sizeLabel, tierRow),
		base.Collapsible{Open: a.customPxOpen.Get, Reveal: func() bool { return true }, Content: pixels},
		spec(label(cx, "张数"), specChips(cx, count...)), quality,
	}}
	params := a.parameterDrawer(cx, a.paramsOpen.Get, func() string {
		return paramsSummary(s.draft.Get().params(), qualitySelectable(s))
	}, nil, controls)
	body := core.Scroll{Style: core.Style{MinHeight: core.Pt(0), FlexShrink: 1},
		StyleFunc: func() core.Style {
			return core.Style{MaxHeight: core.Pt(max(56, availableHeight(cx)-170))}
		},
		Children: []core.Node{core.View{Style: core.Style{Gap: 10, Padding: core.Edges{Bottom: 2}}, Children: []core.Node{promptWell, params}}}}
	done := circleButton(cx, "close-draft", "关闭生图草稿", lucide.X, false, a.closeComposer)
	references := core.Dynamic(func(cx *core.Scope) core.Node {
		if len(a.visibleTarget(s).References) > 0 {
			return a.referenceStrip(cx, s, false, func() selectionTarget { return a.visibleTarget(s) })
		}
		return growing(title(cx, static("生图草稿"), 15))
	})
	header := optionsRow(references, done)
	header.Style.Gap = 4
	footer := optionsRow(a.dockMic(cx, s, false), a.generateButton(cx, s, false))
	footer.Style.Gap = 10
	return floatingSheet(cx, "draft-editor", sheetGrabber(cx), header, body, footer,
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
