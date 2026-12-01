package main

import (
	"slices"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func (a *phone) taskView(cx *core.Scope, s *boardSession) core.Node {
	header := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, MinHeight: core.Pt(54), Padding: core.Symmetric(0, 6)}, Children: []core.Node{
		button(cx, "tasks-back", static("返回画布"), lucide.ChevronLeft, false, plain, nil, nil, func() { a.showTasks.Set(false) }),
		core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{title(cx, static("任务与回执"), 18), a.status(cx)}},
		button(cx, "refresh-tasks", static("刷新任务与回执"), lucide.RefreshCw, false, plain, nil, nil, func() {
			if l := a.link; l != nil && l.client != nil {
				a.refreshBoard(l, s.id)
				for _, record := range a.host.Commands {
					if record.Command.ProjectID == s.id && record.pending() {
						l.nextCheck[record.Command.ID] = time.Time{}
					}
				}
				a.pumpCommands(l)
			} else {
				a.connect()
			}
		}),
	}}
	records := func() []commandRecord {
		_ = a.commands.Get()
		var records []commandRecord
		for _, record := range slices.Backward(a.host.Commands) {
			if record.Command.ProjectID == s.id {
				records = append(records, record)
			}
		}
		return records
	}
	runs := func() []companion.Run {
		if b := s.board.Get(); b != nil {
			linked := make(map[string]bool)
			for _, record := range records() {
				if record.Receipt != nil {
					for _, id := range record.Receipt.RunIDs {
						linked[id] = true
					}
				}
			}
			var other []companion.Run
			for _, run := range b.Runs {
				if !linked[run.ID] {
					other = append(other, run)
				}
			}
			return other
		}
		return nil
	}
	body := core.View{
		Style: core.Style{Gap: 13, Padding: core.All(14)},
		Children: []core.Node{
			core.Show{When: func() bool { return len(records()) > 0 }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Gap: 6}, Children: []core.Node{
					label(cx, "手机指令"),
					core.Each(records, func(record commandRecord) string { return record.Command.ID },
						func(cx *core.Scope, item func() commandRecord, _ func() int) core.Node {
							return a.recordRow(cx, s, item)
						}),
				}}
			}},
			core.Show{When: func() bool { return len(runs()) > 0 }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Gap: 6}, Children: []core.Node{
					label(cx, "画布任务"),
					core.Each(runs, func(run companion.Run) string { return run.ID },
						func(cx *core.Scope, item func() companion.Run, _ func() int) core.Node {
							return a.runRow(cx, s, item)
						}),
				}}
			}},
			core.Show{When: func() bool { return len(records()) == 0 && len(runs()) == 0 }, Then: func(cx *core.Scope) core.Node {
				return caption(cx, func() string {
					if s.board.Get() == nil && a.connection.Get() != online {
						return "连接电脑后可读取画布任务。"
					}
					return "这张画布还没有生成任务。"
				})
			}},
		},
	}
	return core.View{
		TestID: "task-page", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{header, core.Scroll{
			Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), CornerRadius: 10, Overflow: core.Hidden, Margin: core.Edges{Left: 6, Right: 6, Bottom: 6}},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors(cx).canvas}
			}, Children: []core.Node{body},
		}},
	}
}

func (a *phone) recordRow(cx *core.Scope, s *boardSession, item func() commandRecord) core.Node {
	return core.View{Style: core.Style{Padding: core.Symmetric(6, 0), Borders: core.Edges{Bottom: 1}, Gap: 4},
		StyleFunc: func() core.Style { return core.Style{BorderColor: colors(cx).rule} },
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
				core.View{Style: core.Style{FlexGrow: 1, FlexShrink: 1, Gap: 3}, Children: []core.Node{
					text(cx, func() string { return commandTitle(item().Command) }, 14, core.FontWeightSemibold, 1, ink),
					text(cx, func() string { return item().Command.Prompt }, 13, core.FontWeightNormal, 2, muted),
					text(cx, func() string {
						_ = a.commands.Get()
						return a.recordStatus(item())
					}, 12, core.FontWeightMedium, 3, muted),
				}},
				core.Show{When: func() bool { return item().pending() }, Then: func(cx *core.Scope) core.Node {
					return button(cx, "check-"+item().Command.ID, static("查询回执"), lucide.RefreshCw, false, plain, nil, nil, func() {
						if l := a.link; l != nil && l.client != nil {
							l.nextCheck[item().Command.ID] = time.Time{}
							a.pumpCommands(l)
						} else {
							a.connect()
						}
					})
				}},
			}},
			core.Text{ContentFunc: func() string { return item().Command.ID }, MaxLines: 1,
				Style: core.Style{FontSize: 10, FontFamily: core.FontMonospace}, StyleFunc: func() core.Style { return core.Style{Color: muted(cx)} }},
			core.Dynamic(func(cx *core.Scope) core.Node {
				record := item()
				if record.Receipt == nil || len(record.Receipt.RunIDs) == 0 {
					return nil
				}
				board := s.board.Get()
				if board == nil {
					return caption(cx, static("连接电脑后可读取本次结果。"))
				}
				var items []core.Node
				for _, id := range record.Receipt.RunIDs {
					if i := slices.IndexFunc(board.Runs, func(run companion.Run) bool { return run.ID == id }); i >= 0 {
						run := board.Runs[i]
						items = append(items, a.runRow(cx, s, func() companion.Run { return run }))
					}
				}
				return core.Group(items)
			}),
		},
	}
}

func (a *phone) runRow(cx *core.Scope, s *boardSession, item func() companion.Run) core.Node {
	node := func() (companion.Node, bool) { return findNode(s.board.Get(), item().NodeID) }
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, MinHeight: core.Pt(48), Gap: 8,
			Padding: core.Symmetric(0, 9), CornerRadius: 7},
		StyleFunc: func() core.Style { return core.Style{Background: colors(cx).field} },
		Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, FlexShrink: 1, MinWidth: core.Pt(0), Gap: 3}, Children: []core.Node{
				text(cx, func() string {
					if n, ok := node(); ok {
						return nodeTitle(n)
					}
					return "结果节点"
				}, 13, core.FontWeightMedium, 1, ink),
				text(cx, func() string {
					if r := item(); r.Error != "" {
						return r.Error
					}
					return runLabel(item().Status)
				}, 12, core.FontWeightNormal, 2, muted),
			}},
			button(cx, "locate-result-"+item().ID, static("在手机画布上查看结果"), lucide.ArrowUpRight, false, plain,
				func() bool { _, ok := node(); return !ok }, nil, func() { a.focusPhone(s, item().NodeID) }),
		},
	}
}
