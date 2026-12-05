package main

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/companion"
	"github.com/google/uuid"
	"github.com/nsgo-dev/nsgo/core"
)

type remote interface {
	companion.Backend
	Events(context.Context, func(companion.Event)) error
}

type liveLink struct {
	ctx    context.Context
	stop   context.CancelFunc
	client remote

	boardFetch    map[string]bool
	projectsBusy  bool
	projectsAgain bool
	commandBusy   bool
	commandWake   func() bool
	nextCheck     map[string]time.Time
}

func testLink(ctx context.Context, credentials companion.Credentials) (*companion.Client, []companion.Project, error) {
	c, err := companion.NewClient(credentials)
	if err != nil {
		return nil, nil, err
	}
	projects, err := c.Projects(ctx)
	return c, projects, err
}

func (a *phone) findLink(ctx context.Context, saved companion.Credentials) (*companion.Client, []companion.Project, []string, error) {
	probe, stop := context.WithTimeout(ctx, connectBudget(saved.Addresses))
	c, projects, err := testLink(probe, saved)
	stop()
	if err != nil && !lostAccess(err) && ctx.Err() == nil {
		probe, stop = context.WithTimeout(ctx, 4*time.Second)
		addresses, discoverErr := companion.Discover(probe)
		stop()
		a.diagf("discover count=%d addresses=%v err=%s", len(addresses),
			companion.DiagnosticOrigins(addresses), companion.ErrorReason(discoverErr))
		if len(addresses) != 0 {
			updated := saved
			updated.Addresses = mergeAddresses(addresses, saved.Addresses)
			probe, stop = context.WithTimeout(ctx, connectBudget(updated.Addresses))
			defer stop()
			c, projects, err = testLink(probe, updated)
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if ordered := c.OrderedAddresses(); !slices.Equal(ordered, saved.Addresses) {
		return c, projects, ordered, nil
	}
	return c, projects, nil, nil
}

func linkError(err error) string {
	switch {
	case lostAccess(err):
		return "电脑已撤销连接，请重新扫码配对。"
	case companion.Status(err) == 503:
		return "电脑端连接服务不可用（503），请重启电脑端或重新开启连接。"
	case companion.IsFingerprintMismatch(err):
		return "电脑证书不匹配，请重新扫码配对。"
	default:
		return "无法连接到电脑，请检查局域网或 Tailscale。"
	}
}

func connectBudget(addresses []string) time.Duration {
	return (8 + 2*time.Duration(len(addresses))) * time.Second
}

func lostAccess(err error) bool {
	return companion.Status(err) == 401 || companion.Status(err) == 403
}

func (a *phone) closeLink() {
	a.desktopMic = ""
	if a.retryStop != nil {
		a.retryStop()
		a.retryStop = nil
	}
	if a.link == nil {
		return
	}
	l := a.link
	a.link = nil
	l.stop()
	if l.commandWake != nil {
		l.commandWake()
	}
	for _, s := range a.boards {
		s.selectEpoch++
		s.selectBusy, s.selectQueue = false, nil
		if s.focusing {
			s.focusing = false
			s.message.Set("电脑定位结果未确认，可重新定位。")
		}
	}
	a.thumbs.disconnect()
}

func (a *phone) connect() {
	if !a.foreground || !a.paired.GetUntracked() {
		return
	}
	a.setConnection(connecting)
	a.beginLink(0)
}

func (a *phone) beginLink(attempt int) {
	a.closeLink()
	ctx, stop := context.WithCancel(context.Background())
	l := &liveLink{ctx: ctx, stop: stop, boardFetch: make(map[string]bool), nextCheck: make(map[string]time.Time)}
	a.link = l
	saved := a.creds
	go func() {
		a.diagf("connect attempt=%d addresses=%v", attempt+1, companion.DiagnosticOrigins(saved.Addresses))
		c, projects, addresses, err := a.findLink(l.ctx, saved)
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			if err != nil {
				a.linkFailed(l, err, attempt)
				return
			}
			l.client = c
			if len(addresses) > 0 && slices.Equal(saved.Addresses, a.creds.Addresses) && saved.Token == a.creds.Token {
				a.creds.Addresses = addresses
				go a.persistAddresses(saved, a.creds)
			}
			a.diagf("online projects=%d winner=%s", len(projects), c.OrderedAddresses()[0])
			a.lastLinkError.Set("")
			a.setConnection(online)
			a.setProjects(projects)
			if id := a.active.GetUntracked(); id != "" {
				a.refreshBoard(l, id)
			}
			a.scheduleThumbnails()
			a.pumpCommands(l)
			go a.listen(l)
			a.pollLink(l)
		})
	}()
}

func (a *phone) linkFailed(l *liveLink, err error, attempt int) {
	if a.link != l {
		return
	}
	a.closeLink()
	a.lastLinkError.Set(linkError(err))
	if lostAccess(err) {
		a.diagf("link revoked err=%s", companion.ErrorReason(err))
		a.setConnection(revoked)
		return
	}
	a.setConnection(offline)
	wait := time.Second * time.Duration(1<<min(attempt, 4))
	a.diagf("link failed attempt=%d err=%s retry=%s", attempt+1, companion.ErrorReason(err), wait)
	a.retryStop = a.cx.AfterFunc(wait, func() {
		a.retryStop = nil
		if a.foreground && a.link == nil {
			a.beginLink(attempt + 1)
		}
	})
}

func (a *phone) listen(l *liveLink) {
	err := l.client.Events(l.ctx, func(event companion.Event) {
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			if event.Type == "projects" || event.Type == "board" {
				a.refreshProjects(l)
			}
			id := a.active.GetUntracked()
			if id != "" && (event.ProjectID == "" || event.ProjectID == id) {
				a.refreshBoard(l, id)
			}
			if event.Type == "run" {
				a.pumpCommands(l)
			}
		})
	})
	a.diagf("listen ended err=%s", companion.ErrorReason(err))
	a.cx.Post(func() { a.linkFailed(l, err, 0) })
}

func (a *phone) pollLink(l *liveLink) {
	a.cx.AfterFunc(15*time.Second, func() {
		if a.link != l {
			return
		}
		a.refreshProjects(l)
		if id := a.active.GetUntracked(); id != "" {
			a.refreshBoard(l, id)
		}
		a.pumpCommands(l)
		a.pollLink(l)
	})
}

func (a *phone) setProjects(projects []companion.Project) {
	if !slices.Equal(a.host.Projects, projects) {
		a.host.Projects = slices.Clone(projects)
		a.save()
	}
	a.projects.Set(projects)
}

func (a *phone) refreshProjects(l *liveLink) {
	if l.projectsBusy {
		l.projectsAgain = true
		return
	}
	l.projectsBusy = true
	go func() {
		ctx, stop := context.WithTimeout(l.ctx, 10*time.Second)
		defer stop()
		projects, err := l.client.Projects(ctx)
		if err != nil {
			a.diagf("refresh projects failed err=%s", companion.ErrorReason(err))
		}
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			l.projectsBusy = false
			if err != nil {
				a.linkFailed(l, err, 0)
				return
			}
			a.setProjects(projects)
			if l.projectsAgain {
				l.projectsAgain = false
				a.refreshProjects(l)
			}
		})
	}()
}

func (a *phone) refreshBoard(l *liveLink, id string) {
	s := a.session(id)
	if s == nil {
		return
	}
	if _, busy := l.boardFetch[id]; busy {
		l.boardFetch[id] = true
		return
	}
	l.boardFetch[id] = false
	epoch := s.selectEpoch
	go func() {
		ctx, stop := context.WithTimeout(l.ctx, 10*time.Second)
		defer stop()
		board, err := l.client.Board(ctx, id)
		if err != nil {
			a.diagf("refresh board failed err=%s", companion.ErrorReason(err))
		}
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			again := l.boardFetch[id]
			delete(l.boardFetch, id)
			listen := a.desktopMic == id && a.active.GetUntracked() == id && a.foreground && !a.showTasks.GetUntracked()
			if listen && (err != nil || board.ID != id) {
				a.desktopMic = ""
			}
			switch {
			case lostAccess(err):
				a.linkFailed(l, err, 0)
				return
			case companion.Status(err) == 404:
				s.boardError.Set("电脑上找不到这张画布。")
			case err != nil || board.ID != id:
				s.boardError.Set("画布更新失败，正在重试。")
			default:
				if !reflect.DeepEqual(s.board.GetUntracked(), &board) {
					s.board.Set(&board)
					a.diagf("board loaded project=%s nodes=%d withAsset=%d size=%.0fx%.0f zoom=%.3f",
						companion.DiagnosticID(id), len(board.Nodes), boardAssetCount(&board), s.size.Width, s.size.Height, s.view.GetUntracked().Zoom)
				}
				freshSelection := s.selectEpoch == epoch && !s.selectBusy && s.selectQueue == nil
				if freshSelection {
					refs := board.Selection.References
					if board.Selection.ProjectID != id {
						refs = nil
					}
					if !slices.Equal(s.selection.GetUntracked(), refs) {
						a.animateLayout()
						s.selection.Set(refs)
					}
				}
				a.syncDraftDefaults(s)
				if inspected := s.inspection.GetUntracked(); inspected != "" {
					if _, exists := findNode(&board, inspected); !exists {
						s.inspection.Set("")
					}
				}
				s.boardError.Set("")
				if a.active.GetUntracked() == id {
					a.fitInitial(s)
					a.scheduleThumbnails()
					if listen && freshSelection && !again {
						a.desktopMic = ""
						if a.capture == nil {
							a.microphone(s)
						}
					}
				}
			}
			if again {
				a.refreshBoard(l, id)
			}
		})
	}()
}

func (a *phone) syncDraftDefaults(s *boardSession) {
	board := s.board.GetUntracked()
	if board == nil || a.capture != nil && a.capture.board == s {
		return
	}
	d, saved := a.host.Drafts[s.id]
	if saved && !d.AutoPixels {
		return
	}
	params := targetDefaults(board, s.selectedTarget())
	if !saved {
		s.draft.Set(newDraft(params))
		return
	}
	d.Width, d.Height = numberText(params.Width), numberText(params.Height)
	a.setDraft(s, d)
}

func targetDefaults(board *companion.Board, target selectionTarget) companion.Params {
	params := board.Defaults
	if !slices.Equal(target.References, board.Selection.References) {
		params.Width, params.Height = 1024, 1024
	}
	id, version := target.NodeID, ""
	if len(target.References) == 1 {
		ref := target.References[0]
		if id == "" || id == ref.NodeID {
			id, version = ref.NodeID, ref.AssetVersionID
		}
	}
	if id != "" {
		n, ok := findNode(board, id)
		if ok && n.AssetVersionID == version && n.TargetWidth > 0 && n.TargetHeight > 0 {
			params.Width, params.Height = n.TargetWidth, n.TargetHeight
		}
	}
	return params
}

func (a *phone) chooseNode(s *boardSession, id string) {
	var refs []companion.Reference
	if id != "" {
		n, ok := findNode(s.board.GetUntracked(), id)
		if !ok {
			return
		}
		if n.AssetVersionID == "" {
			if s.inspection.GetUntracked() != id {
				a.haptic(core.HapticSelection)
			}
			s.inspection.Set(id)
			a.syncDraftDefaults(s)
			return
		}
		ref := companion.Reference{NodeID: id, AssetVersionID: n.AssetVersionID}
		if s.multi.GetUntracked() {
			refs = slices.Clone(s.selection.GetUntracked())
			if index := slices.IndexFunc(refs, func(r companion.Reference) bool { return r.NodeID == id }); index >= 0 {
				refs = slices.Delete(refs, index, index+1)
			} else {
				if len(refs) >= 8 {
					a.haptic(core.HapticWarning)
					s.message.Set("最多选择 8 张参考图片。")
					return
				}
				refs = append(refs, ref)
			}
		} else {
			refs = []companion.Reference{ref}
		}
	}
	if !slices.Equal(s.selection.GetUntracked(), refs) || s.inspection.GetUntracked() != "" {
		a.haptic(core.HapticSelection)
	}
	a.setSelection(s, refs)
}

func (a *phone) setSelection(s *boardSession, refs []companion.Reference) {
	s.inspection.Set("")
	s.message.Set("")
	a.animateLayout()
	s.selection.Set(refs)
	a.syncDraftDefaults(s)
	a.scheduleThumbnails()
	if l := a.link; l != nil && l.client != nil {
		s.selectEpoch++
		s.selectQueue = &companion.Selection{ProjectID: s.id, References: refs}
		a.publishSelection(l, s)
	}
}

func (a *phone) publishSelection(l *liveLink, s *boardSession) {
	if s.selectBusy || s.selectQueue == nil {
		return
	}
	selection := *s.selectQueue
	epoch := s.selectEpoch
	s.selectBusy, s.selectQueue = true, nil
	go func() {
		ctx, stop := context.WithTimeout(l.ctx, 8*time.Second)
		defer stop()
		saved, err := l.client.Select(ctx, selection)
		if err != nil {
			a.diagf("publish selection failed err=%s", companion.ErrorReason(err))
		}
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			s.selectBusy = false
			if lostAccess(err) {
				a.linkFailed(l, err, 0)
				return
			}
			if s.selectEpoch == epoch {
				s.selectEpoch++
				if err != nil {
					s.message.Set("电脑未确认选区，正在重新读取。")
				} else if saved.ProjectID == s.id {
					a.animateLayout()
					s.selection.Set(saved.References)
					a.syncDraftDefaults(s)
				}
				a.refreshBoard(l, s.id)
			}
			a.publishSelection(l, s)
		})
	}()
}

func (a *phone) focusDesktop(s *boardSession, nodeID string) {
	l := a.link
	switch {
	case nodeID == "":
		s.message.Set("请先选择要在电脑上定位的节点。")
		return
	case l == nil || l.client == nil:
		s.message.Set("连接电脑后可定位。")
		return
	case s.focusing:
		return
	}
	s.focusing = true
	s.message.Set("正在电脑上定位…")
	command := companion.Command{ID: uuid.NewString(), Kind: "focus", ProjectID: s.id, NodeID: nodeID}
	go func() {
		ctx, stop := context.WithTimeout(l.ctx, 10*time.Second)
		defer stop()
		receipt, err := l.client.Execute(ctx, command)
		if err != nil {
			a.diagf("focus desktop failed err=%s", companion.ErrorReason(err))
		}
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			s.focusing = false
			if lostAccess(err) {
				a.linkFailed(l, err, 0)
				return
			}
			if err == nil && receipt.CommandID == command.ID && receipt.Status == "focused" {
				s.message.Set("已在电脑上定位。")
			} else {
				s.message.Set(commandProblem(err, "电脑定位结果未确认，可重新定位。"))
			}
		})
	}()
}

func (a *phone) sendDraft(s *boardSession, target selectionTarget) bool {
	if !a.submit(s, target) {
		a.haptic(core.HapticError)
		return false
	}
	a.haptic(core.HapticSuccess)
	a.closeComposer()
	return true
}

func (a *phone) submit(s *boardSession, target selectionTarget) bool {
	if a.host == nil || a.pendingFor(s.id) {
		return false
	}
	if a.connection.GetUntracked() != online {
		s.message.Set("电脑离线，草稿已保留。重新连接后可提交。")
		return false
	}
	board := s.board.GetUntracked()
	if board == nil {
		s.message.Set("请连接电脑并打开画布后再生成。")
		return false
	}
	d := s.draft.GetUntracked()
	prompt := strings.TrimSpace(d.Prompt)
	if prompt == "" || len(prompt) > 32<<10 {
		s.message.Set("请输入有效的创作提示词。")
		return false
	}
	params, err := d.commandParams(board.QualitySelectable)
	if err != nil {
		s.message.Set(err.Error())
		return false
	}
	if len(target.References) > 8 {
		s.message.Set("最多使用 8 张参考图片。")
		return false
	}
	if hasStaleReference(board, target.References) {
		s.message.Set("参考图已移除或换版。重新选图后更新参考。")
		return false
	}
	command := companion.Command{ID: uuid.NewString(), Kind: "generate", ProjectID: s.id, Prompt: prompt, Params: params, References: slices.Clone(target.References)}
	a.host.Commands = append(a.host.Commands, commandRecord{Command: command, Pairing: a.pairing})
	if !a.save() {
		a.host.Commands = a.host.Commands[:len(a.host.Commands)-1]
		return false
	}
	s.message.Set("")
	a.commands.Update(func(n uint64) uint64 { return n + 1 })
	if l := a.link; l != nil && l.client != nil {
		a.pumpCommands(l)
	}
	return true
}

func (a *phone) pendingFor(project string) bool {
	if a.host == nil {
		return false
	}
	for _, record := range a.host.Commands {
		if record.Pairing == a.pairing && record.Command.ProjectID == project && record.pending() {
			return true
		}
	}
	return false
}

func commandProblem(err error, fallback string) string {
	var problem *companion.Problem
	if errors.As(err, &problem) && problem.Message != "" {
		return problem.Message
	}
	return fallback
}

type commandOutcome struct {
	receipt *companion.Receipt
	failure string
	wait    string
	err     error
}

func commandResult(receipt companion.Receipt, id string) *companion.Receipt {
	if receipt.CommandID != id {
		return nil
	}
	switch receipt.Status {
	case "accepted":
		if len(receipt.RunIDs) != 0 {
			return &receipt
		}
	case "rejected":
		return &receipt
	}
	return nil
}

func advanceCommand(ctx context.Context, c companion.Backend, record commandRecord, pairing string) commandOutcome {
	id := record.Command.ID
	receipt, err := c.Receipt(ctx, id)
	if err == nil {
		if result := commandResult(receipt, id); result != nil {
			return commandOutcome{receipt: result}
		}
		return commandOutcome{wait: "桌面正在确认指令。"}
	}
	if companion.Status(err) != 404 {
		return commandOutcome{err: err}
	}
	if record.Pairing != pairing {
		return commandOutcome{wait: "旧配对的回执尚不可查询。"}
	}
	receipt, err = c.Execute(ctx, record.Command)
	if err == nil {
		if result := commandResult(receipt, id); result != nil {
			return commandOutcome{receipt: result}
		}
		return commandOutcome{wait: "桌面正在确认指令。"}
	}
	switch companion.Status(err) {
	case 400, 404, 409, 410, 422:
		// Some servers store the rejection as a durable receipt. Read it
		// before presenting the response as a local rejection.
		saved, readErr := c.Receipt(ctx, id)
		if readErr == nil {
			if result := commandResult(saved, id); result != nil {
				return commandOutcome{receipt: result}
			}
			return commandOutcome{wait: "桌面正在确认指令。"}
		}
		if companion.Status(readErr) != 404 {
			return commandOutcome{err: readErr}
		}
		return commandOutcome{failure: commandProblem(err, "电脑拒绝了这条指令。")}
	default:
		return commandOutcome{err: err}
	}
}

func (a *phone) pumpCommands(l *liveLink) {
	if l.commandBusy || l.client == nil {
		return
	}
	if l.commandWake != nil {
		l.commandWake()
		l.commandWake = nil
	}
	now := time.Now()
	var next time.Time
	for _, record := range a.host.Commands {
		id := record.Command.ID
		when, requested := l.nextCheck[id]
		if !record.pending() || (record.Pairing != a.pairing && !requested) {
			continue
		}
		if when.After(now) {
			if next.IsZero() || when.Before(next) {
				next = when
			}
			continue
		}
		a.checkCommand(l, record)
		return
	}
	if !next.IsZero() {
		l.commandWake = a.cx.AfterFunc(time.Until(next), func() {
			l.commandWake = nil
			if a.link == l {
				a.pumpCommands(l)
			}
		})
	}
}

func (a *phone) checkCommand(l *liveLink, record commandRecord) {
	l.commandBusy = true
	id, pairing := record.Command.ID, a.pairing
	go func() {
		ctx, stop := context.WithTimeout(l.ctx, 30*time.Second)
		defer stop()
		result := advanceCommand(ctx, l.client, record, pairing)
		a.cx.Post(func() {
			if a.link != l {
				return
			}
			l.commandBusy = false
			if lostAccess(result.err) {
				a.linkFailed(l, result.err, 0)
				return
			}
			if result.receipt != nil || result.failure != "" {
				for i := range a.host.Commands {
					saved := &a.host.Commands[i]
					if saved.Command.ID == id {
						saved.Receipt, saved.Failure = result.receipt, result.failure
						a.save()
						break
					}
				}
				delete(l.nextCheck, id)
				delete(a.commandNote, id)
				if a.active.GetUntracked() == record.Command.ProjectID {
					a.refreshBoard(l, record.Command.ProjectID)
				}
			} else {
				if record.Pairing == pairing {
					l.nextCheck[id] = time.Now().Add(5 * time.Second)
				} else {
					delete(l.nextCheck, id)
				}
				message := result.wait
				if message == "" {
					message = "回执待确认，连接恢复后会继续查询。"
				}
				a.commandNote[id] = message
			}
			a.commands.Update(func(n uint64) uint64 { return n + 1 })
			a.pumpCommands(l)
		})
	}()
}
