package main

import (
	"errors"
	"slices"
	"time"

	"canvepp/native/internal/noteview"
	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	maxNoteWindows       = 12
	noteWindowMinWidth   = 220
	noteWindowMinHeight  = 160
	noteWindowFrameDelay = 350 * time.Millisecond
	noteWindowRestoreKey = "restore_note_windows"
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
	record                   NoteWindow
	color                    string
	canvasSize               Point
	frameTimer               *time.Timer
	frameEpoch               uint64
	frameDirty               bool
	frameError               error
	closing                  bool
	resizeAt                 *Point
	colorButton, closeButton ui.Handle
}

func (a *desktop) IsNoteWindowOpen(nodeID string) bool {
	return a.noteWindows.open[nodeID] != nil
}

// OpenNoteWindow pins an existing note from its owning canvas. Call on the UI thread.
func (a *desktop) OpenNoteWindow(canvas *Editor, nodeID string) error {
	if a.closing || a.closed {
		return errNoteWindowBusy
	}
	if w := a.noteWindows.open[nodeID]; w != nil {
		w.focus()
		return nil
	}
	if err := a.canOpenNoteWindow(canvas); err != nil {
		return err
	}
	n := canvas.Node(nodeID)
	if n == nil || !n.isNote() {
		return errNoteMissing
	}
	if edit := a.notes.active; edit != nil && edit.canvas == canvas && edit.node.ID == nodeID {
		a.commitCanvasNote()
	}
	for _, edit := range a.notes.pending {
		if edit.canvas == canvas && edit.node.ID == nodeID {
			a.afterNoteSessionCommit(edit, func(err error) {
				if err == nil {
					err = a.OpenNoteWindow(canvas, nodeID)
				}
				if err != nil {
					a.message(err.Error())
				}
			})
			return nil
		}
	}
	return a.openNoteWindow(canvas, *n, true)
}

// NewNoteWindow creates an empty note at a world coordinate on canvas and
// focuses its floating editor. Call on the UI thread.
func (a *desktop) NewNoteWindow(canvas *Editor, at Point) (string, error) {
	if err := a.canOpenNoteWindow(canvas); err != nil {
		return "", err
	}
	if len(canvas.Project.Graph.Nodes) >= canvasNodeLimit {
		return "", errNoteCanvasFull
	}
	node := newNoteNode(canvas.Project.ID, at, a.notes.color)
	// Open the window before inserting the node so a failure leaves the
	// canvas untouched. The window cannot receive input until we return.
	if err := a.openNoteWindow(canvas, node, true); err != nil {
		return "", err
	}
	if err := canvas.addNamed([]Node{node}, nil, "新建", false); err != nil {
		a.removeNoteWindow(a.noteWindows.open[node.ID])
		_ = a.store.deleteNoteWindow(node.ID)
		delete(a.noteWindows.saved, node.ID)
		return "", err
	}
	w := a.noteWindows.open[node.ID]
	w.edit.newRevision, w.edit.newNote = canvas.Project.Revision, true
	return node.ID, nil
}

func (a *desktop) canOpenNoteWindow(canvas *Editor) error {
	if a.closing || a.closed {
		return errNoteWindowBusy
	}
	if canvas == nil || a.editors[canvas.Project.ID] != canvas || canvas.Project.DeletedAt != "" {
		return errNoteMissing
	}
	if len(a.noteWindows.open) >= maxNoteWindows {
		return errNoteWindowLimit
	}
	if nsdesk.ApplicationScope() == nil {
		return errNoteWindowOpen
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
	frame, saved := a.noteWindows.saved[node.ID]
	size := noteWindowSize(node)
	if !saved {
		workspace := a.win.Frame()
		offset := float64(48 + 24*len(a.noteWindows.open))
		frame = NoteWindow{NodeID: node.ID, Pinned: true,
			X: float64(workspace.X) + offset, Y: float64(workspace.Y) + offset,
			Width: max(noteWindowMinWidth, size.X), Height: max(noteWindowMinHeight, size.Y)}
	}
	frame.Open = true
	if a.motionTrace != nil && len(a.noteWindows.open) == 0 {
		a.noteWindows.baselineRSS = noteWindowResidentBytes()
	}
	w := a.newFloatingNote(canvas, node, frame)
	w.win = nsdesk.NewWindow(nsdesk.WindowOptions{
		Title: "Canvepp 便签 · " + node.ID, Frame: noteWindowFrame(frame),
		MinWidth: noteWindowMinWidth, MinHeight: noteWindowMinHeight,
		Frameless: true, Hidden: true, NoShadow: true, SkipTaskbar: true,
		AlwaysOnTop: frame.Pinned, AllWorkspaces: frame.Pinned,
		DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(func(c *ui.Context) { a.noteWindowView(c, w) }),
	})
	if w.win.IsDestroyed() {
		return errNoteWindowOpen
	}
	if err := a.persistNoteWindow(frame); err != nil {
		w.win.Close()
		return err
	}
	if a.noteWindows.open == nil {
		a.noteWindows.open = make(map[string]*floatingNote)
	}
	a.noteWindows.open[node.ID] = w
	w.win.OnFrameChanged(func(frame core.WindowFrame) { a.noteWindowFrameChanged(w, frame) })
	w.win.OnClose(func(event *nsdesk.CloseEvent) {
		if a.IsNoteWindowOpen(node.ID) {
			event.PreventDefault()
			a.CloseNoteWindow(node.ID)
		}
	})
	w.win.Show()
	w.win.Update(func() {
		observeNoteWindowBlur(w.win, func() {
			w.win.Update(func() {
				if a.noteWindows.open[node.ID] == w && !w.win.IsFocused() {
					w.edit.input.Blur()
					a.commitNoteSession(w.edit)
					a.settleCanvasNoteCommits()
				}
			})
		})
	})
	if focus {
		w.focus()
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	return nil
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
			a.commitNoteSession(w.edit)
			a.settleCanvasNoteCommits()
		},
	})
	return w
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
	a.noteWindows.saved[record.NodeID] = record
	return nil
}

func (s *Store) deleteNoteWindow(nodeID string) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	_, err := s.DB.Exec("DELETE FROM note_windows WHERE node_id=?", nodeID)
	return err
}

func (a *desktop) noteWindowFrameChanged(w *floatingNote, frame core.WindowFrame) {
	if w.frameTimer != nil {
		w.frameTimer.Stop()
	}
	if a.closed || a.noteWindows.open[w.record.NodeID] != w {
		return
	}
	w.record.X, w.record.Y = float64(frame.X), float64(frame.Y)
	w.record.Width, w.record.Height = float64(frame.Width), float64(frame.Height)
	w.frameDirty = true
	w.frameEpoch++
	epoch := w.frameEpoch
	w.frameTimer = time.AfterFunc(noteWindowFrameDelay, func() {
		a.postNoteDraft(func() {
			if a.noteWindows.open[w.record.NodeID] == w && w.frameEpoch == epoch {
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
	if !w.frameDirty {
		return
	}
	w.frameError = a.persistNoteWindow(w.record)
	w.frameDirty = w.frameError != nil
	a.invalidateNoteWindow(w.record.NodeID)
}

// CloseNoteWindow commits the floating session and records a deliberate close.
func (a *desktop) CloseNoteWindow(nodeID string) {
	w := a.noteWindows.open[nodeID]
	if w == nil || w.closing || a.closing {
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
		w.edit.input.SetLocked(false)
		a.invalidateNoteWindow(nodeID)
	})
}

func (a *desktop) removeNoteWindow(w *floatingNote) {
	delete(a.noteWindows.open, w.record.NodeID)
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
	for id, w := range a.noteWindows.open {
		if w.edit.canvas != canvas {
			continue
		}
		node := canvas.Node(id)
		if node == nil || !node.isNote() || canvas.Project.DeletedAt != "" {
			a.discardCanvasNote(w.edit)
			w.record.Open, w.frameDirty = false, true
			a.saveNoteWindowFrame(w)
			if w.frameError != nil && !errors.Is(w.frameError, errNoteMissing) {
				a.message(w.frameError.Error())
			}
			a.removeNoteWindow(w)
			continue
		}
		a.syncNoteWindow(w, *node)
	}
}

func (a *desktop) syncNoteWindow(w *floatingNote, node Node) {
	edit := w.edit
	if node.Config.Text != edit.node.Config.Text {
		edit.stopTimer()
		edit.node.Config.Text, edit.body = node.Config.Text, node.Config.Text
		edit.ready, edit.err, edit.commits = false, nil, nil
		edit.resetDraft = edit.writing || edit.draft.UpdatedAt != ""
		if edit.resetDraft {
			a.clearNoteSessionDraft(edit)
		}
		edit.input.Reload(edit.body)
		edit.baseline = edit.input.Markdown()
		a.invalidateNoteWindow(node.ID)
	}
	if node.NoteColor != w.color {
		w.color = node.NoteColor
		a.invalidateNoteWindow(node.ID)
	}
	if edit.canvas.noteResize.handle != nil && edit.canvas.noteResize.id == node.ID {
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
	}
}

func (a *desktop) restoreNoteWindows() {
	records, err := a.store.NoteWindows()
	if err != nil {
		a.message("无法读取桌面便签：" + err.Error())
		return
	}
	for _, record := range records {
		canvas := a.noteWindowCanvas(record.NodeID)
		if canvas == nil {
			if err := a.store.deleteNoteWindow(record.NodeID); err != nil {
				a.message(err.Error())
			}
			continue
		}
		a.restoreNoteWindow(canvas, record)
	}
}

func (a *desktop) noteWindowCanvas(nodeID string) *Editor {
	for _, e := range a.editors {
		if n := e.Node(nodeID); n != nil && n.isNote() ||
			slices.ContainsFunc(e.Trash, func(item Trash) bool { return item.Node.ID == nodeID && item.Node.isNote() }) {
			return e
		}
	}
	return nil
}

func (a *desktop) restoreNoteWindow(canvas *Editor, record NoteWindow) {
	if a.noteWindows.saved == nil {
		a.noteWindows.saved = make(map[string]NoteWindow)
	}
	a.noteWindows.saved[record.NodeID] = record
	if !record.Open {
		return
	}
	node := canvas.Node(record.NodeID)
	if node == nil || canvas.Project.DeletedAt != "" {
		record.Open = false
		if err := a.persistNoteWindow(record); err != nil {
			a.message(err.Error())
		}
		return
	}
	if a.noteWindows.skipRestore {
		return
	}
	if err := a.canOpenNoteWindow(canvas); err != nil {
		a.message(err.Error())
		return
	}
	if err := a.openNoteWindow(canvas, *node, false); err != nil {
		a.message(err.Error())
	}
}

func (a *desktop) lockNoteWindows(locked bool) {
	for _, w := range a.noteWindows.open {
		w.edit.input.SetLocked(locked || w.closing)
		if locked {
			a.commitNoteSession(w.edit)
		}
	}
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
	count := len(a.noteWindows.open)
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
		p.Icon(noteWindowPinGlyph, ui.Rect{X: badge.X + 2, Y: badge.Y, W: 11, H: 11}, style.Colors.Text)
	}
}
