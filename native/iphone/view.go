package main

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type palette struct {
	dark                                                           bool
	pageBg, canvasBg, cardBg, cardHover                            core.Color
	surface, surfaceElevated, separator, rim                       core.Color
	ink, onPrimary, secondary, tertiary                            core.Color
	accent, accentInk, accentSoft, accentBorder, onAccent          core.Color
	record, success, successText, warning, warningText, generating core.Color
}

func colors(cx *core.Scope) palette {
	c := core.RGB
	if cx.Dark() {
		return palette{
			dark: true, pageBg: c(0x0E0E10), canvasBg: c(0x121215), cardBg: c(0x1A1A1E), cardHover: c(0x24242A),
			surface: c(0x1F1F24), surfaceElevated: c(0x282830), separator: c(0x2B2B31), rim: core.RGBA(0xFFFFFF, .08),
			ink: c(0xF5F5F2), onPrimary: c(0x141413), secondary: c(0x9E9E98), tertiary: c(0x64646C),
			accent: c(0x6094FF), accentInk: c(0xC2D7FF), accentSoft: core.RGBA(0x6094FF, .16),
			accentBorder: core.RGBA(0x6094FF, .28), onAccent: c(0x141413),
			record: c(0xFF6B5E), success: c(0x34C77B), successText: c(0x5CE09A),
			warning: c(0xF59E0B), warningText: c(0xF5B942), generating: c(0x222228),
		}
	}
	return palette{
		pageBg: c(0xFFFFFF), canvasBg: c(0xF7F7F5), cardBg: c(0xF4F4F2), cardHover: c(0xEAEAE6),
		surface: c(0xFFFFFF), surfaceElevated: c(0xFFFFFF), separator: c(0xEAE9E5),
		ink: c(0x141413), onPrimary: c(0xFFFFFF), secondary: c(0x5F5F5B), tertiary: c(0x8A8A84),
		accent: c(0x2463EB), accentInk: c(0x1D4ED8), accentSoft: c(0xEDF3FF), accentBorder: c(0xD6E4FF), onAccent: c(0xFFFFFF),
		record: c(0xE04538), success: c(0x22A06B), successText: c(0x157A50),
		warning: c(0xD97706), warningText: c(0xB45309), generating: c(0xEAE9E4),
	}
}

func floatSurface(cx *core.Scope) core.Style {
	p := colors(cx)
	return core.Style{Background: p.surface, Borders: core.All(1), BorderColor: p.separator}
}

func dot(color func() core.Color, size core.Points) core.View {
	return core.View{PointerEvents: core.PointerEventsNone,
		Style:     core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, FlexShrink: 0},
		StyleFunc: func() core.Style { return core.Style{Background: color()} }}
}

func separator(cx *core.Scope) core.View {
	return core.View{Style: core.Style{Height: core.Pt(1), FlexShrink: 0},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).separator} }}
}

func static(s string) func() string { return func() string { return s } }

func ink(cx *core.Scope) core.Color   { return colors(cx).ink }
func muted(cx *core.Scope) core.Color { return colors(cx).secondary }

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
	accentAction
)

func button(cx *core.Scope, id string, name func() string, glyph func() *core.SVG, visibleText bool, kind actionStyle, disabled, selected func() bool, press func()) core.View {
	fg := func() core.Color {
		p := colors(cx)
		if kind == primary && (disabled == nil || !disabled()) {
			return p.onPrimary
		}
		if kind == accentAction && (disabled == nil || !disabled()) {
			return p.onAccent
		}
		if kind == primary || kind == plain || kind == accentAction {
			return p.secondary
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
		padding = core.Symmetric(0, 12)
	}
	return core.View{
		TestID: id, Role: core.RoleButton, LabelFunc: name, Accessible: true,
		Disabled: disabled, Selected: selected, OnPress: func(core.PressEvent) { press() },
		Style: core.Style{Height: core.Pt(44), MinWidth: core.Pt(44), Padding: padding,
			FlexShrink: 0, Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			CornerRadius: 14, BorderCurve: core.BorderCurveContinuous},
		StyleFunc: func() core.Style {
			p := colors(cx)
			style := core.Style{
				Transition:   controlTransition(cx),
				Active:       &core.Style{Background: p.cardHover},
				Disabled:     &core.Style{Opacity: core.Alpha(0.55)},
				FocusVisible: &core.Style{OutlineWidth: 1.5, OutlineColor: p.ink},
			}
			switch {
			case kind == accentAction:
				style.Background = p.accent
				style.Active = &core.Style{Background: p.accent.Faded(.84).Over(p.pageBg)}
				style.Disabled = &core.Style{Background: p.cardBg, Opacity: core.Alpha(1)}
			case kind == primary:
				style.Background = p.ink
				style.Active = &core.Style{Background: p.ink.Faded(.84).Over(p.pageBg)}
				style.Disabled = &core.Style{Background: p.cardBg, Opacity: core.Alpha(1)}
			case selected != nil && selected():
				style.Background = p.cardHover
			case kind == field:
				style.Background = p.cardBg
			}
			return style
		}, Children: children,
	}
}

func circleButton(cx *core.Scope, id, name string, glyph func() *core.SVG, floating bool, press func()) core.View {
	b := button(cx, id, static(name), glyph, false, field, nil, nil, press)
	b.Style.Width, b.Style.CornerRadius = core.Pt(44), 22
	if floating {
		base := b.StyleFunc
		b.StyleFunc = func() core.Style {
			s, surface := base(), floatSurface(cx)
			s.Background, s.Borders, s.BorderColor = surface.Background, surface.Borders, surface.BorderColor
			return s
		}
	}
	return b
}

func whiteTile(cx *core.Scope, size, radius core.Points, children ...core.Node) core.View {
	return core.View{
		Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: radius,
			BorderCurve: core.BorderCurveContinuous, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			FlexShrink: 0, Overflow: core.Hidden},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Background: p.surface}
		},
		Children: children,
	}
}

func whiteCircleChevron(cx *core.Scope, glyph func() *core.SVG) core.View {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{Width: core.Pt(34), Height: core.Pt(34), CornerRadius: 17,
			BorderCurve: core.BorderCurveContinuous, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: 0},
		StyleFunc: func() core.Style {
			p := colors(cx)
			return core.Style{Background: p.surface}
		},
		Children: []core.Node{ui.Icon(glyph, 15, func() core.Color { return colors(cx).ink })},
	}
}

func caption(cx *core.Scope, value func() string) core.Node {
	t := text(cx, value, 12.5, core.FontWeightNormal, 2, muted)
	t.Role = core.RoleStatus
	return core.Show{When: func() bool { return value() != "" }, Then: func(*core.Scope) core.Node { return t }}
}

func statusName(state connectionState) string {
	switch state {
	case online:
		return "已连接"
	case offline:
		return "离线"
	case revoked:
		return "配对已撤销"
	default:
		return "重连中…"
	}
}

func (a *phone) status(cx *core.Scope) core.Node {
	return a.statusWithLabel(cx, func() string { return statusName(a.connection.Get()) })
}

func (a *phone) statusWithLabel(cx *core.Scope, name func() string) core.Node {
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
		dot(func() core.Color { return a.connectionDot(cx) }, 7),
		core.Show{When: func() bool { return name() != "" }, Then: func(cx *core.Scope) core.Node {
			return text(cx, name, 12.5, core.FontWeightMedium, 1, muted)
		}},
	}}
}

func (a *phone) connectionDot(cx *core.Scope) core.Color {
	p := colors(cx)
	switch a.connection.Get() {
	case online:
		return p.success
	case revoked, offline:
		return p.warning
	default:
		return p.secondary
	}
}

func (a *phone) interfaceView() core.Node {
	cx := a.cx
	var previous string
	return core.View{
		Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), PaddingEnv: core.EnvAll(core.EnvSafeArea)},
		StyleFunc: func() core.Style {
			insets := core.EnvAll(core.EnvSafeArea)
			if cx.Env().KeyboardHeight() > 0 {
				insets.Bottom = core.EnvKeyboard
			}
			p := colors(cx)
			background := p.pageBg
			if a.paired.Get() && !a.setup.Get() && a.active.Get() != "" && !a.showTasks.Get() {
				background = p.canvasBg
			}
			return transition(cx, 180*time.Millisecond, core.TransitionBackground).Merge(core.Style{Background: background, PaddingEnv: insets})
		},
		Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			var page core.Node
			route := "directory"
			switch id := a.active.GetUntracked(); {
			case !a.paired.Get() || a.setup.Get():
				route, page = "setup", a.setupView(cx)
			case a.active.Get() == "":
				page = a.projectView(cx)
			case a.showTasks.Get():
				route, page = "tasks:"+id, a.taskView(cx, a.session(id))
			default:
				route, page = "board:"+id, a.boardView(cx, a.session(id))
			}
			last := previous
			previous = route
			if last == route {
				last = ""
			}
			return routeEntrance(cx, last, route, page)
		})},
	}
}

func inputStyle(cx *core.Scope) core.Style {
	p := colors(cx)
	return core.Style{Color: p.ink, PlaceholderColor: p.tertiary,
		Focus: &core.Style{OutlineWidth: 1.5, OutlineColor: p.ink}}
}

func card(cx *core.Scope, radius core.Points, padding core.Edges, children ...core.Node) core.View {
	return core.View{Style: core.Style{CornerRadius: radius, Padding: padding, BorderCurve: core.BorderCurveContinuous, Gap: 10},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).cardBg} }, Children: children}
}

func pill(cx *core.Scope, name func() string, foreground, background func(palette) core.Color) core.View {
	return core.View{Style: core.Style{AlignSelf: core.AlignStart, CornerRadius: 14, BorderCurve: core.BorderCurveContinuous, Padding: core.Symmetric(4, 10)},
		StyleFunc: func() core.Style { return core.Style{Background: background(colors(cx))} },
		Children: []core.Node{text(cx, name, 12, core.FontWeightSemibold, 1, func(cx *core.Scope) core.Color {
			return foreground(colors(cx))
		})},
	}
}

func neutralPill(cx *core.Scope, name func() string) core.View {
	return pill(cx, name, func(p palette) core.Color { return p.ink }, func(p palette) core.Color { return p.cardBg })
}

func (a *phone) setupView(cx *core.Scope) core.Node {
	closeSetup := func() {
		a.haptic(core.HapticLight)
		a.cx.DismissKeyboard()
		a.setup.Set(false)
		a.manualPairOpen.Set(false)
		a.invite.Set("")
		a.address.Set("")
		a.setupError.Set("")
	}
	ready, paired := a.ready.Get(), a.paired.Get()
	status := neutralPill(cx, static("配对与连接"))
	status.Style.AlignSelf = core.AlignCenter
	status.Style.Direction, status.Style.AlignItems, status.Style.Gap = core.Row, core.AlignCenter, 7
	status.Children = append([]core.Node{dot(func() core.Color { return colors(cx).success }, 7)}, status.Children...)
	header := optionsRow(status, growing(core.View{}))
	if paired {
		header.Children = append(header.Children, circleButton(cx, "close-connection", "关闭连接设置", lucide.X, false, closeSetup))
	}
	header.Style.MinHeight = core.Pt(44)
	var children = []core.Node{header}
	if paired {
		children = append(children, a.pairedHostCard(cx, closeSetup))
	} else {
		spacer := core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(12)}}
		heading := title(cx, static("连接你的电脑"), 28)
		heading.Style.FontWeight = core.FontWeightBold
		subtitle := text(cx, static("在电脑端打开「设置 → 通用 → 连接 iPhone」，扫描二维码即可同步画布与语音控制。"), 15, core.FontWeightNormal, 0, muted)
		subtitle.Style.TextAlign = core.TextAlignCenter
		emblem := core.Canvas{Style: core.Style{Width: core.Pt(32), Height: core.Pt(32)}, Draw: func(d *core.Drawing, _ core.Size) {
			p := colors(cx)
			d.SetStrokeColor(p.ink).SetLineWidth(2).BeginPath().RoundRect(4, 6, 16, 16, 4.5).Stroke()
			d.SetFillColor(p.surface).BeginPath().RoundRect(12, 10, 16, 16, 4.5).Fill().Stroke()
			d.SetFillColor(p.ink).BeginPath().Arc(20, 18, 2.2, 0, 2*math.Pi, false).Fill()
		}}
		tile := card(cx, 22, core.Edges{}, emblem)
		tile.Style.Width, tile.Style.Height = core.Pt(72), core.Pt(72)
		tile.Style.AlignItems, tile.Style.JustifyContent = core.AlignCenter, core.JustifyCenter
		trust := label(cx, "支持局域网与 Tailscale 直连 · 本地加密配对")
		trust.MaxLines, trust.Style.TextAlign = 2, core.TextAlignCenter
		children = append(children, spacer, core.View{Style: core.Style{AlignItems: core.AlignCenter, Gap: 14},
			Children: []core.Node{tile, heading, subtitle, trust}}, spacer)
	}
	if ready {
		scan := button(cx, "scan-invite", static("扫描电脑二维码"), lucide.ScanLine, true, primary,
			func() bool { return a.setupBusy.Get() || !cx.Env().CanScanCode() }, nil, a.scanInvite)
		scan.Style.Height, scan.Style.CornerRadius = core.Pt(54), 27
		paste := button(cx, "paste-invite", static("粘贴配对链接"), nil, true, field, a.setupBusy.Get, nil, func() {
			a.manualPairOpen.Set(true)
			a.cx.ReadClipboard(func(value string) {
				if strings.TrimSpace(value) != "" {
					a.useInvite(value)
				}
			})
		})
		paste.Style.Height, paste.Style.CornerRadius = core.Pt(48), 24
		manualVisible := func() bool { return a.manualPairOpen.Get() || strings.TrimSpace(a.invite.Get()) != "" }
		manual := button(cx, "toggle-manual-pair", func() string {
			if manualVisible() {
				return "收起手动配对"
			}
			return "手动输入局域网地址或配对链接"
		}, nil, true, plain, a.setupBusy.Get, nil, func() {
			a.haptic(core.HapticSelection)
			if manualVisible() {
				a.cx.DismissKeyboard()
				a.invite.Set("")
				a.manualPairOpen.Set(false)
			} else {
				a.manualPairOpen.Set(true)
			}
		})
		manual.Expandable, manual.Expanded = func() bool { return true }, manualVisible
		children = append(children, core.View{Style: core.Style{Gap: 10}, Children: []core.Node{
			base.Collapsible{Open: manualVisible, Reveal: func() bool { return true }, Content: a.inviteCard(cx)},
			scan, paste, manual,
		}})
		if paired {
			children = append(children, button(cx, "forget-computer", static("断开并移除此电脑"), lucide.Trash, true, plain, a.setupBusy.Get, nil, a.forgetDesktop))
		}
	} else {
		children = append(children, core.Dynamic(func(cx *core.Scope) core.Node {
			if a.setupError.Get() != "" {
				return button(cx, "retry-keychain", static("重试"), lucide.RefreshCw, true, field, nil, nil, a.loadPairing)
			}
			return caption(cx, static("正在读取配对信息…"))
		}))
	}
	children = append(children, caption(cx, a.setupError.Get))
	return core.Scroll{TestID: "connection-page", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}, Children: []core.Node{
		core.View{Style: core.Style{Gap: 10, Padding: core.Edges{Top: 12, Left: 24, Right: 24, Bottom: 16},
			Width: core.Pct(100), MaxWidth: core.Pt(520), AlignSelf: core.AlignCenter},
			StyleFunc: func() core.Style { return core.Style{MinHeight: core.Pt(availableHeight(cx))} },
			Children:  children},
	}}
}

func availableHeight(cx *core.Scope) core.Points {
	insets := core.Insets(cx)
	return max(0, cx.Env().Window().Height-insets.Top-max(insets.Bottom, cx.Env().KeyboardHeight()))
}

func (a *phone) inviteCard(cx *core.Scope) core.View {
	link := core.Input{TestID: "invite-link", Label: "Canvepp 配对链接", Placeholder: "canvepp://pair?...", Value: a.invite.Get,
		MaxLength: 8192, KeyboardType: core.KeyboardURL, AutoCapitalize: core.AutoCapitalizeNone,
		NoAutoCorrect: true, Disabled: a.setupBusy.Get, ReturnKeyType: core.ReturnKeyDone,
		OnChange: func(value string) { a.invite.Set(value); a.setupError.Set("") },
		OnSubmit: func(string) { a.pair() },
		Style:    core.Style{Height: core.Pt(44), FontSize: 14, Padding: core.Symmetric(0, 12), FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(44), CornerRadius: 14},
		StyleFunc: func() core.Style {
			style := inputStyle(cx)
			style.Background = colors(cx).surface
			return style
		}}
	pair := button(cx, "confirm-pair", func() string {
		if a.setupBusy.Get() {
			return "正在连接…"
		}
		return "连接"
	}, nil, true, primary, func() bool { return a.setupBusy.Get() || strings.TrimSpace(a.invite.Get()) == "" }, nil, a.pair)
	return card(cx, 22, core.All(14), label(cx, "电脑上的配对链接"), optionsRow(link, pair))
}
func (a *phone) pairedHostCard(cx *core.Scope, closeSetup func()) core.View {
	host := "已配对的电脑"
	for _, address := range a.creds.Addresses {
		if origin, err := url.Parse(address); err == nil && origin.Host != "" {
			host = origin.Host
			break
		}
	}
	addrBox := core.View{
		Style:     core.Style{CornerRadius: 14, BorderCurve: core.BorderCurveContinuous, Padding: core.Symmetric(0, 12)},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).surface} },
		Children: []core.Node{core.Input{TestID: "manual-address", Label: "电脑的 HTTPS 地址", Value: a.address.Get, OnChange: a.address.Set,
			Placeholder: "主机名或 IP:端口", KeyboardType: core.KeyboardURL, AutoCapitalize: core.AutoCapitalizeNone,
			NoAutoCorrect: true, Disabled: a.setupBusy.Get, ReturnKeyType: core.ReturnKeyDone,
			OnSubmit:  func(string) { a.saveAddress() },
			Style:     core.Style{Height: core.Pt(44), FontSize: 15},
			StyleFunc: func() core.Style { return inputStyle(cx) }}},
	}
	reconnect := button(cx, "reconnect", static("重新连接"), lucide.RefreshCw, true, field, a.setupBusy.Get, nil, func() {
		a.connect()
		closeSetup()
	})
	saveAddr := button(cx, "remember-address", static("连接并保存地址"), nil, true, plain, func() bool {
		return a.setupBusy.Get() || strings.TrimSpace(a.address.Get()) == ""
	}, nil, a.saveAddress)
	saveAddr.StyleFunc = func() core.Style {
		p := colors(cx)
		return core.Style{Background: p.surface, Active: &core.Style{Background: p.cardHover}}
	}
	return card(cx, 22, core.All(16), title(cx, static(host), 18), a.status(cx), caption(cx, a.lastLinkError.Get), reconnect,
		label(cx, "手动 HTTPS / Tailscale 地址"), addrBox, saveAddr)
}

func spotlightProject(projects []companion.Project) companion.Project {
	for _, project := range projects {
		if project.Current {
			return project
		}
	}
	if len(projects) != 0 {
		return projects[0]
	}
	return companion.Project{}
}

func filterTab(cx *core.Scope, id, name string, count func() int, filter *core.Signal[listFilter], value listFilter) core.View {
	selected := func() bool { return filter.Get() == value }
	b := button(cx, id, func() string { return fmt.Sprintf("%s %d", name, count()) }, nil, false, plain, nil, selected, func() {
		if !selected() {
			cx.PlayHaptic(core.HapticSelection)
			filter.Set(value)
		}
	})
	b.Style.Padding = core.Edges{}
	b.StyleFunc = func() core.Style {
		return core.Style{Transition: controlTransition(cx), FocusVisible: &core.Style{OutlineWidth: 1.5, OutlineColor: ink(cx)}}
	}
	b.Children = []core.Node{
		text(cx, static(name), 14, core.FontWeightSemibold, 1, func(cx *core.Scope) core.Color {
			if selected() {
				return ink(cx)
			}
			return muted(cx)
		}),
		neutralPill(cx, func() string { return fmt.Sprint(count()) }),
	}
	badge := b.Children[1].(core.View)
	badge.Style.AlignSelf = core.AlignCenter
	badge.Style.Padding = core.Symmetric(2, 7)
	b.Children[1] = badge
	return b
}

func (a *phone) projectView(cx *core.Scope) core.Node {
	openSetup := func() { a.haptic(core.HapticLight); a.setup.Set(true) }
	connectionLabel := func() string { return statusName(a.connection.Get()) }
	connection := button(cx, "connection-options", connectionLabel, nil, false, plain, nil, nil, openSetup)
	pill := card(cx, 18, core.Symmetric(0, 12), a.statusWithLabel(cx, connectionLabel), ui.Icon(lucide.ChevronDown, 14, func() core.Color { return muted(cx) }))
	pill.Style.Height, pill.Style.Direction, pill.Style.AlignItems, pill.Style.Gap = core.Pt(36), core.Row, core.AlignCenter, 6
	pill.PointerEvents = core.PointerEventsNone
	connection.Children = []core.Node{pill}

	heading := title(cx, static("Canvepp"), 34)
	heading.Style.FontWeight = core.FontWeightBold
	topRow := optionsRow(growing(heading), connection)
	topRow.Style.Padding = core.Edges{Top: 10, Left: 20, Right: 20}

	speak := button(cx, "desktop-microphone", static("语音操控桌面画布"), lucide.Mic, true, primary,
		func() bool { return spotlightProject(a.projects.Get()).ID == "" || a.connection.Get() != online }, nil, func() {
			if p := spotlightProject(a.projects.GetUntracked()); p.ID != "" {
				a.openBoard(p.ID)
				a.desktopMic = p.ID
			}
		})
	speak.Style.Height, speak.Style.CornerRadius, speak.Style.FlexGrow = core.Pt(54), 27, 1
	qr := button(cx, "directory-connect", static("扫码与连接管理"), lucide.QrCode, false, field, nil, nil, openSetup)
	qr.Style.Width, qr.Style.Height, qr.Style.CornerRadius = core.Pt(54), core.Pt(54), 27
	qrBase := qr.StyleFunc
	qr.StyleFunc = func() core.Style {
		style := qrBase()
		if p := colors(cx); p.dark {
			style.Borders, style.BorderColor = core.All(1), p.rim
		}
		return style
	}
	dock := optionsRow(speak, core.Show{When: func() bool { return a.connection.Get() != online }, Then: func(*core.Scope) core.Node { return qr }})
	dock.Style.Gap, dock.Style.Padding = 10, core.Edges{Top: 6, Left: 20, Right: 20, Bottom: 12}

	current := func() []companion.Project {
		return slices.DeleteFunc(slices.Clone(a.projects.Get()), func(p companion.Project) bool { return !p.Current })
	}
	filtered := func() []companion.Project {
		if a.dirFilter.Get() == filterCurrent {
			return current()
		}
		return a.projects.Get()
	}
	tabs := optionsRow(
		filterTab(cx, "dir-tab-all", "全部画布", func() int { return len(a.projects.Get()) }, a.dirFilter, filterAll),
		filterTab(cx, "dir-tab-current", "桌面当前", func() int { return len(current()) }, a.dirFilter, filterCurrent),
	)
	tabs.Style.Gap, tabs.Style.Padding = 18, core.Symmetric(0, 20)
	rows := core.Each(filtered, func(p companion.Project) string { return p.ID }, func(cx *core.Scope, item func() companion.Project, _ func() int) core.Node {
		meta := optionsRow(
			core.Show{When: func() bool { return item().Current }, Then: func(cx *core.Scope) core.Node {
				return dot(func() core.Color { return colors(cx).success }, 6)
			}},
			text(cx, func() string {
				count := fmt.Sprintf("%d 个节点", item().NodeCount)
				if item().Current {
					return "桌面当前 · " + count
				}
				return count
			}, 12, core.FontWeightNormal, 1, muted))
		meta.Style.Gap = 5
		return core.View{TestID: "project-" + item().ID, Role: core.RoleButton, Accessible: true,
			LabelFunc: func() string { return item().Name },
			OnPress:   func(core.PressEvent) { a.openBoard(item().ID) },
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
				Padding: core.All(12), CornerRadius: 24, BorderCurve: core.BorderCurveContinuous},
			StyleFunc: func() core.Style {
				p := colors(cx)
				return core.Style{Background: p.cardBg, Transition: controlTransition(cx), Active: &core.Style{Background: p.cardHover},
					FocusVisible: &core.Style{OutlineWidth: 1.5, OutlineColor: p.ink}}
			},
			Children: []core.Node{whiteTile(cx, 64, 17, projectMiniature(cx, func() bool { return item().Current })),
				growing(core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					text(cx, func() string { return item().Name }, 17, core.FontWeightSemibold, 1, ink), meta,
				}}), whiteCircleChevron(cx, lucide.ChevronRight)},
		}
	})
	return core.View{TestID: "project-directory", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), Gap: 8}, Children: []core.Node{
		topRow, tabs,
		core.Scroll{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}, Children: []core.Node{
			core.View{Style: core.Style{Gap: 10, Padding: core.Edges{Top: 4, Left: 20, Right: 20, Bottom: 12}},
				Children: []core.Node{rows, caption(cx, func() string {
					if len(filtered()) > 0 {
						return ""
					}
					if a.dirFilter.Get() == filterCurrent {
						return "电脑当前未打开画布"
					}
					switch a.connection.Get() {
					case online:
						return "没有已保存的画布"
					case connecting:
						return "正在读取画布…"
					default:
						return "等待电脑上线"
					}
				}), caption(cx, a.storeError.Get)},
			},
		}}, dock,
	}}
}

func projectMiniature(cx *core.Scope, current func() bool) core.Canvas {
	return core.Canvas{TestID: "project-miniature", Style: core.Style{Width: core.Pt(64), Height: core.Pt(64)}, Draw: func(d *core.Drawing, _ core.Size) {
		p := colors(cx)
		butter, _ := canvasNoteColors("butter", p.dark)
		mint, _ := canvasNoteColors("mint", p.dark)
		d.SetFillColor(p.separator)
		for y := float32(7); y < 64; y += 8 {
			for x := float32(7); x < 64; x += 8 {
				d.FillRect(x, y, 1, 1)
			}
		}
		frame := p.secondary
		if current() {
			frame = p.accent
		}
		d.SetStrokeColor(frame).SetLineWidth(1.5).BeginPath().RoundRect(9, 10, 27, 26, 6).Stroke()
		d.SetFillColor(p.cardHover).BeginPath().RoundRect(12, 13, 21, 20, 4).Fill()
		d.SetFillColor(butter).BeginPath().RoundRect(40, 17, 17, 15, 4).Fill()
		d.SetFillColor(mint).BeginPath().RoundRect(23, 40, 28, 15, 4).Fill()
	}}
}

func (a *phone) boardView(cx *core.Scope, s *boardSession) core.Node {
	cx.Effect(func() {
		if cx.Env().KeyboardHeight() > 0 {
			a.canvasMenuOpen.Set(false)
		}
	})
	chromeVisible := func() bool { return cx.Env().KeyboardHeight() == 0 && !a.composerOpen.Get() && !a.recording.Get() }
	tasks := circleButton(cx, "board-tasks", "查看生成记录", lucide.Clock, true, func() {
		a.cx.DismissKeyboard()
		a.cancelImageHold(&s.gesture)
		a.desktopMic = ""
		a.closeComposer()
		a.taskFilter.Set(filterAll)
		a.haptic(core.HapticLight)
		a.showTasks.Set(true)
	})
	tasks.Children = append(tasks.Children, core.Dynamic(func(cx *core.Scope) core.Node {
		n, _ := a.taskCounts(s)
		if n == 0 {
			return nil
		}
		badge := pill(cx, static(fmt.Sprint(n)), func(p palette) core.Color { return p.onPrimary }, func(p palette) core.Color { return p.ink })
		badge.Style.Position, badge.Style.Top, badge.Style.Right = core.Absolute, core.Pt(-2), core.Pt(-3)
		badge.PointerEvents = core.PointerEventsNone
		badge.Style.Padding = core.Symmetric(1, 5)
		return badge
	}))
	status := func() string {
		if a.connection.Get() == online {
			if b := s.board.Get(); b != nil {
				return fmt.Sprintf("已连接 · %d 节点", len(b.Nodes))
			}
		}
		return statusName(a.connection.Get())
	}
	boardName := func() string {
		if b := s.board.Get(); b != nil && b.Name != "" {
			return b.Name
		}
		return a.projectName(s.id)
	}
	count := text(cx, func() string {
		if b := s.board.Get(); b != nil {
			if cx.Env().Window().Width < 350 {
				return fmt.Sprintf("· %d", len(b.Nodes))
			}
			return fmt.Sprintf("· %d 节点", len(b.Nodes))
		}
		return ""
	}, 11, core.FontWeightMedium, 1, muted)
	count.Style.FlexShrink = 0
	titlePill := core.View{TestID: "board-title", Role: core.RoleHeader, Accessible: true,
		LabelFunc: func() string { return boardName() + "，" + status() },
		Style: core.Style{Direction: core.Row, FlexShrink: 1, MinWidth: core.Pt(0), AlignItems: core.AlignCenter,
			Height: core.Pt(44), Padding: core.Symmetric(0, 10), CornerRadius: 22, Gap: 5},
		StyleFunc: func() core.Style {
			style := floatSurface(cx)
			style.Background = style.Background.Faded(.94)
			return style
		},
		Children: []core.Node{
			dot(func() core.Color { return a.connectionDot(cx) }, 7),
			text(cx, boardName, 13, core.FontWeightSemibold, 1, ink), count,
		},
	}
	menu := circleButton(cx, "canvas-menu", "画布工具菜单", lucide.Ellipsis, true, func() {
		a.haptic(core.HapticLight)
		a.canvasMenuOpen.Set(!a.canvasMenuOpen.GetUntracked())
	})
	menu.Expanded, menu.Expandable = a.canvasMenuOpen.Get, func() bool { return true }
	header := optionsRow(circleButton(cx, "project-back", "返回画布目录", lucide.ChevronLeft, true, a.backToProjects),
		titlePill, growing(core.View{}), tasks, menu)
	header.Style.Gap = 6

	chrome := core.View{PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{Position: core.Absolute, Left: core.Pt(12), Right: core.Pt(12), Top: core.Pt(8), Gap: 6},
		Children: []core.Node{header, a.inspectionView(cx, s), caption(cx, func() string {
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
	}
	voice, voiceVisible := a.animatedVoiceSheet(cx, s)
	return core.View{TestID: "board-page", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).canvasBg} }, Children: []core.Node{
			a.canvasSurface(cx, s), core.Show{When: chromeVisible, Then: func(*core.Scope) core.Node { return chrome }},
			a.canvasDock(cx, s),
			animatePopover(cx, func() bool { return chromeVisible() && a.canvasMenuOpen.Get() }, func(cx *core.Scope) core.View {
				return a.canvasTools(cx, s)
			}),
			a.draftSheet(cx, s, voiceVisible), voice,
		}}
}

func (a *phone) canvasTools(cx *core.Scope, s *boardSession) core.View {
	row := func(id, label string, icon func() *core.SVG, disabled, selected func() bool, action func()) core.View {
		b := button(cx, id, static(label), icon, true, plain, disabled, selected, func() {
			a.haptic(core.HapticLight)
			a.canvasMenuOpen.Set(false)
			action()
		})
		b.Style.JustifyContent = core.JustifyStart
		return b
	}
	center := func() core.Point { return core.Point{X: s.size.Width / 2, Y: s.size.Height / 2} }
	out := row("canvas-zoom-out", "缩小", lucide.Minus, nil, nil, func() { a.zoomBy(s, center(), 1/1.25) })
	in := row("canvas-zoom-in", "放大", lucide.Plus, nil, nil, func() { a.zoomBy(s, center(), 1.25) })
	out.Style.FlexGrow, in.Style.FlexGrow = 1, 1
	return core.View{TestID: "canvas-tools", Style: core.Style{Position: core.Absolute, Right: core.Pt(12), Top: core.Pt(58),
		Width: core.Pt(220), Padding: core.All(6), CornerRadius: 22},
		StyleFunc: func() core.Style { return floatSurface(cx) },
		Children: []core.Node{
			row("canvas-multi", "多选参考图", lucide.ListChecks, nil, s.multi.Get, func() { a.haptic(core.HapticSelection); s.multi.Set(!s.multi.GetUntracked()) }),
			row("focus-desktop", "在电脑上定位选中节点", lucide.LocateFixed,
				func() bool { return s.selectedTarget().NodeID == "" || a.connection.Get() != online }, nil,
				func() { a.focusDesktop(s, s.selectedTarget().NodeID) }),
			row("canvas-fit", "适配画布全览", lucide.Maximize, nil, nil, func() { a.fitBoard(s) }),
			row("refresh-board", "刷新桌面状态", lucide.RefreshCw, nil, nil, func() {
				if l := a.link; l != nil && l.client != nil {
					a.refreshBoard(l, s.id)
				} else {
					a.connect()
				}
			}), separator(cx), optionsRow(out, in),
		}}
}
func (a *phone) inspectionView(cx *core.Scope, s *boardSession) core.Node {
	var node companion.Node
	return animatePopover(cx, func() bool {
		id := a.inspectNode.Get()
		found, ok := findNode(s.board.Get(), id)
		if ok && s.inspection.Get() == id {
			node = found
			return true
		}
		return false
	}, func(cx *core.Scope) core.View {
		body := strings.TrimSpace(node.Text)
		preview := card(cx, 18, core.Symmetric(8, 12),
			core.View{Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0), Gap: 2}, Children: []core.Node{
				title(cx, static(nodeTitle(node)), 13),
				text(cx, static(body), 12, core.FontWeightNormal, 2, muted),
			}},
			button(cx, "cite-node", static("引用"), nil, true, field, func() bool { return body == "" || a.recording.Get() }, nil, func() {
				d := s.draft.GetUntracked()
				if strings.TrimSpace(d.Prompt) != "" {
					d.Prompt += "\n\n"
				}
				d.Prompt += node.Text
				a.setDraft(s, d)
				a.inspectNode.Set("")
				a.openComposer()
			}),
			button(cx, "close-node-preview", static("关闭预览"), lucide.X, false, plain, nil, nil, func() { a.inspectNode.Set("") }),
		)
		preview.Style.Direction, preview.Style.AlignItems, preview.Style.Gap = core.Row, core.AlignCenter, 6
		preview.Style.Margin = core.Symmetric(4, 12)
		return preview
	})
}
