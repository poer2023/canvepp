package nsview

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

type paneEntrance struct {
	start time.Time
	from  Motion
}

type leavingPane struct {
	node  Element
	start time.Time
}

type paneChildren struct {
	visible []Element
	leaving []leavingPane
}

func (s *Surface) transitionChildren(parent Element, now time.Time, reduced bool) {
	visible := parent.children
	before := parent.state.panes
	var leaving []leavingPane
	if before != nil && !reduced {
		for _, old := range before.leaving {
			if next := findPane(visible, old.node.path); next != nil {
				style, _ := old.style(now)
				next.state.entrance = &paneEntrance{now, Motion{
					X:       float32(style.Transform.TranslateX - next.style.Transform.TranslateX),
					Y:       float32(style.Transform.TranslateY - next.style.Transform.TranslateY),
					Opacity: style.Opacity.Value(),
				}}
			} else if _, playing := old.style(now); playing {
				leaving = append(leaving, old)
			}
		}
		for _, old := range before.visible {
			if findPane(visible, old.path) == nil {
				if retained := retainPane(old); retained != nil {
					leaving = append(leaving, leavingPane{retained, now})
				}
			}
		}
	}
	var next []Element
	for _, child := range visible {
		child.enter(now, reduced)
		s.transitionChildren(child, now, reduced)
		if !reduced && child.transition != nil && child.transition.Exit != nil {
			next = append(next, child)
		}
	}
	if len(leaving) == 0 && len(next) == 0 {
		parent.state.panes = nil
		return
	}
	parent.state.panes = &paneChildren{next, leaving}
	if len(leaving) != 0 {
		children := make([]Element, 0, len(leaving)+len(visible))
		for _, pane := range leaving {
			copy := *pane.node
			copy.style, _ = pane.style(now)
			keepPaneStates(&copy, s.frame)
			children = append(children, &copy)
		}
		parent.children = append(children, visible...)
		parent.context.AnimationFrame()
	}
}

func findPane(children []Element, path string) Element {
	if index := slices.IndexFunc(children, func(e Element) bool { return e.path == path }); index >= 0 {
		return children[index]
	}
	return nil
}

// The old layout and controls remain painted while leaving, with their
// geometry detached from the live layout and their input disabled.
func retainPane(e Element) Element {
	frame, mounted := e.state.ref.Frame()
	if !mounted || frame.Size.Width <= 0 || frame.Size.Height <= 0 || e.kind == kindNative || e.kind == kindOverlay || e.anchor != nil {
		return nil
	}
	pane := freezePane(e)
	pane.style.Margin = core.Edges{}
	pane.style.Right, pane.style.Bottom = core.Length{}, core.Length{}
	pane.Absolute().Left(float32(frame.Origin.X)).Top(float32(frame.Origin.Y)).
		Size(float32(frame.Size.Width), float32(frame.Size.Height))
	return pane
}

func freezePane(e Element) Element {
	copy := *e
	copy.disabled, copy.focus, copy.autofocus = true, false, false
	copy.leaving = true
	copy.style.PointerEvents = core.PointerEventsNone
	copy.label, copy.description = "", ""
	copy.onClick, copy.onChange, copy.onSubmit = nil, nil, nil
	copy.handleInput, copy.textKey, copy.contextMenu, copy.menu = nil, nil, nil, nil
	copy.onKeyDown, copy.onBlur = nil, nil
	if e.state.focused {
		e.state.ref.Blur()
	}
	if e.input != nil {
		value := *e.input
		copy.input = &value
	}
	if e.toggle != nil {
		value := *e.toggle
		copy.toggle = &value
	}
	copy.children = make([]Element, 0, len(e.children))
	for _, child := range e.children {
		if child.kind != kindNative && child.kind != kindOverlay && child.anchor == nil {
			copy.children = append(copy.children, freezePane(child))
		}
	}
	return &copy
}

func keepPaneStates(e Element, frame uint64) {
	e.state.seen = frame
	for _, child := range e.children {
		keepPaneStates(child, frame)
	}
}

func (e Element) enter(now time.Time, reduced bool) {
	t := e.transition
	if reduced || t == nil || t.Enter == nil {
		e.state.entrance = nil
		return
	}
	if e.state.entrance == nil {
		e.state.entrance = &paneEntrance{now, *t.Enter}
	}
	start := e.state.entrance
	p := t.progress(now.Sub(start.start))
	if p < 1 {
		from := start.from
		e.style.Transform.TranslateX += core.Points(from.X * (1 - p))
		e.style.Transform.TranslateY += core.Points(from.Y * (1 - p))
		e.Opacity(from.Opacity + (e.style.Opacity.Value()-from.Opacity)*p)
		e.context.AnimationFrame()
	}
}

func (p leavingPane) style(now time.Time) (core.Style, bool) {
	style := p.node.style
	t := p.node.transition
	progress := t.progress(now.Sub(p.start))
	style.Transform.TranslateX += core.Points(t.Exit.X * progress)
	style.Transform.TranslateY += core.Points(t.Exit.Y * progress)
	opacity := style.Opacity.Value()
	style.Opacity = core.Alpha(opacity + (t.Exit.Opacity-opacity)*progress)
	return style, progress < 1
}

func (t *ElementTransition) progress(age time.Duration) float32 {
	duration := t.Duration
	if duration <= 0 {
		duration = 200 * time.Millisecond
	}
	p := max(0, min(1, float32(age)/float32(duration)))
	if t.Ease != nil {
		return t.Ease(p)
	}
	return EaseOut(p)
}
