package main

import (
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func (a *phone) haptic(h core.Haptic) { a.cx.PlayHaptic(h) }

func transition(cx *core.Scope, duration time.Duration, properties core.TransitionProperty) core.Style {
	if cx.Env().ReduceMotion() {
		return core.Style{}
	}
	return core.Style{Transition: core.Transition{Duration: duration, Easing: core.EaseOut, Properties: properties}}
}

func controlTransition(cx *core.Scope) core.Transition {
	return transition(cx, 150*time.Millisecond, core.TransitionBackground|core.TransitionOpacity|core.TransitionBorder).Transition
}

func (a *phone) animateLayout() {
	if !a.cx.Env().ReduceMotion() {
		spring := core.LayoutTransition{Curve: core.LayoutSpring, Response: 220 * time.Millisecond, DampingRatio: .9}
		a.cx.AnimateLayout(core.LayoutAnimation{Update: &spring})
	}
}

func (a *phone) setConnection(state connectionState) {
	if a.connection.GetUntracked() != state {
		a.animateLayout()
		a.connection.Set(state)
	}
}

func routeEntrance(cx *core.Scope, previous, route string, node core.Node) core.Node {
	style := core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}
	if previous == "" || core.Untracked(cx, cx.Env().ReduceMotion) {
		return core.View{Style: style, Children: []core.Node{node}}
	}
	opacity := core.NewAnimatedValue(cx, 0)
	timing := core.TimingConfig{Duration: 220 * time.Millisecond, Easing: core.BezierEasing(core.Curve{X1: .22, Y1: 1, X2: .36, Y2: 1})}
	style.Animated = &core.AnimatedStyle{Opacity: opacity}
	animations := []*core.Animation{core.Timing(opacity, 1, timing)}
	switch {
	case route == "setup":
		y := core.NewAnimatedValue(cx, 28)
		style.Animated.TranslateY = y
		animations = append(animations, core.Timing(y, 0, timing))
	case previous != "setup":
		offset := 28.
		if route == "directory" || strings.HasPrefix(previous, "tasks:") {
			offset = -24
		}
		x := core.NewAnimatedValue(cx, offset)
		style.Animated.TranslateX = x
		animations = append(animations, core.Timing(x, 0, timing))
	}
	cx.StartAnimation(core.Parallel(animations...), nil)
	return core.View{Style: style, Children: []core.Node{node}}
}

func sheetBottom(cx *core.Scope) core.Length {
	// Overlay covers the window, while the board already sits inside interfaceView's safe area.
	return core.Pt(max(core.Insets(cx).Bottom, cx.Env().KeyboardHeight()) + 8)
}

func sheetBackdrop(cx *core.Scope) core.Style {
	if cx.Dark() {
		return core.Style{Background: core.RGBA(0, .45)}
	}
	return core.Style{Background: core.RGBA(0xF7F7F5, .5)}
}

func (a *phone) draftSheet(cx *core.Scope, s *boardSession, voiceVisible func() bool) core.Node {
	return base.Sheet{
		TestID: "draft-sheet", Label: "生图草稿",
		Open:         func() bool { return a.composerOpen.Get() && !a.recording.Get() && !voiceVisible() },
		CloseOnSwipe: true,
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open && a.composerOpen.GetUntracked() {
				a.closeComposer()
			}
		},
		BackdropStyleFunc: func() core.Style { return sheetBackdrop(cx) },
		PopupStyleFunc: func() core.Style {
			return core.Style{Left: core.Pt(10), Right: core.Pt(10), Bottom: sheetBottom(cx)}
		},
		Children: []core.Node{a.draftEditor(cx, s)},
	}
}

// visibilityMotion keeps the layer mounted through its last visible frame.
func visibilityMotion(cx *core.Scope, open func() bool, fade *core.AnimatedValue, in, out time.Duration, drag *core.AnimatedValue) func() bool {
	shown := core.NewSignal(cx, false)
	var cancel func() bool
	var run *core.AnimationRun
	var generation uint64
	cx.Effect(func() {
		on, reduced := open(), cx.Env().ReduceMotion()
		cx.Untrack(func() {
			generation++
			current := generation
			if run != nil {
				run.Stop()
				run = nil
			}
			if cancel != nil {
				cancel()
				cancel = nil
			}
			if !on && !shown.Get() {
				return
			}
			target, duration, curve := 0., out, core.EaseIn
			if on {
				shown.Set(true)
				target, duration, curve = 1, in, core.EaseOut
			}
			if reduced {
				fade.Set(target)
				if drag != nil {
					drag.Set(0)
				}
				shown.Set(on)
				return
			}
			timing := core.TimingConfig{Duration: duration, Easing: core.BezierEasing(curve)}
			motion := core.Timing(fade, target, timing)
			if drag != nil {
				motion = core.Parallel(motion, core.Timing(drag, 0, timing))
			}
			gone := func() {
				if !on && generation == current {
					shown.Set(false)
				}
			}
			run = cx.StartAnimation(motion, func(finished bool) {
				if finished {
					gone()
				}
			})
			if !on {
				cancel = cx.AfterFunc(out, gone)
			}
		})
	})
	return shown.Get
}

func animatePopover(cx *core.Scope, open func() bool, build func(*core.Scope) core.View) core.Node {
	fade := core.NewAnimatedValue(cx, 0)
	visible := visibilityMotion(cx, open, fade, 180*time.Millisecond, 140*time.Millisecond, nil)
	return core.Show{When: visible, Then: func(cx *core.Scope) core.Node {
		view := build(cx)
		view.Style.Animated = &core.AnimatedStyle{
			Opacity: fade, TranslateY: core.Mul(core.Sub(core.Constant(1), fade), core.Constant(-6)),
			Scale: core.Add(core.Constant(.98), core.Mul(fade, core.Constant(.02))),
		}
		return view
	}}
}

func (a *phone) animatedVoiceSheet(cx *core.Scope, s *boardSession) (core.Node, func() bool) {
	capture := core.NewMemo(cx, func() *speechCapture {
		if a.recording.Get() && a.capture != nil && a.capture.board == s {
			return a.capture
		}
		return nil
	})
	display := core.NewSignal[*speechCapture](cx, nil)
	fade, drag, extent := core.NewAnimatedValue(cx, 0), core.NewAnimatedValue(cx, 0), core.NewAnimatedValue(cx, 400)
	visible := visibilityMotion(cx, func() bool {
		if c := capture.Get(); c != nil {
			display.Set(c)
			return true
		}
		return false
	}, fade, 280*time.Millisecond, 200*time.Millisecond, drag)
	left := core.Interpolate(fade, core.Interpolation{Input: []float64{0, 1}, Output: []float64{1, 0}})
	down := core.Interpolate(drag, core.Interpolation{Input: []float64{0, 1}, Output: []float64{0, 1}, ExtrapolateRight: core.ExtrapolateExtend})
	offset := core.Add(core.Mul(extent, left), down)
	opacity := core.Interpolate(core.Sub(fade, core.Div(down, extent)), core.Interpolation{Input: []float64{0, 1}, Output: []float64{0, 1}})
	layer := core.Show{When: visible, Then: func(cx *core.Scope) core.Node {
		backdrop := core.View{
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(0), Bottom: core.Pt(0),
				Animated: &core.AnimatedStyle{Opacity: opacity}},
			StyleFunc: func() core.Style { return sheetBackdrop(cx) },
			OnPress:   func(core.PressEvent) {}, NoFocus: true,
		}
		var height core.Points = 400
		panel := core.View{
			Accessible: true, Role: core.RoleDialog, Label: "语音输入", TestID: "voice-sheet",
			Style:     core.Style{Position: core.Absolute, Left: core.Pt(10), Right: core.Pt(10), Animated: &core.AnimatedStyle{TranslateY: offset}},
			StyleFunc: func() core.Style { return core.Style{Bottom: sheetBottom(cx)} },
			OnLayout: func(b core.Bounds) {
				height = max(1, b.Size.Height)
				extent.Set(float64(height + max(core.Insets(cx).Bottom, cx.Env().KeyboardHeight()) + 8))
			},
			OnPress: func(core.PressEvent) {}, NoFocus: true,
			PanValues:        core.AnimatedXY{Y: drag},
			PanActivation:    core.PanActivation{ActiveOffsetY: 8, FailOffsetX: 12},
			PanScrollHandoff: true,
			OnPan: func(e core.PanEvent) {
				if e.Phase != core.GestureEnded && e.Phase != core.GestureCancelled {
					return
				}
				if capture.GetUntracked() == nil {
					return
				}
				distance := max(e.Values.Y, 0)
				if e.Phase == core.GestureEnded && distance > 0 && (distance >= height*.3 || e.Velocity.Y >= 800) {
					a.cancelSpeech()
					return
				}
				if cx.Env().ReduceMotion() {
					drag.Set(0)
				} else {
					cx.StartAnimation(core.Timing(drag, 0, core.TimingConfig{Duration: 180 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}), nil)
				}
			},
			Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
				return a.voiceHUD(cx, display.Get())
			})},
		}
		preview := core.Dynamic(func(cx *core.Scope) core.Node {
			c := display.Get()
			if len(c.target.References) == 0 || availableHeight(cx) < 740 {
				return nil
			}
			ref := c.target.References[0]
			name := func() string { label, _ := referenceName(s, ref); return "A · " + label }
			return core.View{TestID: "voice-reference-preview", PointerEvents: core.PointerEventsNone,
				Style: core.Style{Position: core.Absolute, Top: core.Pct(22), AlignSelf: core.AlignCenter,
					AlignItems: core.AlignCenter, CornerRadius: 24, Gap: 6, Padding: core.All(10),
					Animated: &core.AnimatedStyle{Opacity: opacity}},
				StyleFunc: func() core.Style { return floatSurface(cx) },
				Children: []core.Node{a.cachedThumbnail(cx, s, static(ref.AssetVersionID), 100, lucide.Image, 17),
					text(cx, name, 12, core.FontWeightSemibold, 1, ink)},
			}
		})
		return core.Overlay{PointerEvents: core.PointerEventsBoxNone,
			Style:    core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)},
			OnCancel: a.cancelSpeech, Children: []core.Node{backdrop, preview, panel}}
	}}
	return layer, visible
}
