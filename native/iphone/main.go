package main

import (
	"context"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/mobile"
)

func main() { nsgo.Run(runPhone) }

type connectionState uint8

const (
	connecting connectionState = iota
	online
	offline
	revoked
)

type boardSession struct {
	boardError *core.Signal[string]
	id         string
	board      *core.Signal[*companion.Board]
	selection  *core.Signal[[]companion.Reference]
	inspection *core.Signal[string]
	draft      *core.Signal[draft]
	view       *core.Signal[viewport]
	message    *core.Signal[string]
	multi      *core.Signal[bool]
	size       core.Size
	gesture    canvasGesture
	paintLog   canvasPaintStats
	paintAt    time.Time

	selectEpoch uint64
	selectQueue *companion.Selection
	selectBusy  bool
	focusing    bool
}

type listFilter uint8

const (
	filterAll listFilter = iota
	filterCurrent
	filterRunning
	filterDone
)

type phone struct {
	cx      *core.Scope
	secrets core.Secrets
	path    string
	readErr error
	local   localState
	host    *hostState
	creds   companion.Credentials
	pairing string

	diag         *phoneDiagLog
	credentialMu sync.Mutex

	foreground bool
	desktopMic string
	loadingKey bool
	setupStop  context.CancelFunc
	retryStop  func() bool
	link       *liveLink
	capture    *speechCapture
	boards     map[string]*boardSession
	thumbs     thumbnailCache

	ready          *core.Signal[bool]
	paired         *core.Signal[bool]
	setup          *core.Signal[bool]
	setupBusy      *core.Signal[bool]
	setupError     *core.Signal[string]
	lastLinkError  *core.Signal[string]
	invite         *core.Signal[string]
	address        *core.Signal[string]
	connection     *core.Signal[connectionState]
	storeError     *core.Signal[string]
	projects       *core.Signal[[]companion.Project]
	active         *core.Signal[string]
	composerOpen   *core.Signal[bool]
	showTasks      *core.Signal[bool]
	dirFilter      *core.Signal[listFilter]
	taskFilter     *core.Signal[listFilter]
	canvasMenuOpen *core.Signal[bool]
	customPxOpen   *core.Signal[bool]
	manualPairOpen *core.Signal[bool]
	speech         *core.Signal[string]
	recording      *core.Signal[bool]
	transcript     *core.Signal[string]
	paramsOpen     *core.Signal[bool]
	holdingNode    *core.Signal[string]
	inspectNode    *core.Signal[string]
	commands       *core.Signal[uint64]
	commandNote    map[string]string
}

func newPhone(cx *core.Scope, path string) *phone {
	secrets := cx.Secrets()
	secrets.Service = "app.canvepp.iphone"
	secrets.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
	local, err := readLocalState(path)
	a := &phone{
		cx: cx, secrets: secrets, path: path, local: local, readErr: err,
		boards: make(map[string]*boardSession),
		ready:  core.NewSignal(cx, false), paired: core.NewSignal(cx, false),
		setup: core.NewSignal(cx, false), setupBusy: core.NewSignal(cx, false),
		setupError: core.NewSignal(cx, ""), invite: core.NewSignal(cx, ""), address: core.NewSignal(cx, ""),
		lastLinkError: core.NewSignal(cx, ""),
		connection:    core.NewSignal(cx, connecting), storeError: core.NewSignal(cx, ""),
		projects: core.NewSignalFunc(cx, []companion.Project(nil), slices.Equal),
		active:   core.NewSignal(cx, ""), composerOpen: core.NewSignal(cx, false), showTasks: core.NewSignal(cx, false),
		dirFilter: core.NewSignal(cx, filterAll), taskFilter: core.NewSignal(cx, filterAll),
		canvasMenuOpen: core.NewSignal(cx, false), customPxOpen: core.NewSignal(cx, false), manualPairOpen: core.NewSignal(cx, false),
		speech: core.NewSignal(cx, ""), recording: core.NewSignal(cx, false),
		transcript: core.NewSignal(cx, ""), paramsOpen: core.NewSignal(cx, false), holdingNode: core.NewSignal(cx, ""), inspectNode: core.NewSignal(cx, ""),
		commands:    core.NewSignal(cx, uint64(0)),
		commandNote: make(map[string]string),
	}
	a.thumbs.init(cx)
	if err != nil {
		a.storeError.Set("无法读取手机上的草稿和回执。")
	}
	return a
}

func runPhone(cx *core.Scope) core.Node {
	a := newPhone(cx, filepath.Join(cx.DataDir(), "companion-state.json"))
	logDir := cx.LogsDir()
	if logDir == "" {
		logDir = filepath.Join(filepath.Dir(a.path), "logs")
	}
	var err error
	a.diag, err = openPhoneDiagLog(logDir)
	if err != nil {
		log.Printf("[companion] open diagnostic log failed err=%s", companion.ErrorReason(err))
	} else {
		companion.SetLogger(a.diagf)
	}
	a.diagf("app started")
	mobile.OnOpenLinks(cx, func(links []string) {
		for _, link := range links {
			if strings.HasPrefix(strings.ToLower(link), "canvepp://") && !a.setupBusy.GetUntracked() && a.capture == nil {
				a.useInvite(link)
				break
			}
		}
	})
	cx.Effect(func() {
		switch cx.Env().Lifecycle() {
		case core.LifecycleActive:
			if !a.foreground {
				a.foreground = true
				a.diagf("lifecycle active")
				if a.paired.GetUntracked() {
					a.connect()
				} else if !a.ready.GetUntracked() {
					a.loadPairing()
				}
			}
		case core.LifecycleBackground:
			if a.foreground {
				a.foreground = false
				a.diagf("lifecycle background")
				a.suspend()
			}
		}
	})
	cx.Cleanup(func() {
		a.closeLink()
		if a.setupStop != nil {
			a.setupStop()
		}
		if a.capture != nil {
			cancelSpeech()
		}
		if a.diag != nil {
			companion.SetLogger(nil)
			a.diag.close()
		}
	})
	return a.interfaceView()
}

func (a *phone) suspend() {
	if s := a.boards[a.active.GetUntracked()]; s != nil {
		a.cancelImageHold(&s.gesture)
	}
	a.closeLink()
	if a.capture != nil {
		a.preserveSpeech(a.capture, "录音已暂停，文字已保留。")
	}
	if a.paired.GetUntracked() {
		a.setConnection(offline)
	}
}

func (a *phone) hostFor(saved companion.Credentials) {
	host := a.local.host(identity(saved.Fingerprint))
	if a.host != host {
		a.closeLink()
		a.cx.DismissKeyboard()
		a.dirFilter.Set(filterAll)
		a.host = host
		a.boards = make(map[string]*boardSession)
		a.thumbs.clear()
		a.commandNote = make(map[string]string)
		a.active.Set("")
		a.inspectNode.Set("")
		a.holdingNode.Set("")
		a.closeComposer()
		a.showTasks.Set(false)
		a.taskFilter.Set(filterAll)
	}
	a.creds = saved
	a.pairing = identity(saved.Token)
	a.paired.Set(true)
	a.projects.Set(slices.Clone(host.Projects))
	a.commands.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *phone) save() bool {
	if a.readErr != nil {
		return false
	}
	if err := writeLocalState(a.path, a.local); err != nil {
		a.storeError.Set("无法保存草稿或任务回执。")
		return false
	}
	a.storeError.Set("")
	return true
}

func (a *phone) session(id string) *boardSession {
	if id == "" || a.host == nil {
		return nil
	}
	if existing := a.boards[id]; existing != nil {
		return existing
	}
	s := &boardSession{id: id, boardError: core.NewSignal(a.cx, ""),
		board:      core.NewSignal[*companion.Board](a.cx, nil),
		selection:  core.NewSignalFunc(a.cx, []companion.Reference(nil), slices.Equal),
		inspection: core.NewSignal(a.cx, ""),
		draft:      core.NewSignal(a.cx, a.host.Drafts[id]),
		view:       core.NewSignal(a.cx, a.host.Views[id]),
		message:    core.NewSignal(a.cx, ""), multi: core.NewSignal(a.cx, false),
	}
	a.boards[id] = s
	return s
}

func (a *phone) openBoard(id string) {
	if id == "" || a.capture != nil {
		return
	}
	a.haptic(core.HapticLight)
	a.active.Set(id)
	a.inspectNode.Set("")
	a.desktopMic = ""
	a.closeComposer()
	a.showTasks.Set(false)
	a.taskFilter.Set(filterAll)
	if a.link != nil && a.link.client != nil {
		a.refreshBoard(a.link, id)
	}
	a.scheduleThumbnails()
}

func (a *phone) closeComposer() {
	if a.composerOpen.GetUntracked() {
		a.haptic(core.HapticLight)
		a.cx.DismissKeyboard()
	}
	a.paramsOpen.Set(false)
	a.composerOpen.Set(false)
	a.customPxOpen.Set(false)
	a.canvasMenuOpen.Set(false)
}

func (a *phone) openComposer() {
	if !a.composerOpen.GetUntracked() {
		a.haptic(core.HapticLight)
	}
	a.canvasMenuOpen.Set(false)
	a.composerOpen.Set(true)
}

func (a *phone) backToProjects() {
	if a.capture != nil {
		a.finishSpeech()
		return
	}
	if s := a.boards[a.active.GetUntracked()]; s != nil {
		a.cancelImageHold(&s.gesture)
	}
	a.cx.DismissKeyboard()
	a.desktopMic = ""
	a.haptic(core.HapticLight)
	a.active.Set("")
	a.inspectNode.Set("")
	a.closeComposer()
	a.showTasks.Set(false)
	a.taskFilter.Set(filterAll)
}

func (a *phone) setDraft(s *boardSession, next draft) {
	if s.draft.GetUntracked() == next {
		return
	}
	s.draft.Set(next)
	a.host.Drafts[s.id] = next
	a.save()
}

func (a *phone) rememberView(s *boardSession) {
	if next := s.view.GetUntracked(); next != a.host.Views[s.id] {
		a.host.Views[s.id] = next
		a.save()
	}
}

func (a *phone) projectName(id string) string {
	for _, project := range a.projects.Get() {
		if project.ID == id {
			return project.Name
		}
	}
	return "画布"
}

func (a *phone) loadPairing() {
	if a.loadingKey {
		return
	}
	a.loadingKey = true
	a.setupError.Set("")
	go func() {
		saved, err := loadCredentials(a.secrets)
		if err != nil {
			a.diagf("load pairing failed err=%s", credentialErrorReason(err))
		} else {
			a.diagf("load pairing paired=%t addresses=%v", saved.Token != "", companion.DiagnosticOrigins(saved.Addresses))
		}
		a.cx.Post(func() {
			a.loadingKey = false
			if err != nil {
				a.setupError.Set("无法读取钥匙串。解锁 iPhone 后重试。")
				return
			}
			a.ready.Set(true)
			if saved.Token != "" {
				a.hostFor(saved)
				if a.foreground {
					a.connect()
				}
			}
		})
	}()
}

func (a *phone) useInvite(text string) {
	a.manualPairOpen.Set(true)
	a.invite.Set(strings.TrimSpace(text))
	a.setupError.Set("")
	a.setup.Set(true)
}

func (a *phone) scanInvite() {
	if a.setupBusy.GetUntracked() {
		return
	}
	a.cx.ScanCode(core.ScanOptions{}, func(code *core.ScannedCode, err error) {
		if err != nil {
			a.diagf("scan failed err=%s", companion.ErrorReason(err))
			a.haptic(core.HapticError)
			a.setupError.Set("无法打开扫码。请检查相机权限，或粘贴配对链接。")
		} else if code != nil {
			a.diagf("scan ok length=%d", len(code.Text))
			a.useInvite(code.Text)
		}
	})
}

func (a *phone) pair() {
	invite := strings.TrimSpace(a.invite.GetUntracked())
	if invite == "" || a.setupBusy.GetUntracked() || !a.ready.GetUntracked() {
		return
	}
	a.cx.DismissKeyboard()
	a.setupError.Set("")
	a.setupBusy.Set(true)
	ctx, stop := context.WithTimeout(context.Background(), 25*time.Second)
	a.setupStop = stop
	go func() {
		defer stop()
		a.diagf("pair requested")
		saved, err := companion.Pair(ctx, invite, "iPhone")
		message := pairError(err)
		if err == nil {
			if err = a.writeCredentials(saved); err != nil {
				message = "配对凭据无法写入钥匙串。请在电脑上创建新邀请后重试。"
			}
		}
		a.cx.Post(func() {
			a.setupStop = nil
			a.setupBusy.Set(false)
			a.setupError.Set(message)
			if err != nil {
				a.haptic(core.HapticError)
				return
			}
			a.haptic(core.HapticSuccess)
			a.invite.Set("")
			a.address.Set("")
			a.hostFor(saved)
			a.manualPairOpen.Set(false)
			a.setup.Set(false)
			if a.foreground {
				a.connect()
			}
		})
	}()
}

func pairError(err error) string {
	if err == nil {
		return ""
	}
	switch companion.Status(err) {
	case 400, 404, 410:
		return "配对链接无效或已过期，请在电脑上获取新链接。"
	case 401, 403, 409:
		return "配对邀请已失效或使用过，请在电脑上获取新邀请。"
	case 503:
		return linkError(err)
	}
	if companion.IsFingerprintMismatch(err) {
		return linkError(err)
	}
	return "配对失败。请确认电脑在线、两端网络互通，并检查邀请是否仍然有效。"
}

func (a *phone) saveAddress() {
	if a.setupBusy.GetUntracked() || !a.paired.GetUntracked() {
		return
	}
	origin, err := manualOrigin(a.address.GetUntracked())
	if err != nil {
		a.haptic(core.HapticError)
		a.setupError.Set(err.Error())
		return
	}
	a.cx.DismissKeyboard()
	a.setupError.Set("")
	a.setupBusy.Set(true)
	saved := a.creds
	probe := saved
	probe.Addresses = []string{origin}
	ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
	a.setupStop = stop
	go func() {
		defer stop()
		_, _, err := testLink(ctx, probe)
		message := ""
		if err != nil {
			message = linkError(err)
		} else {
			saved.Addresses = mergeAddresses(probe.Addresses, saved.Addresses)
			if err = a.writeCredentials(saved); err != nil {
				message = "地址无法写入钥匙串，请重试。"
			}
		}
		a.cx.Post(func() {
			a.setupStop = nil
			a.setupBusy.Set(false)
			a.setupError.Set(message)
			if err != nil {
				a.haptic(core.HapticError)
				return
			}
			a.haptic(core.HapticSuccess)
			a.creds = saved
			a.address.Set("")
			a.manualPairOpen.Set(false)
			a.setup.Set(false)
			if a.foreground {
				a.connect()
			}
		})
	}()
}

func (a *phone) forgetDesktop() {
	a.cx.ShowAlert(core.AlertConfig{
		Title: "移除此电脑？", Message: "再次连接时需要重新配对。手机上的草稿和回执会保留。",
		Actions:    []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "移除", Role: core.AlertDestructive}},
		Cancelable: true,
	}, func(index int) {
		if index != 1 || a.setupBusy.GetUntracked() {
			return
		}
		a.credentialMu.Lock()
		err := a.secrets.Delete(credentialsAccount)
		a.credentialMu.Unlock()
		if err != nil {
			a.diagf("delete pairing failed err=%s", credentialErrorReason(err))
			a.setupError.Set("无法从钥匙串移除配对。请解锁手机后重试。")
			return
		}
		a.cx.DismissKeyboard()
		a.closeLink()
		a.creds, a.pairing, a.host = companion.Credentials{}, "", nil
		a.boards = make(map[string]*boardSession)
		a.thumbs.clear()
		a.dirFilter.Set(filterAll)
		a.manualPairOpen.Set(false)
		a.paired.Set(false)
		a.lastLinkError.Set("")
		a.setConnection(offline)
		a.projects.Set(nil)
		a.active.Set("")
		a.inspectNode.Set("")
		a.closeComposer()
		a.showTasks.Set(false)
		a.taskFilter.Set(filterAll)
		a.invite.Set("")
		a.address.Set("")
		a.setupError.Set("")
	})
}
