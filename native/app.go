package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
)

type saveQueue struct {
	store     *Store
	mu        sync.Mutex
	cond      *sync.Cond
	pending   map[string]saveSnapshot
	pendingUI *panelPlacement
	active    bool
	errors    map[string]error
	wake      chan struct{}
	report    func(string, int, error)
}

func newSaveQueue(s *Store, report func(string, int, error)) *saveQueue {
	q := &saveQueue{store: s, pending: map[string]saveSnapshot{}, errors: map[string]error{}, wake: make(chan struct{}, 1), report: report}
	q.cond = sync.NewCond(&q.mu)
	go q.loop()
	return q
}
func (q *saveQueue) Put(e *Editor) {
	p := e.Project
	p.Graph = e.canvasGraphSnapshot()
	q.mu.Lock()
	q.pending[p.ID] = e.saveSnapshot(p)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}
func (q *saveQueue) PutUI(p panelPlacement) {
	q.mu.Lock()
	q.pendingUI = &p
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}
func (q *saveQueue) loop() {
	for range q.wake {
		for {
			q.mu.Lock()
			var next saveSnapshot
			for id, s := range q.pending {
				next = s
				delete(q.pending, id)
				break
			}
			if next.Project.ID == "" {
				if q.pendingUI != nil {
					p := *q.pendingUI
					q.pendingUI, q.active = nil, true
					q.mu.Unlock()
					err := q.store.savePanel(p)
					q.mu.Lock()
					if err != nil {
						q.errors["image_panel"] = err
					} else {
						delete(q.errors, "image_panel")
					}
					q.mu.Unlock()
					if err != nil {
						q.report("", 0, err)
					}
					continue
				}
				q.active = false
				q.cond.Broadcast()
				q.mu.Unlock()
				break
			}
			q.active = true
			q.mu.Unlock()
			err := next.save(q.store)
			q.mu.Lock()
			if err == nil {
				delete(q.errors, next.Project.ID)
			} else {
				q.errors[next.Project.ID] = err
			}
			q.mu.Unlock()
			q.report(next.Project.ID, next.Project.Revision, err)
		}
	}
}
func (q *saveQueue) Flush() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waitLocked()
	for _, err := range q.errors {
		return err
	}
	return nil
}

func (q *saveQueue) waitLocked() {
	for len(q.pending) > 0 || q.pendingUI != nil || q.active {
		q.cond.Wait()
	}
}

type desktop struct {
	store                  *Store
	win                    *nsdesk.Window
	images                 *ImageCache
	saves                  *saveQueue
	editors                map[string]*Editor
	order                  []string
	editor                 *Editor
	libraryKey             string
	libraryCache           []libraryEntry
	libraryGroups          []libraryGroup
	libraryList            ui.ListState
	groupList              ui.ListState
	historyView, trashView galleryViewport
	libraryVisible         []libraryEntry
	libraryFilterKey       string
	appearance             string
	skinPreferences        skinPreferences
	skinPreferenceError    string
	frosted                bool
	rail                   sidebarLayout
	railVisualWidth        float32
	railDragging           bool
	railGrabOffset         float32
	canvasSort             int
	canvasIndex            canvasDirectoryIndex
	groupOpen              bool
	canvasQuery            string
	galleryQuery           string
	canvasSearch           searchControl
	gallerySearch          searchControl
	galleryGrouping        int
	gallerySort            int
	trashSort              int
	galleryGroup           string
	trashGroup             string
	deleteSessionOpen      bool
	deleteSessionID        string
	searchResults          ui.ListState
	dock                   dockLayout
	adobeBusy              bool
	closeAfterAdobe        bool
	exitFromTray           bool
	adobeShortcutError     string
	renameOpen             bool
	renameProjectID        string
	renameDraft            string
	runRevision            int
	canvasGeneration       *canvasGenerationIndex
	imageReveals           map[string]imageReveal
	legacyPrompts          map[string]string
	legacyRecords          []imageRecord
	lineage                *imageLineage
	imageDrawer            string
	creationEditing        bool
	creationRecordID       string
	creationList           ui.ListState
	drawerContext          string
	reusePending           *imageRecord
	runs                   []NativeRun
	running                map[string]bool
	parallelGeneration     bool
	generationSlots        chan struct{}
	left                   string
	panel                  panelPlacement
	panelGrab              ui.Point
	panelDragStart         ui.Point
	panelHandle            ui.Handle
	panelDragging          bool
	settingsOpen           bool
	settingsWin            *nsdesk.Window
	settingsBounds         nsdesk.Rectangle
	backupSettings         settingsTask
	importSettings         settingsTask
	importNoteSettings     settingsTask
	restoreSettings        settingsTask
	openLibrarySettings    settingsTask
	overview               overviewState
	noticeOverview         overviewState
	generationNotices      generationNoticeTracker
	notes                  canvasNoteEditing
	noteWindows            noteWindows
	noteHotkey             noteHotkey
	textEdit               *canvasTextEdit
	textPlacing            bool
	canvasTimeline         canvasTimeline
	explorerPreview        *explorerPreview
	logExhausted           map[string]bool
	logSummary             OperationSummary
	summaryBusy            bool
	summaryError           string
	settingsTab            int
	assistant              *assistantBar
	materials              *materialsPanel
	hotkey                 *spaceMonitor
	hotkeyEnabled          bool
	hotkeyStatus           string
	hotkeyEpoch            uint64
	localSpace             tripleSpace

	notesLibrary              notesLibrary
	noteLibraryCanvasRevision uint64
	notePreferences           notePreferences
	notePreferenceError       string

	purgeOpen          bool
	purgeBusy          bool
	purgeKey           string
	purgeAnchorDrawn   bool
	status             string
	notices            []noticeItem
	prompt             string
	notePromptID       string
	draftKey           string
	draftPixelRevision int
	draftSelectedCount int
	draftEditor        *Editor
	draftSelection     []string
	width, height      float64
	count              int
	quality            string
	ratio              int
	ratioMenuOpen      bool
	canvas             ui.Handle
	hover              string
	hoverExitAt        time.Time
	pointer            Point
	start              Point
	panStart           Viewport
	gesture            string
	noteResizeEditor   *Editor
	space              bool
	selectionRect      *Rect
	addSelection       bool
	canvasW, canvasH   float64
	pixelRatio         float32
	fitNext            bool
	focusNodeID        string
	locatedTrashKey    string

	previewOpen        bool
	notePreview        *noteOriginalImage
	notePreviewLoading bool
	notePreviewRedraw  func()
	previewAsset       Asset
	scrollPans         bool
	openedAt           time.Time
	firstPaint         time.Time
	previewView        Viewport
	previewDrag        Point
	previewPanning     bool
	funding            fundingSettings
	companion          desktopCompanion
	models             modelSettings
	chatGPTAccount     *chatGPTAccount
	loginError         string
	loginCode          string
	cancelLogin        context.CancelFunc
	accountBusy        bool
	closing            bool
	closed             bool
	frameTimes         []int64
	frameHead          int
	paintCount         uint64
	motionTrace        *motionTrace
}

func newDesktop(s *Store) (*desktop, error) {
	a := &desktop{store: s, editors: map[string]*Editor{}, running: map[string]bool{}, left: "画布", status: "已保存", width: 1024, height: 1024, count: 1, quality: "high", frameTimes: make([]int64, 2048), openedAt: time.Now()}
	if err := a.funding.load(s); err != nil {
		return nil, err
	}
	if err := a.models.load(s); err != nil {
		return nil, err
	}
	a.panel = s.loadPanel()
	a.rail = s.loadSidebar()
	a.skinPreferences = s.loadSkinPreferences()
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key='dock_fraction'").Scan(&a.dock.fraction)
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key='appearance'").Scan(&a.appearance)
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key='frosted_appearance'").Scan(&a.frosted)
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key='parallel_generation'").Scan(&a.parallelGeneration)
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key='trackpad_pans'").Scan(&a.scrollPans)
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", companionEnabledKey).Scan(&a.companion.enabled)
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", canvasNoteColorKey).Scan(&a.notes.color)
	var restoreNotes string
	_ = s.DB.QueryRow("SELECT value FROM native_meta WHERE key=?", noteWindowRestoreKey).Scan(&restoreNotes)
	a.noteWindows.skipRestore = restoreNotes == "0" || restoreNotes == "false"
	if a.appearance != "light" && a.appearance != "dark" {
		a.appearance = ""
	}
	if err := a.reload(); err != nil {
		return nil, err
	}
	if err := a.canvasTimeline.loadVisits(s); err != nil {
		return nil, err
	}
	for i := range a.runs {
		r := &a.runs[i]
		if r.queuedCompanionRun() {
			continue // Still unclaimed. The desktop will resume this durable batch.
		}
		if r.Status == "queued" || r.Status == "preparing" || r.Status == "submitted" || r.Status == "running" {
			if r.Funding == apiFunding && r.Status == "submitted" || r.TemporaryThread {
				r.Status, r.Error = "unknown", apiUncertain
				if r.TemporaryThread {
					r.Error = "临时会话已停止，可查询已写入本机的结果"
				}
				if e := a.editors[r.ProjectID]; e != nil {
					for _, img := range e.Assets {
						if img.RunID == r.ID {
							r.Status, r.Error, r.Result = "succeeded", "", img.ID
							if reconcileResults(e, []NativeRun{*r}) {
								e.Project.Revision++
								if err := e.saveSnapshot(e.Project).save(s); err != nil {
									return nil, err
								}
							}
							break
						}
					}
				}
			} else if r.ThreadID == "" {
				r.Status, r.Error = "failed", "上次提交未完成，尚未开始生图"
			} else {
				r.Status, r.Error = "unknown", "可查询原任务结果"
			}
			if err := s.SaveRun(*r); err != nil {
				return nil, err
			}
		}
	}
	var active string
	if s.DB.QueryRow("SELECT value FROM native_meta WHERE key='active_project'").Scan(&active) == nil && a.editors[active] != nil && a.editors[active].Project.DeletedAt == "" {
		a.editor = a.editors[active]
		a.fitNext = false
	} else {
		for _, e := range a.editors {
			if e.Project.DeletedAt == "" && (a.editor == nil || len(e.Project.Graph.Nodes) > len(a.editor.Project.Graph.Nodes)) {
				a.editor = e
			}
		}
	}
	a.applyNotePreferences(s.loadNotePreferences())
	return a, nil
}
func (a *desktop) reload() error {
	a.noteLibraryCanvasRevision++
	projects, err := a.store.Projects()
	if err != nil {
		return err
	}
	for _, p := range projects {
		if a.editors[p.ID] != nil {
			continue
		}
		assets, err := a.store.Assets(p.ID)
		if err != nil {
			return err
		}
		trash, err := a.store.Trashed(p.ID)
		if err != nil {
			return err
		}
		e := newEditor(p, assets, trash)
		e.Events, err = a.store.historyOperationPage(p.ID, Operation{})
		if err != nil {
			return err
		}
		e.Purged, err = a.store.PurgedNodes(p.ID)
		if err != nil {
			return err
		}
		a.bindNoteEditor(e)
		a.editors[p.ID] = e
		a.order = append(a.order, p.ID)
	}
	if a.editor == nil {
		for _, id := range a.order {
			if a.editors[id].Project.DeletedAt == "" {
				a.editor = a.editors[id]
				a.fitNext = true
				break
			}
		}
	}
	a.runs, err = a.store.NativeRuns()
	if err != nil {
		return err
	}
	a.runRevision++
	a.legacyPrompts, err = a.store.LegacyPrompts()
	if err != nil {
		return err
	}
	a.legacyRecords, err = a.store.ImageRecords()
	if err != nil {
		return err
	}
	a.lineage = nil
	for _, e := range a.editors {
		if reconcileResults(e, a.runs) {
			if a.saves != nil {
				e.changed()
				continue
			}
			e.Project.Revision++
			if err = e.saveSnapshot(e.Project).save(a.store); err != nil {
				return err
			}
		}
	}
	a.companionEvent("projects", "")
	a.companionEvent("board", "")
	return nil
}
func (a *desktop) attach(win *nsdesk.Window) {
	a.win = win
	a.images = newImageCache(a.store, a.publish)
	a.saves = newSaveQueue(a.store, func(id string, rev int, err error) {
		a.publishApplication(func() {
			a.onCanvasSaved(id, rev, err)
		})
	})
	if a.editor == nil {
		a.createCanvas()
	}
	// NewWindow can construct its first view before the async image cache is
	// attached. Schedule a fresh frame so cold start needs no mouse interaction.
	var hotkey string
	_ = a.store.DB.QueryRow("SELECT value FROM native_meta WHERE key='assistant_hotkey'").Scan(&hotkey)
	a.hotkeyEnabled = hotkey != "false"
	a.refreshHotkey(false)
	win.Invalidate()
	a.resumeCompanionGeneration()
}
func (a *desktop) onCanvasSaved(id string, rev int, err error) {
	defer a.canvasNoteAnchorSaved(id, rev, err)
	e := a.editors[id]
	if e == nil {
		if err != nil {
			a.message(err.Error())
		}
		return
	}
	e.retryingSave = false
	if err != nil {
		if rev < e.Project.Revision && !e.dirty {
			return
		}
		e.saveError = err.Error()
		if e != a.editor || a.left != "画布" || a.settingsOpen {
			a.message("「" + e.Project.Name + "」未保存")
		}
		return
	}
	if rev == e.Project.Revision {
		e.dirty = false
		e.saveError = ""
		a.status = "已保存"
	}
}

func (a *desktop) publish(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
	}
}
func (a *desktop) changed(e *Editor) {
	a.noteLibraryCanvasRevision++
	a.discardMissingCanvasNotes(e)
	if len(a.canvasIndex.query) > 0 {
		a.canvasIndex.ids = nil
	}
	a.syncNoteWindows(e)
	a.status = "保存中…"
	if a.saves != nil {
		a.saves.Put(e)
	}
	a.companionCanvasChanged(e)
}

type noticeUndo struct {
	editor   *Editor
	revision int
}
type noticeItem struct {
	text   string
	until  time.Time
	count  int
	undo   *noticeUndo
	action *noticeAction
}

type noticeAction struct {
	icon, label string
	run         func()
}

func (a *desktop) pushNoticeAction(text, icon, label string, run func()) {
	a.appendNotice(noticeItem{text: text, count: 1, until: time.Now().Add(7 * time.Second), action: &noticeAction{icon, label, run}})
}

func (a *desktop) message(s string) { a.pushNotice(s, nil) }

// pushNotice stacks transient messages, merging repeats and keeping at most
// three; an undo affordance stays attached to its own entry.
func (a *desktop) pushNotice(s string, undo *noticeUndo) {
	now := time.Now()
	for i := range a.notices {
		if a.notices[i].text == s && a.notices[i].undo == nil && a.notices[i].action == nil && undo == nil {
			a.notices[i].count++
			a.notices[i].until = now.Add(7 * time.Second)
			return
		}
	}
	a.appendNotice(noticeItem{text: s, until: now.Add(7 * time.Second), count: 1, undo: undo})
}

func (a *desktop) appendNotice(n noticeItem) {
	a.notices = append(a.notices, n)
	if len(a.notices) > 3 {
		a.notices = a.notices[len(a.notices)-3:]
	}
}

func (a *desktop) moveSelectionToTrash() {
	e := a.editor
	if e == nil {
		return
	}
	nodes := e.Selected()
	if len(nodes) == 0 {
		return
	}
	counts := countNodes(nodes)
	e.Delete()
	a.draftKey, a.hover = "", ""
	a.pushNotice("已将 "+nodeQuantity(counts)+"移入回收站", &noticeUndo{e, e.Project.Revision})
}

func noticeCanUndo(n noticeItem, current *Editor) bool {
	u := n.undo
	return u != nil && u.editor == current && u.editor.Project.Revision == u.revision && len(u.editor.undo) > 0
}

func (a *desktop) undoNotice(i int) {
	if i < 0 || i >= len(a.notices) || !noticeCanUndo(a.notices[i], a.editor) {
		return
	}
	a.editor.Undo()
	a.draftKey = ""
	a.notices = append(a.notices[:i], a.notices[i+1:]...)
	a.message("已恢复选中内容")
}
func (a *desktop) createCanvas() {
	if a.left == allNotes && a.notes.library != nil {
		a.leaveNotesLibrary(a.createCanvas)
		return
	}
	a.commitCanvasText()
	a.commitCanvasNote()
	a.textPlacing = false
	a.closeSettings()
	a.left = "画布"
	a.canvasQuery = ""
	a.fitNext, a.focusNodeID, a.hover = false, "", ""
	p := Project{ID: uuid(), Name: "未命名画布", SchemaVersion: 1, CreatedAt: timestamp(), UpdatedAt: timestamp(), Graph: Graph{Nodes: []Node{}, Edges: []Edge{}}}
	e := newEditor(p, nil, nil)
	a.bindNoteEditor(e)
	a.editors[p.ID] = e
	a.order = append(a.order, p.ID)
	a.editor = e
	a.draftKey = ""
	a.changed(e)
	a.companionEvent("projects", "")
	a.rememberCanvasOpen(e)
}
func (a *desktop) addNode(at Point) {
	a.closeSettings()
	if a.editor == nil {
		return
	}
	if len(a.editor.Project.Graph.Nodes) >= a.editor.Project.nodeLimit() {
		a.message(fmt.Sprintf("此画布最多容纳 %d 张图片", a.editor.Project.nodeLimit()))
		return
	}
	a.editor.Add([]Node{newNode(a.editor.Project.ID, at)}, nil)
	a.draftKey = ""
	a.canvas.Focus()
}
func (a *desktop) center() Point {
	if a.editor == nil {
		return Point{48, 48}
	}
	return a.editor.World(Point{a.canvasW * .45, a.canvasH * .4})
}
func (a *desktop) syncDraft() {
	if a.editor == nil {
		return
	}
	// A pointer frame must not clone hundreds of selected cards and concatenate
	// their IDs again. Selection identities change only at selection boundaries;
	// read the current node by ID when displaying its content.
	unchanged := a.draftKey != "" && a.draftEditor == a.editor && a.draftSelectedCount == len(a.editor.Selection)
	if a.notePromptID != "" && a.notePromptNode() == nil {
		unchanged = false
	}
	if unchanged {
		for _, id := range a.draftSelection {
			if !a.editor.Selection[id] {
				unchanged = false
				break
			}
		}
	}
	if unchanged {
		if len(a.draftSelection) == 1 && a.draftPixelRevision != a.editor.Project.Revision {
			a.syncTargetPixels(a.editor.Node(a.draftSelection[0]))
		}
		return
	}
	a.draftSelection = a.draftSelection[:0]
	for _, n := range a.editor.Project.Graph.Nodes {
		if a.editor.Selection[n.ID] && n.isImage() {
			a.draftSelection = append(a.draftSelection, n.ID)
		}
	}
	a.draftEditor, a.draftKey = a.editor, "synced"
	a.draftSelectedCount = len(a.editor.Selection)
	a.drawerContext = ""
	a.ratioMenuOpen = false
	if len(a.draftSelection) > 0 {
		a.panel.Open = true
	}
	a.prompt, a.notePromptID = "", ""
	a.width, a.height = 1024, 1024
	a.count = 1
	a.quality = "high"
	a.ratio = 0
	if len(a.draftSelection) == 1 {
		n := a.editor.Node(a.draftSelection[0])
		a.prompt = n.Config.Text
		a.syncTargetPixels(n)
		a.count = max(1, min(4, n.Config.Params.N))
		if n.Config.Params.Quality == "low" || n.Config.Params.Quality == "medium" {
			a.quality = n.Config.Params.Quality
		}
	}
}
func (a *desktop) syncTargetPixels(n *Node) {
	w, h := a.targetPixels(a.editor, n, a.editor.firstImageInputs())
	if a.width != float64(w) || a.height != float64(h) {
		a.width, a.height = float64(w), float64(h)
		a.ratio = ratioFor(a.width, a.height)
	}
	a.draftPixelRevision = a.editor.Project.Revision
}
func (a *desktop) updateDraft() { a.saveDraft(false) }

func (a *desktop) saveDraft(sizeEdited bool) {
	if a.editor == nil {
		return
	}
	nodes := a.editor.selectedImages()
	if len(nodes) != 1 {
		return
	}
	before := nodes[0]
	n := before
	if sizeEdited {
		n.Config.PixelMode = pixelsManual
		n.Config.Params.Size = fmt.Sprintf("%.0fx%.0f", a.width, a.height)
	}
	n.Config.Text = a.prompt
	n.Config.Params.Quality, n.Config.Params.N = a.quality, a.count
	n.Config.CreationStarted = true
	if n.Config == before.Config {
		return
	}
	if n.Config.PixelMode == "" {
		n.Config.PixelMode = a.pixelMode(a.editor, &before)
	}
	a.editor.Edit(n)
}
func (a *desktop) importFiles(paths []string, at Point) {
	if a.editor == nil || len(paths) == 0 {
		return
	}
	e := a.editor
	if len(e.Project.Graph.Nodes)+len(paths) > e.Project.nodeLimit() {
		a.message("画布图片数量超过限制")
		return
	}
	a.message("正在导入图片…")
	go func() {
		nodes := []Node{}
		assets := []Asset{}
		errs := []string{}
		for i, path := range paths {
			b, err := readBounded(path, maxImageBytes)
			if err != nil {
				errs = append(errs, filepath.Base(path))
				continue
			}
			n := newNode(e.Project.ID, Point{at.X + float64(i%4)*280, at.Y + float64(i/4)*320})
			asset, err := a.store.ImportImage(b, e.Project.ID, n.ID, filepath.Base(path), "import", "", []string{})
			if err != nil {
				errs = append(errs, filepath.Base(path))
				continue
			}
			n.Name = asset.Name
			n.Asset = asset.ID
			nodes = append(nodes, n)
			assets = append(assets, asset)
		}
		a.publish(func() {
			for _, asset := range assets {
				e.Assets[asset.ID] = asset
			}
			if len(nodes) > 0 {
				e.AddNamed(nodes, nil, "导入")
			}
			a.draftKey = ""
			if len(errs) > 0 {
				a.message(fmt.Sprintf("已导入 %d 张；无法读取 %s", len(nodes), strings.Join(errs, "、")))
			} else {
				a.message(fmt.Sprintf("已导入 %d 张图片", len(nodes)))
			}
		})
	}()
}
func (a *desktop) chooseImages() {
	at := a.center()
	go func() {
		paths, err := nsdesk.Dialog.Open(nsdesk.OpenDialogOptions{Parent: a.win, Title: "导入图片", Multiple: true, Filters: []nsdesk.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "webp"}}}})
		a.publish(func() {
			if err != nil {
				a.message(err.Error())
			} else {
				a.importFiles(paths, at)
			}
		})
	}()
}
func (a *desktop) exportImage(asset Asset) {
	go func() {
		src, err := a.store.AssetPath(asset)
		var saved bool
		if err == nil {
			var raw []byte
			raw, err = readBounded(src, maxStoredImageBytes)
			if err == nil && digest(raw) != asset.SHA {
				err = fmt.Errorf("图片校验失败")
			}
			if err == nil {
				saved, err = nsdesk.SaveFile(a.win, asset.Name, raw)
			}
		}
		if err == nil && !saved {
			return
		}
		a.publish(func() {
			if err != nil {
				a.message(err.Error())
			} else {
				a.message("图片已下载")
			}
		})
	}()
}
func (a *desktop) preview(asset Asset) {
	if a.notePreview != nil {
		a.closeNoteImagePreview()
	}
	a.commitCanvasNote()
	a.previewAsset = asset
	a.previewOpen = true
	a.previewView = Viewport{Zoom: 0}
	a.previewPanning = false
	if a.images != nil {
		a.images.Request(asset, 0)
	}
}
func (a *desktop) backup(owner *nsdesk.Window) {
	if a.closing || a.backupSettings.busy {
		return
	}
	a.backupSettings.busy = true
	a.commitCanvasText()
	if owner == nil {
		owner = a.win
	}
	a.afterCanvasNoteCommits(func(noteErr error) {
		if noteErr != nil {
			a.finishSettingsTask(&a.backupSettings, "", noteErr)
			return
		}
		go func() {
			paths, err := nsdesk.Dialog.Open(nsdesk.OpenDialogOptions{Parent: owner, Title: "选择备份位置", Directory: true, CreateDirectories: true})
			if err != nil || len(paths) == 0 {
				a.publishSettings(func() { a.finishSettingsTask(&a.backupSettings, "", err) })
				return
			}
			if err = a.saves.Flush(); err == nil {
				err = a.store.Backup(filepath.Join(paths[0], "Canvepp-"+time.Now().Format("20060102-150405")))
			}
			a.publishSettings(func() { a.finishSettingsTask(&a.backupSettings, "备份已保存", err) })
		}()
	})
}
func (a *desktop) importLegacy() {
	if a.closing || a.importSettings.busy {
		return
	}
	a.importSettings.busy = true
	owner := a.settingsWin
	if owner == nil {
		owner = a.win
	}
	go func() {
		paths, err := nsdesk.Dialog.Open(nsdesk.OpenDialogOptions{Parent: owner, Title: "选择旧版数据或备份目录", Directory: true, ShowHiddenFiles: true})
		if err != nil || len(paths) == 0 {
			a.publishSettings(func() { a.finishSettingsTask(&a.importSettings, "", err) })
			return
		}
		report, err := a.store.mergeLibrary(paths[0], true)
		a.publishSettings(func() {
			if err == nil && report.Imported > 0 {
				err = a.reload()
			}
			message := fmt.Sprintf("已导入 %d 张画布", report.Imported)
			if report.NotesImported > 0 {
				message += fmt.Sprintf("、%d 张便签", report.NotesImported)
			}
			if report.NotesSkipped > 0 {
				message += fmt.Sprintf("，跳过 %d 张已有便签", report.NotesSkipped)
			}
			if report.Skipped > 0 {
				message += fmt.Sprintf("，跳过 %d 张已有画布", report.Skipped)
			}
			a.finishSettingsTask(&a.importSettings, message, err)
		})
	}()
}

func (a *desktop) finishSettingsTask(task *settingsTask, message string, err error) {
	task.busy = false
	if err != nil {
		message = err.Error()
	}
	if message != "" {
		task.message, task.failed = message, err != nil
		a.message(message)
	}
}

func (a *desktop) checkAccount(login bool) {
	if a.accountBusy {
		return
	}
	a.accountBusy = true
	a.loginError = ""
	timeout := 45 * time.Second
	if login {
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	if login {
		a.cancelLogin = cancel
	}
	go func() {
		defer cancel()
		var account *chatGPTAccount
		c, err := startCodex(ctx)
		if err == nil {
			defer c.Close()
			if login {
				err = c.loginChatGPT(ctx, func(start chatLogin) error {
					a.publishSettings(func() { a.loginCode = start.UserCode })
					return nsdesk.Shell.OpenExternal(start.URL)
				})
			}
			if err == nil {
				account, err = c.readChatGPTAccount(ctx)
			}
		}
		cancelled := errors.Is(ctx.Err(), context.Canceled)
		a.publishSettings(func() {
			a.accountBusy = false
			a.cancelLogin = nil
			a.loginCode = ""
			switch {
			case err == nil:
				a.chatGPTAccount = account
			case errors.Is(err, errChatGPTSignInRequired) && !login:
				a.chatGPTAccount = nil
			case !cancelled:
				a.loginError = err.Error()
			}
		})
	}()
}
func (a *desktop) generate() {
	a.runGeneration(a.prepareCanvasGeneration())
}

// runGeneration saves, queues, and dispatches a prepared task set. Callers
// that build tasks without the panel hand them in directly.
func (a *desktop) runGeneration(runs []NativeRun) {
	if len(runs) == 0 {
		return
	}
	a.dispatchQueuedGeneration(runs, func() bool {
		if err := a.saves.Flush(); err != nil {
			a.failQueuedGeneration(runs, "画布尚未保存，未开始生成", false)
			return false
		}
		if err := a.store.QueueRuns(runs); err != nil {
			a.failQueuedGeneration(runs, "未能保存生成任务："+err.Error(), true)
			return false
		}
		return true
	})
}

func (a *desktop) dispatchQueuedGeneration(runs []NativeRun, save func() bool) {
	a.generationNotices.start(runs)
	parallel := a.parallelGeneration
	if a.generationSlots == nil {
		a.generationSlots = make(chan struct{}, 4)
	}
	slots := a.generationSlots
	go func() {
		if save != nil && !save() {
			return
		}
		awake := preventSleep()
		defer awake()
		dispatchGenerationBatch(runs, parallel, slots, func(r NativeRun) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			executeNative(ctx, a.store, r, false, a.receiveRun)
		})
	}()
}
func (a *desktop) failQueuedGeneration(runs []NativeRun, reason string, canvasSaved bool) {
	for _, r := range runs {
		r.Status, r.Error, r.UpdatedAt = "failed", reason, timestamp()
		if canvasSaved {
			if err := a.store.SaveRun(r); err != nil {
				r.operationPending = true
				log.Printf("记录未提交的生成任务：%v", err)
			}
		} else {
			r.operationPending = true
		}
		a.receiveRun(r, nil)
	}
	a.publish(func() { a.message(reason) })
}

func (a *desktop) receiveRun(r NativeRun, asset *Asset) {
	a.publishApplication(func() {
		defer a.finishGenerationNotice(r, asset)
		defer a.companionEvent("run", r.ProjectID)
		if e := a.editors[r.ProjectID]; e != nil {
			if o := runOperation(r); o != nil {
				e.showRunOperation(*o, r.operationPending)
			}
		}
		a.runRevision++
		for i := range a.runs {
			if a.runs[i].ID == r.ID {
				a.runs[i] = r
				break
			}
		}
		if r.Status == "succeeded" || r.Status == "failed" || r.Status == "unknown" || r.Status == "cancelled" {
			delete(a.running, r.ID)
		}
		if asset != nil {
			e := a.editors[r.ProjectID]
			if e == nil {
				return
			}
			e.Assets[asset.ID] = *asset
			if adoptGeneratedResult(e, r.NodeID, asset.ID) && r.Status == "succeeded" {
				a.beginImageReveal(e, r.NodeID, asset.ID)
			}
			e.changed()
		}
		if r.Error != "" {
			a.message(r.Error)
		}
	})
}
func (a *desktop) recoverRun(r NativeRun) {
	if a.running[r.ID] {
		return
	}
	a.running[r.ID] = true
	a.runRevision++
	a.companionEvent("run", r.ProjectID)
	if r.Funding.subscription() && r.Status != "succeeded" {
		a.generationNotices.start([]NativeRun{r})
	}
	go func() {
		awake := preventSleep()
		defer awake()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		executeNative(ctx, a.store, r, true, a.receiveRun)
	}()
}

func (a *desktop) view(c *ui.Context) {
	a.notePreviewRedraw = c.Invalidate
	defer beginHints(c)()
	a.pixelRatio = c.PixelRatio()
	if a.images != nil {
		a.images.BeginFrame()
	}
	if m := a.materials; m != nil && m.web != nil && m.web.browser != nil && !a.wantsPinterestBrowser() {
		m.web.browser.hide()
	}
	a.purgeAnchorDrawn = false
	canvasPage := a.left == "画布"
	if owner := a.noteResizeEditor; owner != nil && (!canvasPage || a.editor != owner || a.previewOpen || a.closing) {
		a.endCanvasNoteResize(false)
	}
	if !canvasPage {
		clear(a.imageReveals)
	}
	t := workspaceTheme(c, a.appearance)
	c.SetTheme(t)
	surround := a.workspaceSurface(c, t.Surface, .65)
	c.Root().Background(surround)
	// Do not mount new editors, lay out source text, or load reference previews
	// on the critical drag path. The canvas selection moves immediately; the
	// inspector catches up on release, including a simple click.
	if a.gesture == "" && !a.panelDragging && !a.dock.dragging {
		a.syncDraft()
		a.syncImageDrawer()
	}
	a.refreshAssistantTextContext()
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeySpace, a.showAssistant)
	c.OnShortcut(ui.Cmd, ui.KeyComma, a.toggleSettings)
	if a.dockVisible() && a.dock.active == dockPinterest && a.materials != nil && a.materials.showNativePins {
		// Register at the window scope: opening configuration removes the
		// focused launch button, so a content-subtree shortcut has no owner.
		c.OnShortcut(0, ui.KeyEscape, a.backInMaterials)
	}
	// Tint the whole window surround once so the rail and exposed corners meet seamlessly.
	disable(ui.Column(c).Fill(), a.closing || a.purgeBusy).Children(func() {
		a.workspaceTitleBar(c)
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
			a.controlPanel(c)
			ui.Box(c.Key("workspace-content")).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() {
				key, inset, shift := a.left, float32(contentInset), float32(5)
				if canvasPage {
					inset, shift = canvasInset, 0
					if a.editor != nil {
						key += "/" + a.editor.Project.ID
					}
				}
				page := ui.Box(c.Key(key)).Fill().Padding(0, inset, inset, 0)
				paneMotion(c, page, 0, shift).Children(func() {
					content := c
					if a.skinPreferences.Workspace != "" {
						content = c.WithControlBackground(t.Background)
					}
					surfaceKey := a.left
					switch a.left {
					case allCanvases:
						a.canvasTimelinePage(content)
					case allPictures, generatedPictures:
						a.overviewPage(content)
						surfaceKey = allPictures
						if title := a.pictureOverview().title; title != "" {
							surfaceKey = title
						}
					case allNotes:
						a.notesLibraryPage(content)
					case "画布":
						ui.Row(c).Fill().Children(func() {
							a.canvasView(content)
							a.rightDock(c)
						})
					default:
						a.galleryView(content)
						surfaceKey = "gallery-" + a.left
					}
					if !canvasPage {
						a.applyWorkspaceSkin(c, page.Child(surfaceKey))
					}
				})
			})
		})
	})
	{
		now := time.Now()
		live := a.notices[:0]
		var next time.Duration
		for _, n := range a.notices {
			if now.Before(n.until) {
				live = append(live, n)
				if next == 0 || n.until.Sub(now) < next {
					next = n.until.Sub(now)
				}
			}
		}
		a.notices = live
		if len(live) > 0 {
			stack := ui.Column(c.Key("notices")).Absolute().Bottom(48).Left(80).MaxWidth(620).Gap(6)
			stack.Children(func() {
				for i, n := range live {
					i, n := i, n
					notice := ui.Row(c.Key(fmt.Sprintf("notice-%d", i))).Padding(8, 14).Gap(12).AlignItems(ui.Center).Radius(12).Background(t.Inverse)
					paneMotion(c, notice, 0, 6).Children(func() {
						text := n.text
						if n.count > 1 {
							text = fmt.Sprintf("%s ×%d", text, n.count)
						}
						ui.Text(c, text).TextColor(t.InverseText).MaxLines(3)
						if n.action != nil {
							iconButton(c, n.action.icon, n.action.label, func() {
								if i < len(a.notices) && a.notices[i].action == n.action {
									a.notices = append(a.notices[:i], a.notices[i+1:]...)
									n.action.run()
								}
							}).Background(t.Inverse).TextColor(t.InverseText)
						}
						if noticeCanUndo(n, a.editor) {
							iconButton(c, "undo", "撤销移入回收站", func() { a.undoNotice(i) }).Background(t.Inverse).TextColor(t.InverseText)
						}
					})
				}
			})
			c.After(next)
		}
	}
	if !a.purgeAnchorDrawn {
		a.purgeOpen = false
		a.purgeKey = ""
	}
	a.renameDialog(c)
	a.deleteSessionDialog(c)
	if a.previewOpen {
		a.previewModal(c)
	} else if a.notePreview != nil {
		a.closeNoteImagePreview()
	}
}

func (a *desktop) openWorkspace(page string) {
	if a.left == allNotes && page != allNotes && a.notes.library != nil {
		a.leaveNotesLibrary(func() { a.openWorkspace(page) })
		return
	}
	a.commitCanvasText()
	a.commitCanvasNote()
	a.textPlacing = false
	a.closeSettings()
	a.left, a.groupOpen = page, false
	a.locatedTrashKey = ""
	a.hover = ""
}

func statusLabel(status string) string {
	switch status {
	case "queued":
		return "等待生成"
	case "preparing", "submitted", "running":
		return "正在生成"
	case "recovering":
		return "正在查询结果"
	case "decoding":
		return "正在载入结果"
	case "cancelled":
		return "已取消"
	case "unknown":
		return "待查询结果"
	case "failed":
		return "生成未完成"
	case "succeeded":
		return "已完成"
	default:
		return status
	}
}
func (a *desktop) assetPrompt(asset Asset) string {
	for _, r := range a.runs {
		if r.ID == asset.RunID {
			return r.Prompt
		}
	}
	if prompt := a.legacyPrompts[asset.RunID]; prompt != "" {
		return prompt
	}
	if e := a.editors[asset.ProjectID]; e != nil {
		if n := e.Node(asset.NodeID); n != nil {
			return n.Config.Text
		}
		for _, tr := range e.Trash {
			if tr.Node.ID == asset.NodeID {
				return tr.Node.Config.Text
			}
		}
	}
	return ""
}

var ratios = []struct {
	label string
	w, h  int
}{{"1:1", 1, 1}, {"4:3", 4, 3}, {"3:4", 3, 4}, {"3:2", 3, 2}, {"2:3", 2, 3}, {"16:9", 16, 9}, {"9:16", 9, 16}, {"21:9", 21, 9}}

func ratioFor(w, h float64) int {
	for i, r := range ratios {
		if math.Abs(w/h-float64(r.w)/float64(r.h)) < .002 {
			return i
		}
	}
	return -1
}
func (a *desktop) creationForm(c *ui.Context) {
	ui.Column(c.Key("image-settings")).Grow(1).FillWidth().Children(func() {
		if a.editor == nil || len(a.draftSelection) == 0 && a.notePromptNode() == nil {
			ui.Column(c).Grow(1).Center().Gap(12).Children(func() {
				emptyIcon(c, "canvas")
				ui.Text(c, "未选中图片").TextColor(c.Theme().TextMuted)
			})
			return
		}
		thinScroll(ui.Scroll(c.Key("creation-scroll")), nil).Grow(1).Padding(creationTopPad, 13, creationBottomPad, 13).Gap(creationFormGap).Children(func() {
			ids := a.draftSelection
			if len(ids) > 1 {
				ui.Row(c).MaxWidth(231).Gap(5).Wrap().Children(func() {
					for _, id := range ids[:min(8, len(ids))] {
						n := a.editor.Node(id)
						if n == nil {
							continue
						}
						if asset, ok := a.editor.Assets[n.Asset]; ok && a.images != nil {
							a.images.Request(asset, 512)
							if b := a.images.Get(asset, 512); b != nil {
								ui.Image(c.Key(n.ID), b).Size(54, 54).Fit(ui.Cover).Radius(4)
							}
						}
					}
				})
			}
			ui.Column(c).FillWidth().Gap(creationPromptGap).Children(func() {
				ui.Text(c, "提示词").Height(creationPromptLabelHeight).FontSize(12).TextColor(c.Theme().TextMuted)
				input := editHint(c, ui.TextArea(c.Key("prompt"), &a.prompt).Label("编辑提示词"), "编辑图片提示词").
					Placeholder("写下你的提示词…").FillWidth().Height(creationPromptHeight).Padding(8, 10).
					FontSize(13).Radius(8).Background(creationFieldColor(c.Theme())).OnChange(a.updateDraft)
				if input.Focused() {
					input.Border(1, c.Theme().Focus)
				}
			})
			a.creationParameters(c)
			_, asset, _ := a.selectedImage()
			a.imageActions(c, asset, true)
		})
	})
}
