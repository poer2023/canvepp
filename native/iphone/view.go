package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type palette struct {
	dark                                    bool
	canvas, surface, field, rule, dot, edge core.Color
	ink, muted, accent, button, onButton    core.Color
	green, warning, red, selected, down     core.Color
}

func colors(cx *core.Scope) palette {
	c := core.RGB
	if cx.Dark() {
		return palette{dark: true, canvas: c(0x202020), surface: c(0x292929), field: c(0x333333),
			rule: c(0x444444), dot: c(0x3f3f3f), edge: c(0x6e7581), ink: c(0xf4f4f4), muted: c(0xb8b8b8),
			accent: c(0x94b4ff), button: c(0x9dbaff), onButton: c(0x132347), green: c(0x7cce9e),
			warning: c(0xffbe83), red: c(0xffa8a2), selected: c(0x394866), down: c(0x444444)}
	}
	return palette{canvas: c(0xffffff), surface: c(0xf6f6f6), field: c(0xebebeb),
		rule: c(0xe1e1e1), dot: c(0xe3e5e9), edge: c(0x949caa), ink: c(0x202020), muted: c(0x626262),
		accent: c(0x2952ba), button: c(0x2550b8), onButton: c(0xffffff), green: c(0x226941),
		warning: c(0x8c4b12), red: c(0x9f291e), selected: c(0xdce6ff), down: c(0xe2e2e2)}
}

func static(s string) func() string { return func() string { return s } }

func ink(cx *core.Scope) core.Color   { return colors(cx).ink }
func muted(cx *core.Scope) core.Color { return colors(cx).muted }

func text(cx *core.Scope, f func() string, size core.Points, weight core.FontWeight, lines int, color func(*core.Scope) core.Color) core.Text {
	return core.Text{ContentFunc: f, MaxLines: lines, Style: core.Style{FontSize: size, FontWeight: weight, FlexShrink: 1, MinWidth: core.Pt(0)},
		StyleFunc: func() core.Style { return core.Style{Color: color(cx)} }}
}

func label(cx *core.Scope, s string) core.Text {
	return text(cx, static(s), 13, core.FontWeightMedium, 1, muted)
}

func title(cx *core.Scope, value func() string, size core.Points) core.Text {
	n := text(cx, value, size, core.FontWeightSemibold, 1, ink)
	n.Role = core.RoleHeader
	return n
}

type actionStyle uint8

const (
	plain actionStyle = iota
	field
	primary
)

func button(cx *core.Scope, id string, name func() string, glyph func() *core.SVG, visibleText bool, kind actionStyle, disabled, selected func() bool, press func()) core.View {
	fg := func() core.Color {
		p := colors(cx)
		if kind == primary {
			return p.onButton
		}
		if selected != nil && selected() {
			return p.accent
		}
		return p.ink
	}
	var children []core.Node
	if glyph != nil {
		children = append(children, ui.Icon(glyph, 18, fg))
	}
	if visibleText {
		children = append(children, text(cx, name, 14, core.FontWeightSemibold, 1, func(*core.Scope) core.Color { return fg() }))
	}
	padding := core.Edges{}
	if visibleText {
		padding = core.Symmetric(0, 13)
	}
	return core.View{
		TestID: id, Role: core.RoleButton, LabelFunc: name, Accessible: true,
		Disabled: disabled, Selected: selected, OnPress: func(core.PressEvent) { press() },
		Style: core.Style{Height: core.Pt(44), MinWidth: core.Pt(44), Padding: padding,
			Direction: core.Row, Gap: 7, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 8},
		StyleFunc: func() core.Style {
			p := colors(cx)
			var bg core.Color
			switch {
			case kind == primary:
				bg = p.button
			case selected != nil && selected():
				bg = p.selected
			case kind == field:
				bg = p.field
			}
			pressed := core.Style{Background: p.down}
			if kind == primary {
				pressed = core.Style{Opacity: core.Alpha(0.8)}
			}
			return core.Style{Background: bg, Active: &pressed, Disabled: &core.Style{Opacity: core.Alpha(0.5)},
				FocusVisible: &core.Style{OutlineWidth: 2, OutlineColor: p.accent}}
		}, Children: children,
	}
}

func caption(cx *core.Scope, value func() string) core.Node {
	t := text(cx, value, 13, core.FontWeightNormal, 2, muted)
	t.Role = core.RoleStatus
	return core.Show{When: func() bool { return value() != "" }, Then: func(*core.Scope) core.Node { return t }}
}

func statusName(state connectionState) string {
	switch state {
	case online:
		return "已连接"
	case offline:
		return "电脑离线"
	case revoked:
		return "配对已撤销"
	default:
		return "正在连接…"
	}
}

func (a *phone) status(cx *core.Scope) core.Node {
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
		core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 3},
			StyleFunc: func() core.Style {
				p := colors(cx)
				dot := p.muted
				switch a.connection.Get() {
				case online:
					dot = p.green
				case revoked, offline:
					dot = p.warning
				}
				return core.Style{Background: dot}
			}},
		text(cx, func() string { return statusName(a.connection.Get()) }, 11, core.FontWeightMedium, 1, muted),
	}}
}

func (a *phone) interfaceView() core.Node {
	cx := a.cx
	return core.View{
		Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), PaddingEnv: core.EnvAll(core.EnvSafeArea)},
		StyleFunc: func() core.Style {
			insets := core.EnvAll(core.EnvSafeArea)
			if cx.Env().KeyboardHeight() > 0 {
				insets.Bottom = core.EnvKeyboard
			}
			return core.Style{Background: colors(cx).surface, PaddingEnv: insets}
		},
		Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			if !a.paired.Get() || a.setup.Get() {
				return a.setupView(cx)
			}
			if id := a.active.Get(); id != "" {
				s := a.session(id)
				if a.showTasks.Get() {
					return a.taskView(cx, s)
				}
				return a.boardView(cx, s)
			}
			return a.projectView(cx)
		})},
	}
}

func inputStyle(cx *core.Scope) core.Style {
	p := colors(cx)
	return core.Style{Background: p.field, Color: p.ink, PlaceholderColor: p.muted,
		CornerRadius: 8, Focus: &core.Style{OutlineWidth: 1, OutlineColor: p.accent}}
}

func (a *phone) setupView(cx *core.Scope) core.Node {
	closeSetup := func() {
		a.cx.DismissKeyboard()
		a.setup.Set(false)
		a.invite.Set("")
		a.address.Set("")
		a.setupError.Set("")
	}
	ready, paired := a.ready.Get(), a.paired.Get()
	header := []core.Node{}
	if paired {
		header = append(header, button(cx, "close-connection", static("返回"), lucide.ChevronLeft, false, plain, a.setupBusy.Get, nil, closeSetup))
	}
	header = append(header, title(cx, static("连接电脑"), 22))
	children := []core.Node{
		core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7, MinHeight: core.Pt(54)}, Children: header},
	}
	if !ready {
		children = append(children, core.Dynamic(func(cx *core.Scope) core.Node {
			if msg := a.setupError.Get(); msg != "" {
				return core.Group{
					caption(cx, static(msg)),
					button(cx, "retry-keychain", static("重试"), lucide.RefreshCw, true, field, nil, nil, a.loadPairing),
				}
			}
			return caption(cx, static("正在读取配对信息…"))
		}))
	} else {
		if paired {
			children = append(children, a.status(cx),
				core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: []core.Node{
					button(cx, "reconnect", static("重新连接"), lucide.RefreshCw, true, field, a.setupBusy.Get, nil, func() {
						a.connect()
						closeSetup()
					}),
				}},
				label(cx, "手动地址"),
				core.Input{TestID: "manual-address", Label: "电脑的 HTTPS 地址", Value: a.address.Get, OnChange: a.address.Set,
					Placeholder: "主机名或 IP:端口", KeyboardType: core.KeyboardURL, AutoCapitalize: core.AutoCapitalizeNone,
					NoAutoCorrect: true, Disabled: a.setupBusy.Get, ReturnKeyType: core.ReturnKeyDone,
					OnSubmit:  func(string) { a.saveAddress() },
					Style:     core.Style{Height: core.Pt(48), FontSize: 15, Padding: core.Symmetric(0, 12)},
					StyleFunc: func() core.Style { return inputStyle(cx) }},
				button(cx, "remember-address", static("连接并保存地址"), nil, true, field, func() bool {
					return a.setupBusy.Get() || strings.TrimSpace(a.address.Get()) == ""
				}, nil, a.saveAddress),
			)
		} else {
			children = append(children, caption(cx, static("在电脑的 Canvepp 设置中打开「连接 iPhone」。")))
		}
		children = append(children, label(cx, "配对链接"),
			core.Input{TestID: "invite-link", Label: "Canvepp 配对链接", Placeholder: "粘贴或手动输入", Value: a.invite.Get,
				Masked: true, MaxLength: 8192, KeyboardType: core.KeyboardURL, AutoCapitalize: core.AutoCapitalizeNone,
				NoAutoCorrect: true, Disabled: a.setupBusy.Get, ReturnKeyType: core.ReturnKeyDone,
				OnChange:  func(value string) { a.invite.Set(value); a.setupError.Set("") },
				OnSubmit:  func(string) { a.pair() },
				Style:     core.Style{Height: core.Pt(48), FontSize: 15, Padding: core.Symmetric(0, 12)},
				StyleFunc: func() core.Style { return inputStyle(cx) }},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8, Wrap: core.Wrap}, Children: []core.Node{
				button(cx, "scan-invite", static("扫描二维码"), lucide.ScanLine, true, field,
					func() bool { return a.setupBusy.Get() || !cx.Env().CanScanCode() }, nil, a.scanInvite),
				button(cx, "paste-invite", static("粘贴"), lucide.ClipboardPaste, true, field, a.setupBusy.Get, nil, func() {
					a.cx.ReadClipboard(func(text string) {
						if strings.TrimSpace(text) != "" {
							a.useInvite(text)
						}
					})
				}),
			}},
			button(cx, "confirm-pair", func() string {
				if a.setupBusy.Get() {
					return "正在连接…"
				}
				return "确认配对"
			}, nil, true, primary, func() bool { return a.setupBusy.Get() || strings.TrimSpace(a.invite.Get()) == "" }, nil, a.pair),
			caption(cx, a.setupError.Get),
		)
	}
	return core.Scroll{TestID: "connection-page", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}, Children: []core.Node{
		core.View{Style: core.Style{Gap: 12, Padding: core.Edges{Top: 12, Left: 20, Right: 20, Bottom: 24},
			Width: core.Pct(100), MaxWidth: core.Pt(520), AlignSelf: core.AlignCenter}, Children: children},
	}}
}

func (a *phone) projectView(cx *core.Scope) core.Node {
	header := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Padding: core.Edges{Left: 18, Right: 10, Top: 6, Bottom: 8}}, Children: []core.Node{
		core.View{Style: core.Style{FlexGrow: 1, Gap: 3}, Children: []core.Node{title(cx, static("画布"), 24), a.status(cx)}},
		button(cx, "desktop-microphone", static("对电脑当前画布说话"), lucide.Mic, false, plain,
			func() bool {
				return a.connection.Get() != online || slices.IndexFunc(a.projects.Get(), func(p companion.Project) bool { return p.Current }) < 0
			}, nil, a.speakToDesktop),
		button(cx, "connection-options", static("连接电脑"), lucide.Monitor, false, plain, nil, nil, func() { a.setup.Set(true) }),
	}}
	rows := core.Each(a.projects.Get, func(p companion.Project) string { return p.ID }, func(cx *core.Scope, item func() companion.Project, _ func() int) core.Node {
		return core.View{
			Role: core.RoleButton, TestID: "project-" + item().ID, Accessible: true, LabelFunc: func() string { return item().Name },
			OnPress: func(core.PressEvent) { a.openBoard(item().ID) },
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, MinHeight: core.Pt(58),
				Padding: core.Symmetric(0, 16), Borders: core.Edges{Bottom: 1}},
			StyleFunc: func() core.Style {
				p := colors(cx)
				return core.Style{BorderColor: p.rule, Background: p.canvas, Active: &core.Style{Background: p.down},
					FocusVisible: &core.Style{OutlineWidth: 2, OutlineColor: p.accent}}
			},
			Children: []core.Node{
				ui.Icon(lucide.PanelsTopLeft, 20, func() core.Color { return muted(cx) }),
				core.View{Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0)}, Children: []core.Node{
					text(cx, func() string { return item().Name }, 16, core.FontWeightMedium, 2, ink),
				}},
				ui.Icon(lucide.ChevronRight, 16, func() core.Color { return muted(cx) }),
			},
		}
	})
	empty := core.Show{When: func() bool { return len(a.projects.Get()) == 0 }, Then: func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(16)}, Children: []core.Node{caption(cx, func() string {
			switch a.connection.Get() {
			case online:
				return "电脑上还没有已保存的画布。"
			case connecting:
				return "正在读取电脑上的画布…"
			default:
				return "连接电脑后可打开画布。"
			}
		})}}
	}}
	return core.View{
		TestID: "project-directory", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{header, core.Scroll{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), Margin: core.Edges{Left: 6, Right: 6, Bottom: 6},
			CornerRadius: 10, Overflow: core.Hidden},
			StyleFunc: func() core.Style { return core.Style{Background: colors(cx).canvas} }, Children: []core.Node{rows, empty}},
			caption(cx, a.storeError.Get),
		},
	}
}

func (a *phone) speakToDesktop() {
	for _, p := range a.projects.GetUntracked() {
		if p.Current {
			a.openBoard(p.ID)
			a.desktopMic = p.ID // Start only after the fresh desktop selection arrives.
			return
		}
	}
}

func (a *phone) boardView(cx *core.Scope, s *boardSession) core.Node {
	openTasks := func() {
		a.cx.DismissKeyboard()
		a.desktopMic = ""
		a.showTasks.Set(true)
	}
	header := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, MinHeight: core.Pt(54), Padding: core.Symmetric(0, 6), Gap: 2}, Children: []core.Node{
		button(cx, "project-back", static("返回画布目录"), lucide.ChevronLeft, false, plain, nil, nil, a.backToProjects),
		core.View{Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0), Gap: 2}, Children: []core.Node{
			title(cx, func() string {
				if board := s.board.Get(); board != nil && board.Name != "" {
					return board.Name
				}
				return a.projectName(s.id)
			}, 17),
			a.status(cx),
		}},
		button(cx, "refresh-board", static("重新读取画布"), lucide.RefreshCw, false, plain, nil, nil, func() {
			if l := a.link; l != nil && l.client != nil {
				a.refreshBoard(l, s.id)
			} else {
				a.connect()
			}
		}),
		button(cx, "board-tasks", static("查看任务与回执"), lucide.ListTodo, false, plain, func() bool { return a.speech.Get() != "" }, nil, openTasks),
	}}
	center := func() core.Point { return core.Point{X: s.size.Width / 2, Y: s.size.Height / 2} }
	tools := core.View{
		Style: core.Style{Position: core.Absolute, Bottom: core.Pt(7), Right: core.Pt(7), Direction: core.Row,
			CornerRadius: 9, Borders: core.All(1), AlignItems: core.AlignCenter},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Background: p.surface, BorderColor: p.rule}
		},
		Children: []core.Node{
			button(cx, "canvas-multi", static("按顺序多选参考图"), lucide.ListChecks, false, plain, nil, s.multi.Get,
				func() { s.multi.Set(!s.multi.GetUntracked()) }),
			button(cx, "focus-desktop", static("在电脑上定位选中节点"), lucide.LocateFixed, false, plain,
				func() bool { return s.selectedTarget().NodeID == "" || a.connection.Get() != online }, nil,
				func() { a.focusDesktop(s, s.selectedTarget().NodeID) }),
			button(cx, "canvas-zoom-out", static("缩小画布"), lucide.Minus, false, plain, nil, nil, func() { a.zoomBy(s, center(), 1/1.25) }),
			button(cx, "canvas-fit", func() string {
				i := int(math.Round(s.view.Get().Zoom * 100))
				if i > 0 {
					return fmt.Sprintf("%d%%，适应画布", i)
				}
				return "适应画布"
			}, lucide.Maximize2, false, plain, nil, nil, func() { a.fitBoard(s) }),
			button(cx, "canvas-zoom-in", static("放大画布"), lucide.Plus, false, plain, nil, nil, func() { a.zoomBy(s, center(), 1.25) }),
		},
	}
	stage := core.View{
		Style: core.Style{FlexGrow: 1, FlexShrink: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0), Overflow: core.Hidden,
			Margin: core.Edges{Left: 6, Right: 6, Bottom: 6}, CornerRadius: 10},
		Children: []core.Node{a.canvasSurface(cx, s), tools, core.View{
			PointerEvents: core.PointerEventsNone,
			Style:         core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(12), Right: core.Pt(12)},
			Children: []core.Node{caption(cx, func() string {
				if e := s.boardError.Get(); e != "" {
					return e
				}
				if b := s.board.Get(); b == nil {
					if a.connection.Get() == online {
						return "正在载入画布…"
					}
					return "画布将在电脑上线后载入。"
				} else if len(b.Nodes) == 0 {
					return "这张画布没有节点。"
				}
				return ""
			})},
		}},
	}
	return core.View{TestID: "board-page", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{header, stage, a.composerView(cx, s)}}
}

func (a *phone) pinnedTarget(s *boardSession) *selectionTarget {
	if a.speech.Get() != "" && a.capture != nil && a.capture.board == s {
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

func (a *phone) referenceRow(cx *core.Scope, s *boardSession) core.Node {
	chips := core.Each(func() []companion.Reference { return a.visibleTarget(s).References },
		func(ref companion.Reference) string { return ref.NodeID },
		func(cx *core.Scope, item func() companion.Reference, index func() int) core.Node {
			problem := func() bool {
				board := s.board.Get()
				n, ok := findNode(board, item().NodeID)
				return board != nil && (!ok || item().AssetVersionID != n.AssetVersionID)
			}
			name := func() string {
				if problem() {
					return "图片版本已改变"
				}
				if n, ok := findNode(s.board.Get(), item().NodeID); ok {
					return nodeTitle(n)
				}
				return "参考图"
			}
			return core.View{TestID: "reference-" + item().NodeID, Role: core.RoleButton, Accessible: true,
				LabelFunc: func() string { return referenceLabel(index()) + " " + name() },
				Disabled:  func() bool { return s.board.Get() == nil || problem() },
				OnPress:   func(core.PressEvent) { a.focusPhone(s, item().NodeID) },
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(44),
					Padding: core.Symmetric(0, 8), Gap: 6, Width: core.Pt(137), CornerRadius: 8},
				StyleFunc: func() core.Style {
					p := colors(cx)
					return core.Style{Background: p.field, Active: &core.Style{Background: p.down}}
				},
				Children: []core.Node{
					text(cx, func() string { return referenceLabel(index()) }, 12, core.FontWeightBold, 1, func(cx *core.Scope) core.Color { return colors(cx).accent }),
					core.Dynamic(func(cx *core.Scope) core.Node {
						_ = a.thumbs.changed.Get()
						t := a.thumbs.files[thumbnailKey{s.id, item().AssetVersionID}]
						style := core.Style{Width: core.Pt(25), Height: core.Pt(25), CornerRadius: 3,
							Overflow: core.Hidden, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
						if len(t.source.Data) > 0 {
							return core.Image{Source: t.source, Style: style, ResizeMode: core.Cover}
						}
						return core.View{Style: style, Children: []core.Node{ui.Icon(lucide.Image, 15, func() core.Color { return muted(cx) })}}
					}),
					text(cx, name, 12, core.FontWeightMedium, 1, func(cx *core.Scope) core.Color {
						if problem() {
							return colors(cx).warning
						}
						return muted(cx)
					}),
				},
			}
		})
	refs := core.Scroll{Horizontal: true, HideIndicator: true,
		Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0), Height: core.Pt(44)}, Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter, Height: core.Pt(44)}, Children: []core.Node{
				chips, core.Show{When: func() bool { return len(a.visibleTarget(s).References) == 0 }, Then: func(cx *core.Scope) core.Node {
					return label(cx, "无参考图")
				}},
			}},
		}}
	change := core.Show{When: func() bool { return a.pinnedTarget(s) != nil }, Then: func(cx *core.Scope) core.Node {
		return button(cx, "replace-references", static("使用当前选区更新参考"), lucide.RotateCcw, false, plain,
			func() bool {
				return a.speech.Get() != "" || slices.Equal(s.selectedTarget().References, a.visibleTarget(s).References) &&
					s.selectedTarget().NodeID == a.visibleTarget(s).NodeID
			}, nil, func() { a.replaceReferences(s) })
	}}
	locked := core.Show{When: func() bool { return a.pinnedTarget(s) != nil }, Then: func(cx *core.Scope) core.Node {
		return core.View{Accessible: true, Label: "草稿参考已锁定", Children: []core.Node{
			ui.Icon(lucide.LockKeyhole, 15, func() core.Color { return muted(cx) }),
		}}
	}}
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, MinHeight: core.Pt(44)},
		Children: []core.Node{locked, refs, change}}
}
