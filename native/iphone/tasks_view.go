package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func activeRun(status string) bool {
	return status == "queued" || status == "running" || status == "generating"
}

func (a *phone) boardRecords(s *boardSession) []commandRecord {
	_ = a.commands.Get()
	var records []commandRecord
	for _, record := range slices.Backward(a.host.Commands) {
		if record.Command.ProjectID == s.id {
			records = append(records, record)
		}
	}
	return records
}

func otherBoardRuns(board *companion.Board, records []commandRecord) []companion.Run {
	if board == nil {
		return nil
	}
	linked := make(map[string]bool)
	for _, record := range records {
		if record.Receipt != nil {
			for _, id := range record.Receipt.RunIDs {
				linked[id] = true
			}
		}
	}
	var other []companion.Run
	for _, run := range board.Runs {
		if !linked[run.ID] {
			other = append(other, run)
		}
	}
	return other
}

func recordRuns(board *companion.Board, record commandRecord) []companion.Run {
	if board == nil || record.Receipt == nil {
		return nil
	}
	var runs []companion.Run
	for _, id := range record.Receipt.RunIDs {
		if i := slices.IndexFunc(board.Runs, func(run companion.Run) bool { return run.ID == id }); i >= 0 {
			runs = append(runs, board.Runs[i])
		}
	}
	return runs
}

func recordTaskStatus(record commandRecord, runs []companion.Run) string {
	switch {
	case record.Failure != "" || record.Receipt != nil && record.Receipt.Status != "accepted":
		return "failed"
	case record.pending():
		return "pending"
	case slices.ContainsFunc(runs, func(r companion.Run) bool { return activeRun(r.Status) }):
		return "running"
	case slices.ContainsFunc(runs, func(r companion.Run) bool { return r.Status == "failed" }):
		return "failed"
	case len(runs) > 0 && len(runs) == len(record.Receipt.RunIDs) &&
		!slices.ContainsFunc(runs, func(r companion.Run) bool { return r.Status != "succeeded" && r.Status != "cancelled" }):
		if slices.ContainsFunc(runs, func(r companion.Run) bool { return r.Status == "cancelled" }) {
			return "cancelled"
		}
		return "succeeded"
	}
	return "unknown"
}

func (a *phone) taskCounts(s *boardSession) (active, total int) {
	records, board := a.boardRecords(s), s.board.Get()
	runs := otherBoardRuns(board, records)
	for _, record := range records {
		status := recordTaskStatus(record, recordRuns(board, record))
		if activeRun(status) || status == "pending" {
			active++
		}
	}
	for _, run := range runs {
		if activeRun(run.Status) {
			active++
		}
	}
	return active, len(records) + len(runs)
}

func taskMatches(status string, filter listFilter) bool {
	switch filter {
	case filterRunning:
		return activeRun(status) || status == "pending"
	case filterDone:
		return status == "succeeded"
	default:
		return true
	}
}

func (a *phone) taskView(cx *core.Scope, s *boardSession) core.Node {
	records := func(filter listFilter) []commandRecord {
		board := s.board.Get()
		return slices.DeleteFunc(a.boardRecords(s), func(r commandRecord) bool {
			return !taskMatches(recordTaskStatus(r, recordRuns(board, r)), filter)
		})
	}
	runs := func(filter listFilter) []companion.Run {
		return slices.DeleteFunc(otherBoardRuns(s.board.Get(), a.boardRecords(s)), func(r companion.Run) bool {
			return !taskMatches(r.Status, filter)
		})
	}
	filter := a.taskFilter.Get
	back := circleButton(cx, "tasks-back", "返回画布", lucide.ChevronLeft, false, func() {
		a.haptic(core.HapticLight)
		a.taskFilter.Set(filterAll)
		a.showTasks.Set(false)
	})
	refresh := circleButton(cx, "refresh-tasks", "刷新生成记录", lucide.RefreshCw, false, func() {
		if l := a.link; l != nil && l.client != nil {
			a.refreshBoard(l, s.id)
			for _, record := range a.boardRecords(s) {
				if record.pending() {
					l.nextCheck[record.Command.ID] = time.Time{}
				}
			}
			a.pumpCommands(l)
		} else {
			a.connect()
		}
	})
	header := optionsRow(back, growing(core.View{}), refresh)
	header.Style.Padding = core.Edges{Top: 8, Left: 20, Right: 20}
	heading := title(cx, static("生成记录"), 32)
	heading.Style.FontWeight, heading.Style.Padding = core.FontWeightBold, core.Symmetric(0, 20)
	tab := func(id, name string, value listFilter) core.View {
		return filterTab(cx, id, name, func() int { return len(records(value)) + len(runs(value)) }, a.taskFilter, value)
	}
	tabs := optionsRow(tab("task-tab-all", "全部", filterAll), tab("task-tab-running", "进行中", filterRunning), tab("task-tab-done", "已完成", filterDone))
	tabs.Style.Gap, tabs.Style.Padding = 14, core.Symmetric(0, 20)
	body := core.View{Style: core.Style{Gap: 12, Padding: core.Symmetric(10, 16)}, Children: []core.Node{
		core.Each(func() []commandRecord { return records(filter()) }, func(record commandRecord) string { return record.Command.ID },
			func(cx *core.Scope, item func() commandRecord, _ func() int) core.Node {
				return a.recordRow(cx, s, item)
			}),
		core.Each(func() []companion.Run { return runs(filter()) }, func(run companion.Run) string { return run.ID },
			func(cx *core.Scope, item func() companion.Run, _ func() int) core.Node { return a.runRow(cx, s, item) }),
		core.Show{When: func() bool { return len(records(filter())) == 0 && len(runs(filter())) == 0 }, Then: func(cx *core.Scope) core.Node {
			return caption(cx, func() string {
				if s.board.Get() == nil && a.connection.Get() != online {
					return "连接电脑后可读取画布任务。"
				}
				if filter() != filterAll {
					return "这个筛选下没有生成记录。"
				}
				return "这张画布还没有生成记录。"
			})
		}},
	}}
	return core.View{TestID: "task-page", Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}, Children: []core.Node{
		header, heading, tabs, core.Scroll{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}, Children: []core.Node{body}},
	}}
}

func taskStatusLabel(status string) string {
	switch status {
	case "succeeded":
		return "已完成"
	case "failed":
		return "失败"
	case "pending":
		return "待确认"
	case "cancelled":
		return "已取消"
	case "queued", "running", "generating":
		return "进行中"
	default:
		return "待查询"
	}
}

func taskStatusIcon(status string) func() *core.SVG {
	switch status {
	case "succeeded":
		return lucide.Check
	case "failed":
		return lucide.CircleAlert
	case "cancelled":
		return lucide.X
	default:
		return lucide.Clock
	}
}

func taskStatusColors(p palette, status string) (indicator, text core.Color) {
	switch status {
	case "succeeded":
		return p.success, p.successText
	case "failed", "pending", "queued", "running", "generating":
		return p.warning, p.warningText
	default:
		return p.tertiary, p.secondary
	}
}

func taskParams(p companion.Params) string {
	if p.Width <= 0 || p.Height <= 0 || p.Count <= 0 {
		return ""
	}
	return fmt.Sprintf("%s · %d×%d · %d 张", ratioLabel(p.Width, p.Height), p.Width, p.Height, p.Count)
}

func (a *phone) taskSummary(cx *core.Scope, s *boardSession, version, status, prompt, params func() string, action core.Node) core.View {
	meta := func() string {
		if spec := params(); spec != "" {
			return taskStatusLabel(status()) + " · " + spec
		}
		return taskStatusLabel(status())
	}
	metadata := text(cx, meta, 11, core.FontWeightMedium, 2, func(cx *core.Scope) core.Color {
		_, fg := taskStatusColors(colors(cx), status())
		return fg
	})
	metadata.TestID = "task-status"
	metadata.Style.FontVariant = core.FontTabularNums
	base := metadata.StyleFunc
	metadata.StyleFunc = func() core.Style {
		style := base()
		if cx.Env().Window().Width < 350 {
			style.FontSize = 10
		}
		return style
	}
	statusRow := optionsRow(dot(func() core.Color {
		fill, _ := taskStatusColors(colors(cx), status())
		return fill
	}, 6), metadata)
	statusRow.Style.Gap = 4
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
		Children: []core.Node{
			whiteTile(cx, 60, 16, a.cachedThumbnail(cx, s, version, 60, func() *core.SVG { return taskStatusIcon(status())() }, 16)),
			growing(core.View{Style: core.Style{Gap: 5}, Children: []core.Node{
				text(cx, prompt, 15, core.FontWeightSemibold, 2, ink),
				statusRow,
			}}),
			action,
		}}
}

func (a *phone) recordRow(cx *core.Scope, s *boardSession, item func() commandRecord) core.Node {
	runs := func() []companion.Run { return recordRuns(s.board.Get(), item()) }
	status := func() string { return recordTaskStatus(item(), runs()) }
	version := func() string {
		_ = a.thumbs.changed.Get()
		for _, run := range runs() {
			if n, ok := findNode(s.board.Get(), run.NodeID); ok && a.thumbs.files[thumbnailKey{s.id, n.AssetVersionID}].ready() {
				return n.AssetVersionID
			}
		}
		for _, ref := range item().Command.References {
			if a.thumbs.files[thumbnailKey{s.id, ref.AssetVersionID}].ready() {
				return ref.AssetVersionID
			}
		}
		return ""
	}
	check := core.Show{When: func() bool { return item().pending() }, Then: func(cx *core.Scope) core.Node {
		return button(cx, "check-"+item().Command.ID, static("查询回执"), lucide.RefreshCw, false, plain, nil, nil, func() {
			if l := a.link; l != nil && l.client != nil {
				l.nextCheck[item().Command.ID] = time.Time{}
				a.pumpCommands(l)
			} else {
				a.connect()
			}
		})
	}}
	return card(cx, 24, core.All(12),
		a.taskSummary(cx, s, version, status, func() string {
			command := item().Command
			if strings.TrimSpace(command.Prompt) != "" {
				return command.Prompt
			}
			return commandTitle(command)
		},
			func() string { return taskParams(item().Command.Params) }, core.Dynamic(func(cx *core.Scope) core.Node {
				if list := runs(); len(list) == 1 {
					return a.locateResult(cx, s, func() companion.Run { return list[0] })
				}
				return check
			})),
		caption(cx, func() string {
			for _, run := range runs() {
				if run.Error != "" {
					return run.Error
				}
			}
			switch status() {
			case "succeeded", "running", "cancelled":
				return ""
			default:
				return a.recordStatus(item())
			}
		}),
		core.Each(func() []companion.Run {
			list := runs()
			if len(list) > 1 {
				return list
			}
			return nil
		}, func(run companion.Run) string { return run.ID }, func(cx *core.Scope, run func() companion.Run, _ func() int) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, JustifyContent: core.JustifySpaceBetween,
				Borders: core.Edges{Top: 1}},
				StyleFunc: func() core.Style { return core.Style{BorderColor: colors(cx).separator} },
				Children: []core.Node{text(cx, func() string {
					if n, ok := findNode(s.board.Get(), run().NodeID); ok {
						return nodeTitle(n)
					}
					return "结果节点"
				}, 12, core.FontWeightNormal, 1, muted), a.locateResult(cx, s, run)},
			}
		}),
	)
}

func (a *phone) locateResult(cx *core.Scope, s *boardSession, item func() companion.Run) core.View {
	b := button(cx, "locate-result-"+item().ID, static("在手机画布上查看结果"), nil, false, plain,
		func() bool { _, ok := findNode(s.board.Get(), item().NodeID); return !ok }, nil, func() { a.focusPhone(s, item().NodeID) })
	b.Children = []core.Node{whiteCircleChevron(cx, lucide.ChevronRight)}
	return b
}

func (a *phone) runRow(cx *core.Scope, s *boardSession, item func() companion.Run) core.Node {
	node := func() companion.Node { n, _ := findNode(s.board.Get(), item().NodeID); return n }
	return card(cx, 24, core.All(12),
		a.taskSummary(cx, s, func() string { return node().AssetVersionID }, func() string { return item().Status },
			func() string {
				if n := node(); n.ID != "" {
					return nodeTitle(n)
				}
				return "结果节点"
			},
			func() string {
				n := node()
				return taskParams(companion.Params{Width: n.TargetWidth, Height: n.TargetHeight, Count: 1})
			},
			a.locateResult(cx, s, item)),
		caption(cx, func() string { return item().Error }),
	)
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
