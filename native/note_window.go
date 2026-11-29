package main

import (
	"errors"
	"time"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"

	"canvepp/native/internal/noteview"
	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	maxNoteWindows        = 12
	noteWindowMinWidth    = 220
	noteWindowMinHeight   = 160
	noteWindowFrameDelay  = 350 * time.Millisecond
	noteWindowOpenTimeout = 3 * time.Second
	noteWindowRestoreKey  = "restore_note_windows"
)

var (
	errNoteWindowLimit = errors.New("最多同时打开 12 张桌面便签")
	errNoteWindowBusy  = errors.New("正在关闭 Canvepp，请稍后重试")
	errNoteWindowOpen  = errors.New("无法打开便签窗口")
)

type noteWindows struct {
	open        map[string]*floatingNote
	saved       map[string]NoteWindow
	skipRestore bool
	baselineRSS uint64
}

type floatingNote struct {
	win                      *nsdesk.Window
	edit                     *noteEditSession
	history                  noteHistory
	record                   NoteWindow
	color                    string
	canvasSize               Point
	frameTimer               *time.Timer
	frameEpoch               uint64
	frameDirty               bool
	frameError               error
	opening                  bool
	stopOpening              func() bool
	closing                  bool
	resizeAt                 *Point
	titleDrag                noteTitleDrag
	countedBody              string
	characters               int
	colorButton, closeButton ui.Handle
}

func (a *desktop) IsNoteWindowOpen(nodeID string) bool {
	w := a.noteWindows.open[nodeID]
	return w != nil && !w.opening
}

// OpenNoteWindow pins an existing note from its owning canvas. Call on the UI thread.
func (a *desktop) OpenNoteWindow(canvas *Editor, nodeID string) error {
	if a.closing || a.closed {
		return errNoteWindowBusy
	}
	if canvas == nil || a.editors[canvas.Project.ID] != canvas || canvas.Project.DeletedAt != "" {
		return errNoteMissing
	}
	n := canvas.Node(nodeID)
	if n == nil || !n.isNote() || !canvas.visible(*n) {
		return errNoteMissing
	}
	return a.pinGlobalNote(canvas, *n)
}

func (a *desktop) OpenGlobalNoteWindow(noteID string) error {
	if err := a.store.activeNote(noteID); err != nil {
		return err
	}
	e, n := a.noteWindowCard(noteID, nil, "")
	return a.pinGlobalNote(e, n)
}

func (a *desktop) pinGlobalNote(canvas *Editor, node Node) error {
	noteID := node.noteIdentity()
	if w := a.noteWindows.open[noteID]; w != nil {
		w.focus()
		return nil
	}
	if err := a.checkNoteWindowCapacity(); err != nil {
		return err
	}
	if a.notes.library != nil && a.notes.library.node.noteIdentity() == noteID {
		a.finishLibraryNote(true, func(err error) {
			if err == nil {
				err = a.pinGlobalNote(canvas, node)
			}
			if err != nil {
				a.message(err.Error())
			}
		})
		return nil
	}
	if edit := a.notes.active; edit != nil && edit.node.noteIdentity() == noteID {
		a.commitCanvasNote()
	}
	for _, edit := range a.notes.pending {
		if edit.node.noteIdentity() == noteID {
			a.afterNoteSessionCommit(edit, func(err error) {
				if err == nil {
					err = a.OpenGlobalNoteWindow(noteID)
				}
				if err != nil {
					a.message(err.Error())
				}
			})
			return nil
		}
	}
	return a.openNoteWindow(canvas, node, true)
}

func (a *desktop) checkNoteWindowCapacity() error {
	if a.closing || a.closed {
		return errNoteWindowBusy
	}
	if len(a.noteWindows.open) >= maxNoteWindows {
		return errNoteWindowLimit
	}
	return nil
}

func noteWindowFrame(record NoteWindow) core.WindowFrame {
	return core.WindowFrame{
		X: core.Points(record.X), Y: core.Points(record.Y), Move: true,
		Width:  core.Points(max(noteWindowMinWidth, record.Width)),
		Height: core.Points(max(noteWindowMinHeight, record.Height)),
	}
}

func noteWindowSize(node Node) Point {
	q := nodeRect(node, nil)
	return Point{q.W, q.H}
}

func (a *desktop) openNoteWindow(canvas *Editor, node Node, focus bool) error {
	return a.mountNoteWindow(canvas, node, focus, false)
}

func (a *desktop) mountNoteWindow(canvas *Editor, node Node, focus, placing bool) error {
	scope := nsdesk.ApplicationScope()
	if scope == nil {
		return errNoteWindowOpen
	}
	var err error
	// OpenWindow and OnClosing use the current NSGo owner. A canvas toolbar
	// can be unmounted as soon as focus moves to the note.
	scope.Run(func() { err = a.createNoteWindow(scope, canvas, node, focus, placing) })
	return err
}

func (a *desktop) createNoteWindow(scope *core.Scope, canvas *Editor, node Node, focus, placing bool) error {
	noteID := node.noteIdentity()
	frame, saved := a.noteWindows.saved[noteID]
	size := noteWindowSize(node)
	if !saved {
		workspace := a.win.Frame()
		offset := float64(48 + 24*len(a.noteWindows.open))
		frame = NoteWindow{NoteID: noteID, Pinned: true,
			X: float64(workspace.X) + offset, Y: float64(workspace.Y) + offset,
			Width: max(noteWindowMinWidth, size.X), Height: max(noteWindowMinHeight, size.Y)}
		if placing {
			work := quickNoteWorkArea()
			frame.X = float64(work.X) + max(0, (float64(work.Width)-frame.Width)/2)
			frame.Y = float64(work.Y) + max(0, float64(work.Height)/3-frame.Height/2)
		}
	}
	frame.Open = false
	if a.motionTrace != nil && len(a.noteWindows.open) == 0 {
		a.noteWindows.baselineRSS = noteWindowResidentBytes()
	}
	w := a.newFloatingNote(canvas, node, frame)
	w.opening = true
	w.edit.placing, w.edit.newNote = placing, placing
	if !placing && a.noteEditOwner(noteID) != nil {
		w.edit.passive = true
		w.edit.input.SetLocked(true)
	}
	if focus {
		w.edit.input.Focus()
	}
	w.win = nsdesk.NewWindow(nsdesk.WindowOptions{
		Title: "Canvepp 便签 · " + noteID, Frame: noteWindowFrame(frame),
		MinWidth: noteWindowMinWidth, MinHeight: noteWindowMinHeight,
		Frameless: true, Hidden: true, NoShadow: true, SkipTaskbar: true,
		AlwaysOnTop: frame.Pinned, AllWorkspaces: frame.Pinned,
		DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(func(c *ui.Context) { a.noteWindowView(c, w) }),
	})
	if w.win.IsDestroyed() {
		return errNoteWindowOpen
	}
	if a.noteWindows.open == nil {
		a.noteWindows.open = make(map[string]*floatingNote)
	}
	a.noteWindows.open[noteID] = w
	w.win.OnFrameChanged(func(frame core.WindowFrame) { a.noteWindowFrameChanged(w, frame) })
	w.stopOpening = scope.AfterFunc(noteWindowOpenTimeout, func() { a.noteWindowFailed(w, errNoteWindowOpen) })
	w.win.OnClosed(func() {
		// NSGo calls cleanup during disposal. Reconcile after it finishes.
		if a.noteWindows.open[noteID] == w {
			scope.Post(func() { a.noteWindowFailed(w, errNoteWindowOpen) })
		}
	})
	w.win.OnClose(func(event *nsdesk.CloseEvent) {
		if a.noteWindows.open[noteID] == w {
			event.PreventDefault()
			a.CloseNoteWindow(noteID)
		}
	})
	if placing {
		a.keepQuickNoteWorkspaceHidden()
	}
	w.win.Show()
	if focus {
		w.focus()
	}
	return nil
}

func (a *desktop) noteWindowFailed(w *floatingNote, err error) {
	if a.closed || a.noteWindows.open[w.record.NoteID] != w {
		return
	}
	if !w.opening && !w.edit.placing {
		a.commitNoteSession(w.edit)
		a.settleCanvasNoteCommits()
	}
	a.removeNoteWindow(w)
	err = errors.Join(err, a.clearSavedNoteWindowOpen(w.record.NoteID))
	a.message(err.Error())
	if a.win != nil && (w.edit.placing || !a.win.IsVisible()) {
		a.showQuickNoteNotice(err.Error())
	}
}

func (a *desktop) newFloatingNote(canvas *Editor, node Node, frame NoteWindow) *floatingNote {
	w := &floatingNote{record: frame, color: node.NoteColor, canvasSize: noteWindowSize(node)}
	w.edit = a.newNoteEditSession(canvas, node, noteview.EditorOptions{
		KeepEditing: true,
		OnTab: func(backwards bool) {
			if backwards {
				w.closeButton.Focus()
			} else {
				w.colorButton.Focus()
			}
		},
		OnCommit: func(noteview.CommitReason) {
			if !w.edit.ending && !w.edit.passive && a.placePendingNoteWindow(w) == nil {
				a.commitNoteSession(w.edit)
				a.settleCanvasNoteCommits()
			}
		},
	})
	w.edit.committed = &w.history
	w.color = w.edit.node.NoteColor
	return w
}

func (a *desktop) placeFloatingNote(w *floatingNote, body, title string) bool {
	edit := w.edit
	edit.body, edit.err = body, nil
	if body == "" && title == "" {
		return false
	}
	note := newNote(edit.node.noteIdentity(), NoteContent{Color: edit.node.NoteColor, Title: title, SkinOverride: edit.note.SkinOverride})
	if edit.tools.provisional {
		note = edit.note
	} else if err := a.store.createNoteWithID(note); err != nil {
		edit.err = err
		return false
	}
	edit.note = note
	edit.node.NoteID, edit.placing = note.ID, false
	w.frameDirty = true
	a.saveNoteWindowFrame(w)
	return true
}

func (a *desktop) placePendingNoteWindow(w *floatingNote) error {
	if w.edit.placing {
		if w.edit.body != "" {
			a.noteSessionChanged(w.edit, w.edit.body)
		} else if title := a.noteSessionTitle(w.edit); title != "" {
			a.placeFloatingNote(w, "", title)
		}
		a.invalidateNoteWindow(w.record.NoteID)
		return w.edit.err
	}
	return nil
}

func (w *floatingNote) focus() {
	if w.closing || w.win == nil {
		return
	}
	w.win.Focus()
	w.edit.input.Focus()
	w.win.Invalidate()
}

func (a *desktop) persistNoteWindow(record NoteWindow) error {
	if err := a.store.SaveNoteWindow(record); err != nil {
		return err
	}
	if a.noteWindows.saved == nil {
		a.noteWindows.saved = make(map[string]NoteWindow)
	}
	a.noteWindows.saved[record.NoteID] = record
	return nil
}

func (a *desktop) clearSavedNoteWindowOpen(nodeID string) error {
	record := a.noteWindows.saved[nodeID]
	if !record.Open {
		return nil
	}
	record.Open = false
	return a.persistNoteWindow(record)
}

func (a *desktop) noteWindowFrameChanged(w *floatingNote, frame core.WindowFrame) {
	if a.closed || a.noteWindows.open[w.record.NoteID] != w {
		return
	}
	if w.opening {
		// NSGo starts a new surface with an empty WindowFrame. The first
		// frame confirms attachment, but AppKit can send it before placing
		// the window. Retain the requested geometry until the next report.
		record := w.record
		record.Open = true
		if !w.edit.placing {
			if err := a.persistNoteWindow(record); err != nil {
				a.noteWindowFailed(w, err)
				return
			}
		}
		w.record, w.opening = record, false
		w.stopOpening()
		w.stopOpening = nil
		observeNoteWindowBlur(w.win, func() {
			w.win.Update(func() {
				if a.noteWindows.open[w.record.NoteID] == w && !w.win.IsFocused() {
					w.titleDrag = noteTitleDrag{}
					w.edit.input.Blur()
					a.commitNoteSession(w.edit)
					a.settleCanvasNoteCommits()
				}
			})
		})
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	if w.frameTimer != nil {
		w.frameTimer.Stop()
	}
	w.record.X, w.record.Y = float64(frame.X), float64(frame.Y)
	w.record.Width, w.record.Height = float64(frame.Width), float64(frame.Height)
	w.frameDirty = true
	if w.edit.placing {
		return
	}
	w.frameEpoch++
	epoch := w.frameEpoch
	w.frameTimer = time.AfterFunc(noteWindowFrameDelay, func() {
		a.postNoteDraft(func() {
			if a.noteWindows.open[w.record.NoteID] == w && w.frameEpoch == epoch {
				a.saveNoteWindowFrame(w)
			}
		})
	})
}

func (a *desktop) saveNoteWindowFrame(w *floatingNote) {
	if w.frameTimer != nil {
		w.frameTimer.Stop()
		w.frameTimer = nil
	}
	w.frameEpoch++
	if !w.frameDirty || w.opening || w.edit.placing {
		return
	}
	w.frameError = a.persistNoteWindow(w.record)
	w.frameDirty = w.frameError != nil
	a.invalidateNoteWindow(w.record.NoteID)
}

// CloseNoteWindow commits the floating session and records a deliberate close.
func (a *desktop) CloseNoteWindow(nodeID string) {
	w := a.noteWindows.open[nodeID]
	if w == nil || w.closing || a.closing || w.edit.ending {
		return
	}
	if a.placePendingNoteWindow(w) != nil {
		return
	}
	if w.opening || w.edit.placing {
		a.removeNoteWindow(w)
		return
	}
	w.closing = true
	w.edit.input.SetLocked(true)
	a.afterNoteSessionCommit(w.edit, func(err error) {
		if a.noteWindows.open[nodeID] != w {
			return
		}
		if err == nil {
			w.record.Open, w.frameDirty = false, true
			a.saveNoteWindowFrame(w)
			if w.frameError == nil {
				a.removeNoteWindow(w)
				return
			}
			w.record.Open = true
		}
		w.closing = false
		w.edit.input.SetLocked(w.edit.passive)
		a.invalidateNoteWindow(nodeID)
	})
}

func (a *desktop) removeNoteWindow(w *floatingNote) {
	a.discardUnplacedNote(w.edit)
	delete(a.noteWindows.open, w.record.NoteID)
	if w.stopOpening != nil {
		w.stopOpening()
		w.stopOpening = nil
	}
	if w.frameTimer != nil {
		w.frameTimer.Stop()
	}
	if w.win != nil {
		w.win.Close()
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *desktop) invalidateNoteWindow(nodeID string) {
	if w := a.noteWindows.open[nodeID]; w != nil && w.win != nil {
		w.win.Invalidate()
	}
}

func (a *desktop) syncNoteWindows(canvas *Editor) {
	for _, w := range a.noteWindows.open {
		if w.edit.canvas != canvas || w.edit.placing {
			continue
		}
		e, n := a.noteWindowCard(w.record.NoteID, canvas, w.edit.node.ID)
		w.edit.canvas = e
		w.edit.node.ID = n.ID
		if e != nil {
			a.syncNoteWindowSize(w, n)
		}
	}
}

func (a *desktop) syncFloatingNoteContent(w *floatingNote, note Note) {
	if w.edit.passive {
		a.syncPassiveNote(w.edit, note)
	} else {
		a.syncNoteSessionContent(w.edit, note)
	}
	if w.color != note.Color {
		w.color = note.Color
	}
	a.invalidateNoteWindow(w.record.NoteID)
}

func (a *desktop) syncNoteSessionContent(edit *noteEditSession, note Note) {
	if note.Revision != edit.note.Revision {
		isClean := edit.body == edit.note.Body && !edit.writing && len(edit.commits) == 0
		if isClean && note.Body != edit.note.Body {
			edit.stopTimer()
			edit.body, edit.node.Config.Text = note.Body, note.Body
			edit.input.Reload(note.Body)
			edit.baseline = edit.input.Markdown()
		}
		if isClean {
			edit.note = note
		}
	}
	edit.node.NoteColor = note.Color
}

func (a *desktop) syncNoteWindowSize(w *floatingNote, node Node) {
	canvas := w.edit.canvas
	if canvas.noteResize.handle != nil && canvas.noteResize.id == node.ID {
		return
	}
	if size := noteWindowSize(node); size != w.canvasSize {
		w.canvasSize = size
		w.frameDirty = true
		w.record.Width, w.record.Height = max(noteWindowMinWidth, size.X), max(noteWindowMinHeight, size.Y)
		if w.win != nil {
			frame := noteWindowFrame(w.record)
			frame.Move = false
			w.win.SetFrame(frame)
		}
		a.invalidateNoteWindow(w.record.NoteID)
	}
}

// Find a live card for navigation while allowing the window to outlive it.
func (a *desktop) noteWindowCard(noteID string, preferred *Editor, cardID string) (*Editor, Node) {
	match := func(e *Editor) (Node, bool) {
		if e == nil || e.Project.DeletedAt != "" {
			return Node{}, false
		}
		if n := e.Node(cardID); n != nil && n.isNote() && n.noteIdentity() == noteID && e.visible(*n) {
			return *n, true
		}
		for _, n := range e.Project.Graph.Nodes {
			if n.isNote() && n.noteIdentity() == noteID && e.visible(n) {
				return n, true
			}
		}
		return Node{}, false
	}
	for _, e := range []*Editor{preferred, a.editor} {
		if n, ok := match(e); ok {
			return e, n
		}
	}
	for _, id := range a.order {
		if e := a.editors[id]; e != preferred && e != a.editor {
			if n, ok := match(e); ok {
				return e, n
			}
		}
	}
	n := newNoteNode("", Point{}, "")
	n.ID, n.NoteID = noteID, noteID
	return nil, n
}

func (a *desktop) restoreNoteWindows() {
	records, err := a.store.NoteWindows()
	if err != nil {
		a.message("无法读取桌面便签：" + err.Error())
		return
	}
	for _, record := range records {
		a.restoreNoteWindow(record)
	}
}

func (a *desktop) restoreNoteWindow(record NoteWindow) {
	if a.noteWindows.saved == nil {
		a.noteWindows.saved = make(map[string]NoteWindow)
	}
	a.noteWindows.saved[record.NoteID] = record
	if !record.Open || a.noteWindows.skipRestore {
		return
	}
	if err := a.store.activeNote(record.NoteID); err != nil {
		return
	}
	if err := a.checkNoteWindowCapacity(); err != nil {
		a.message(err.Error())
		return
	}
	e, n := a.noteWindowCard(record.NoteID, nil, "")
	if err := a.openNoteWindow(e, n, false); err != nil {
		a.message(errors.Join(err, a.clearSavedNoteWindowOpen(record.NoteID)).Error())
	}
}

func (a *desktop) lockNoteWindows(locked bool) error {
	var firstErr error
	for _, w := range a.noteWindows.open {
		w.edit.input.SetLocked(locked || w.closing || w.edit.passive)
		if locked {
			if err := a.placePendingNoteWindow(w); err == nil {
				a.commitNoteSession(w.edit)
			} else if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (a *desktop) flushNoteWindowFrames() error {
	var firstErr error
	for _, w := range a.noteWindows.open {
		a.saveNoteWindowFrame(w)
		if firstErr == nil {
			firstErr = w.frameError
		}
	}
	return firstErr
}

func (a *desktop) noteWindowReceipt() map[string]any {
	count := 0
	for id := range a.noteWindows.open {
		if a.IsNoteWindowOpen(id) {
			count++
		}
	}
	rss := noteWindowResidentBytes()
	baseline := a.noteWindows.baselineRSS
	receipt := map[string]any{"open": count, "residentBytes": rss}
	if rss != 0 && baseline != 0 {
		receipt["baselineResidentBytes"] = baseline
		receipt["residentDeltaBytes"] = int64(rss) - int64(baseline)
	}
	return receipt
}

func paintNoteWindowPin(p *ui.Painter, n Node, rect, viewport ui.Rect) {
	if min(rect.W, rect.H) < 20 {
		return
	}
	bg, style := canvasNoteStyle(p.Theme(), n.NoteColor)
	badge := ui.Rect{X: rect.X + rect.W - 16, Y: rect.Y + 1, W: 15, H: 12}
	if badge.X < viewport.X+viewport.W && badge.Y < viewport.Y+viewport.H &&
		badge.X+badge.W > viewport.X && badge.Y+badge.H > viewport.Y {
		p.Fill(badge, bg, 2)
		p.Icon(noteDesktopGlyph, ui.Rect{X: badge.X + 2, Y: badge.Y, W: 11, H: 11}, style.Colors.Text)
	}
}

func (w *floatingNote) characterCount() int {
	if w.countedBody != w.edit.body {
		w.countedBody = w.edit.body
		w.characters = utf8.RuneCountInString(notedoc.Parse(w.countedBody).PlainText())
	}
	return w.characters
}
