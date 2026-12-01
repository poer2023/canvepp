package main

import (
	"slices"
	"strings"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	canvasNoteDraftDelay = 500 * time.Millisecond
	noteAutosaveDelay    = 800 * time.Millisecond
	canvasNoteColorKey   = "last_note_color"
)

type canvasNoteEditing struct {
	active         *noteEditSession
	library        *noteEditSession
	libraryHistory noteHistory
	pending        []*noteEditSession
	idle           []func(error)

	color      string
	theme      *ui.Theme
	measure    noteview.MeasureFunc
	pixelRatio float32
	pointer    bool
	post       func(func())

	skinTiles    noteSkinTiles
	toolbarFocus string
	highlight    notedoc.Highlight
	images       *noteImages
	fileHover    noteFileHover
	scope        *core.Scope
}

type noteEditSession struct {
	tools           noteEditorTools
	note            Note
	committed       *noteHistory
	canvas          *Editor
	node            Node
	body            string
	baseline        string
	input           *noteview.Editor
	draft           NoteDraft
	timer           *time.Timer
	autosave        *time.Timer
	passive, ending bool
	historyDelta    *NoteDelta
	generation      uint64
	newRevision     int
	newNote         bool
	placing         bool
	positioned      bool
	writing         bool
	ready           bool
	discarded       bool
	err             error
	history         []bool
	historyError    error
	commits         []noteCommit
	wait            []func(error)
	resetDraft      bool
}

func (a *desktop) postNoteDraft(fn func()) {
	if a.notes.post != nil {
		a.notes.post(fn)
		return
	}
	a.publish(fn)
}

func (a *desktop) noteInsertionPoint(usePointer bool) Point {
	point := Point{a.canvasW / 2, a.canvasH / 2}
	if usePointer && a.notes.pointer && a.pointer.X >= 0 && a.pointer.X < a.canvasW &&
		a.pointer.Y >= 0 && a.pointer.Y < a.canvasH {
		point = a.pointer
	}
	return a.editor.World(point)
}

func (a *desktop) insertCanvasNote(at Point) {
	if len(a.editor.Project.Graph.Nodes) >= canvasNodeLimit {
		a.message(errNoteCanvasFull.Error())
		return
	}
	a.beginCanvasNote(newNoteNode(a.editor.Project.ID, at, a.notes.color), true, nil)
}

func (a *desktop) beginCanvasNote(node Node, placing bool, point *Point) {
	if a.closing || a.editor.Project.DeletedAt != "" ||
		a.notes.active != nil && a.notes.active.node.noteIdentity() == node.noteIdentity() {
		return
	}
	canvas := a.editor
	a.claimNoteEdit(node.noteIdentity(), nil, func(err error) {
		if err == nil && a.editor == canvas && !a.closing {
			a.mountCanvasNote(node, placing, point)
		} else if err != nil {
			a.message(err.Error())
		}
	})
}

func (a *desktop) mountCanvasNote(node Node, placing bool, point *Point) {
	var edit *noteEditSession
	for _, pending := range a.notes.pending {
		if pending.node.noteIdentity() != node.noteIdentity() || pending.discarded {
			continue
		}
		if pending.err == nil {
			return
		}
		if pending.canvas != a.editor || pending.node.ID != node.ID {
			a.message("这张便签的编辑尚未保存")
			return
		}
		edit = pending
		a.removePendingNoteEdit(edit)
		edit.ready, edit.err, edit.commits = false, nil, nil
		break
	}
	a.commitCanvasText()
	a.commitCanvasNote()
	a.textPlacing = false
	a.hover, a.draftKey, a.space = "", "", false
	if placing {
		a.editor.selectNodes(false)
	} else {
		a.editor.selectNodes(false, node.ID)
	}
	if edit == nil {
		node = a.editor.resolvedNote(node)
		if !placing && !a.editor.visible(node) {
			return
		}
		options := noteview.EditorOptions{
			InitialSelection: noteview.SelectStart,
			OnTab:            func(bool) { edit.tools.first.Focus() },
			OnCommit: func(reason noteview.CommitReason) {
				if a.notes.active == edit && !edit.ending {
					a.commitCanvasNote()
					if reason != noteview.CommitBlur {
						a.canvas.Focus()
					}
				}
			},
		}
		if point != nil {
			options.InitialPoint = &ui.Point{
				X: float32(point.X-node.Position.X) - canvasNotePadding,
				Y: float32(point.Y-node.Position.Y) - canvasNotePadding,
			}
		}
		edit = a.newNoteEditSession(a.editor, node, options)
		edit.placing, edit.newNote = placing, placing
	}
	a.notes.active = edit
	if edit.newRevision != 0 {
		// Reopening an edit after its first canvas save failed must restart
		// that save, even if the user immediately closes the editor again.
		a.saves.Put(edit.canvas)
	}
	edit.input.Focus()
}

func (a *desktop) openSelectedCanvasNote() bool {
	e := a.editor
	if len(e.Selection) == 1 {
		for id := range e.Selection {
			if node := e.Node(id); node != nil && node.isNote() && e.visible(*node) {
				a.beginCanvasNote(*node, false, nil)
				return true
			}
		}
	}
	return false
}

func (a *desktop) newNoteEditSession(canvas *Editor, node Node, options noteview.EditorOptions) *noteEditSession {
	if canvas != nil {
		node = canvas.resolvedNote(node)
	}
	edit := &noteEditSession{canvas: canvas, node: node, body: node.Config.Text}
	if a.store != nil && node.NoteID != "" {
		edit.note, _ = a.store.Note(node.NoteID)
		if edit.note.ID != "" {
			edit.node.Config.Text, edit.node.NoteColor = edit.note.Body, edit.note.Color
			edit.body = edit.note.Body
		}
	}
	options.Markdown = edit.body
	onChange := options.OnChange
	options.OnChange = func(body string) {
		a.noteSessionChanged(edit, body)
		if onChange != nil {
			onChange(body)
		}
	}
	a.configureNoteTools(edit, &options)
	edit.input = noteview.NewEditor(options)
	edit.baseline = edit.input.Markdown()
	return edit
}

func (a *desktop) noteSessionChanged(edit *noteEditSession, body string) {
	if edit.discarded || edit.passive || edit.ending {
		return
	}
	if a.notes.active != edit && a.notes.library != edit {
		w := a.noteWindows.open[edit.node.noteIdentity()]
		if w == nil || w.edit != edit {
			return
		}
		if edit.placing && !a.placeFloatingNote(w, body, "") {
			return
		}
	}
	if edit.placing {
		if body == "" {
			return
		}
		var contents map[string]NoteContent
		if edit.note.ID == "" && edit.note.SkinOverride != "" {
			contents = map[string]NoteContent{edit.node.ID: {Color: edit.node.NoteColor, SkinOverride: edit.note.SkinOverride}}
		}
		if err := edit.canvas.addNoteCards([]Node{edit.node}, nil, "新建", true, contents); err != nil {
			a.message(err.Error())
			return
		}
		edit.placing = false
		edit.node.NoteID = edit.canvas.Node(edit.node.ID).NoteID
		edit.note, _ = a.store.Note(edit.node.NoteID)
		edit.newRevision = edit.canvas.Project.Revision
	}
	if body == edit.baseline {
		body = edit.node.Config.Text
	}
	edit.body, edit.ready, edit.historyError = body, false, nil
	edit.stopDraftTimer()
	a.scheduleNoteAutosave(edit)
	a.refreshNotePreview(edit)
	generation := edit.generation
	edit.timer = time.AfterFunc(canvasNoteDraftDelay, func() {
		a.postNoteDraft(func() {
			if edit.generation == generation && edit.err == nil {
				edit.timer = nil
				edit.ready = true
				a.writeCanvasNoteDraft(edit)
			}
		})
	})
}

func (a *desktop) scheduleNoteAutosave(edit *noteEditSession) {
	if edit.autosave != nil {
		edit.autosave.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(noteAutosaveDelay, func() {
		a.postNoteDraft(func() {
			if edit.autosave != timer {
				return
			}
			edit.autosave = nil
			if w := a.noteWindows.open[edit.node.noteIdentity()]; w != nil && w.edit == edit && edit.placing {
				if title := a.noteSessionTitle(edit); title != "" {
					a.placeFloatingNote(w, "", title)
				}
			}
			a.queueNoteSessionCommit(edit, false)
			if edit.err != nil && slices.Contains(a.notes.pending, edit) {
				a.retryCanvasNoteCommit(edit)
			}
			a.settleCanvasNoteCommits()
			a.refreshNotePreview(edit)
		})
	})
	edit.autosave = timer
}

func (edit *noteEditSession) stopTimer() {
	if edit.autosave != nil {
		edit.autosave.Stop()
		edit.autosave = nil
	}
	edit.stopDraftTimer()
}

func (edit *noteEditSession) stopDraftTimer() {
	edit.generation++
	if edit.timer != nil {
		edit.timer.Stop()
		edit.timer = nil
	}
}

func (a *desktop) commitCanvasNote() {
	if edit := a.notes.active; edit != nil {
		a.notes.active = nil
		a.commitNoteSession(edit)
		a.discardUnplacedNote(edit)
		a.settleCanvasNoteCommits()
	}
}

type noteCommit struct {
	body, title string
	boundary    bool
}

func (a *desktop) noteSessionTitle(edit *noteEditSession) string {
	if edit.tools.title != nil {
		return strings.TrimSpace(*edit.tools.title)
	}
	if l := &a.notesLibrary; a.notes.library == edit && l.titleID == edit.note.ID {
		return strings.TrimSpace(l.title)
	}
	return edit.note.Title
}

// All hosts take a snapshot immediately. Input after a commit shortcut can
// begin a fresh draft while the previous snapshot is still writing.
func (a *desktop) commitNoteSession(edit *noteEditSession) {
	a.queueNoteSessionCommit(edit, true)
}

func (a *desktop) queueNoteSessionCommit(edit *noteEditSession, boundary bool) {
	edit.stopTimer()
	if edit.placing || edit.discarded || edit.passive {
		return
	}
	snapshot := noteCommit{body: edit.body, title: a.noteSessionTitle(edit), boundary: boundary}
	if len(edit.commits) != 0 {
		last := &edit.commits[len(edit.commits)-1]
		if last.body == snapshot.body && last.title == snapshot.title {
			last.boundary = last.boundary || boundary
		} else {
			edit.commits = append(edit.commits, snapshot)
		}
		return
	}
	if snapshot.body == edit.node.Config.Text && snapshot.title == edit.note.Title &&
		edit.draft.UpdatedAt == "" && !edit.writing && !edit.resetDraft {
		if boundary {
			edit.endHistoryGroup()
		}
		return
	}
	edit.commits = append(edit.commits, snapshot)
	if !slices.Contains(a.notes.pending, edit) {
		a.notes.pending = append(a.notes.pending, edit)
	}
}

func (edit *noteEditSession) endHistoryGroup() {
	edit.historyDelta = nil
	if h := edit.committed; h != nil && h.group == edit {
		h.group = nil
	}
}

func (edit *noteEditSession) saving() bool {
	return !edit.passive && (edit.autosave != nil || edit.writing || len(edit.commits) != 0 && edit.err == nil)
}

func (a *desktop) afterNoteSessionCommit(edit *noteEditSession, done func(error)) {
	a.commitNoteSession(edit)
	if !slices.Contains(a.notes.pending, edit) {
		done(nil)
		return
	}
	edit.wait = append(edit.wait, done)
	if edit.err != nil {
		a.retryCanvasNoteCommit(edit)
	}
	a.settleCanvasNoteCommits()
}

func (a *desktop) canvasNoteAnchorSaved(id string, revision int, err error) {
	update := func(edit *noteEditSession) {
		if edit == nil || edit.discarded || edit.canvas == nil || edit.canvas.Project.ID != id ||
			edit.newRevision == 0 || edit.newRevision > revision {
			return
		}
		edit.err = err
		if err == nil {
			edit.newRevision = 0
			a.writeCanvasNoteDraft(edit)
		}
	}
	update(a.notes.active)
	for _, w := range a.noteWindows.open {
		update(w.edit)
		if w.edit.canvas != nil && w.edit.canvas.Project.ID == id {
			a.invalidateNoteWindow(w.record.NoteID)
		}
	}
	for _, edit := range a.notes.pending {
		update(edit)
	}
	a.settleCanvasNoteCommits()
}

// Only one draft operation per session may be in flight. Ended edits take
// priority over a newer debounced draft, which stays ready for the next write.
func (a *desktop) writeCanvasNoteDraft(edit *noteEditSession) {
	if edit.writing || edit.newRevision != 0 || edit.discarded {
		return
	}
	if edit.resetDraft {
		a.clearNoteSessionDraft(edit)
		return
	}
	body := edit.body
	if len(edit.commits) > 0 {
		body = edit.commits[0].body
	} else if !edit.ready {
		return
	}
	if edit.body == body {
		edit.ready = false
	}
	if body == edit.draft.Body && edit.draft.UpdatedAt != "" {
		return
	}
	edit.writing, edit.err = true, nil
	store, id := a.store, edit.node.noteIdentity()
	color := ""
	if edit.newNote {
		color = edit.node.NoteColor
	}
	go func() {
		draft, err := store.SaveNoteDraft(id, body)
		var colorErr error
		if err == nil && color != "" {
			_, colorErr = store.DB.Exec("INSERT OR IGNORE INTO native_meta VALUES(?,?)", canvasNoteColorKey, color)
		}
		a.postNoteDraft(func() {
			edit.writing = false
			if err == nil {
				edit.draft = draft
				edit.newNote = colorErr != nil
			}
			if colorErr != nil {
				a.message("便签颜色偏好未保存：" + colorErr.Error())
			}
			if edit.discarded || edit.resetDraft {
				a.clearNoteSessionDraft(edit)
			} else {
				edit.err = err
				if err != nil {
					a.message("便签草稿未保存：" + err.Error())
				} else if len(edit.commits) == 0 {
					a.writeCanvasNoteDraft(edit)
				}
			}
			a.settleCanvasNoteCommits()
			a.refreshNotePreview(edit)
		})
	}()
}

func (a *desktop) removePendingNoteEdit(edit *noteEditSession) {
	if i := slices.Index(a.notes.pending, edit); i != -1 {
		a.notes.pending = slices.Delete(a.notes.pending, i, i+1)
	}
}

func (a *desktop) settleCanvasNoteCommits() {
	var firstErr error
	for i := 0; i < len(a.notes.pending); {
		edit := a.notes.pending[i]
		if edit.err != nil {
			if firstErr == nil {
				firstErr = edit.err
			}
			a.finishNoteSessionWait(edit, edit.err)
			i++
			continue
		}
		if edit.writing || edit.newRevision != 0 {
			// Apply commands in the order the editing sessions ended.
			return
		}
		if !edit.discarded && len(edit.commits) > 0 {
			if edit.draft.UpdatedAt == "" || edit.draft.Body != edit.commits[0].body || edit.resetDraft {
				a.writeCanvasNoteDraft(edit)
				if edit.writing {
					return
				}
				continue
			}
			next, err := a.commitNoteDraft(edit)
			if err != nil {
				edit.err = err
				a.message("便签未保存：" + err.Error())
				continue
			}
			edit.note = next
			if l := &a.notesLibrary; a.notes.library == edit && l.titleID == next.ID {
				l.savedTitle = next.Title
			}
			edit.node.Config.Text, edit.node.NoteColor = next.Body, next.Color
			edit.baseline = notedoc.Parse(next.Body).Markdown()
			edit.input.MarkCommitted(edit.baseline)
			if edit.body == edit.draft.Body {
				edit.ready = false
			}
			edit.draft = NoteDraft{}
			if edit.commits[0].boundary {
				edit.endHistoryGroup()
			}
			edit.commits = edit.commits[1:]
			a.refreshGlobalNote(next.ID)
			if len(edit.commits) > 0 {
				continue
			}
		}
		a.removePendingNoteEdit(edit)
		if a.notes.library == edit {
			a.notesLibrary.saveErr = nil
		}
		for _, redo := range edit.history {
			if edit.committed != nil {
				a.replaySessionHistory(edit, redo)
			} else {
				a.applyCanvasHistory(edit.canvas, redo)
			}
		}
		edit.history = nil
		a.writeCanvasNoteDraft(edit)
		a.finishNoteSessionWait(edit, nil)
	}
	idle := a.notes.idle
	a.notes.idle = nil
	for _, done := range idle {
		done(firstErr)
	}
}

func (a *desktop) finishNoteSessionWait(edit *noteEditSession, err error) {
	wait := edit.wait
	edit.wait = nil
	for _, done := range wait {
		done(err)
	}
}

func (a *desktop) clearNoteSessionDraft(edit *noteEditSession) {
	draft := edit.draft
	if edit.writing {
		return
	}
	if draft.UpdatedAt == "" {
		edit.resetDraft = false
		return
	}
	edit.writing = true
	store := a.store
	go func() {
		err := store.DeleteNoteDraft(draft)
		a.postNoteDraft(func() {
			edit.writing, edit.err = false, err
			if err != nil {
				a.message("便签草稿未清除：" + err.Error())
			} else {
				edit.draft, edit.resetDraft = NoteDraft{}, false
				a.writeCanvasNoteDraft(edit)
			}
			a.settleCanvasNoteCommits()
			a.refreshNotePreview(edit)
		})
	}()
}

func (a *desktop) discardCanvasNote(edit *noteEditSession) {
	edit.stopTimer()
	edit.discarded, edit.ready, edit.err, edit.newRevision = true, false, nil, 0
	edit.history, edit.commits = nil, nil
	if a.notes.active == edit {
		a.notes.active = nil
	}
	if (edit.writing || edit.draft.UpdatedAt != "") && !slices.Contains(a.notes.pending, edit) {
		a.notes.pending = append(a.notes.pending, edit)
	}
	a.clearNoteSessionDraft(edit)
}

func (a *desktop) discardMissingCanvasNotes(e *Editor) {
	discardMissing := func(edit *noteEditSession) {
		if edit == nil || edit.canvas != e || edit.discarded {
			return
		}
		node := e.Node(edit.node.ID)
		if e.Project.DeletedAt != "" || !edit.placing && (node == nil || !node.isNote() || !e.visible(*node)) {
			a.discardCanvasNote(edit)
		}
	}
	discardMissing(a.notes.active)
	for _, edit := range a.notes.pending {
		discardMissing(edit)
	}
}

func (a *desktop) retryCanvasNoteCommit(edit *noteEditSession) {
	edit.err = nil
	switch {
	case edit.discarded:
		a.clearNoteSessionDraft(edit)
	case edit.newRevision != 0:
		a.saves.Put(edit.canvas)
	default:
		edit.ready = true
		a.writeCanvasNoteDraft(edit)
	}
}

func (a *desktop) afterCanvasNoteCommits(done func(error)) {
	a.commitCanvasNote()
	if a.notes.library != nil {
		a.commitNoteSession(a.notes.library)
	}
	a.notes.idle = append(a.notes.idle, done)
	for _, edit := range a.notes.pending {
		if edit.err != nil {
			a.retryCanvasNoteCommit(edit)
		}
	}
	a.settleCanvasNoteCommits()
}

func (a *desktop) canvasNoteSaveError(c *ui.Context, e *Editor) {
	for _, edit := range a.notes.pending {
		if edit.canvas != e || edit.err == nil || edit.newRevision != 0 {
			continue
		}
		top := float32(56)
		if e.saveError != "" {
			top += 56
		}
		toolSurface(c, ui.Row(c.Key("note-save-error")).Role(ui.RoleStatus).Label("便签未保存").
			Absolute().Bottom(top).Left(14).MaxWidth(float32(a.canvasW)-28).
			Padding(6, 10).Gap(8).AlignItems(ui.Center), 6).Children(func() {
			uiIcon(c, "warning", 16).TextColor(c.Theme().Danger)
			ui.Column(c).MaxWidth(366).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, "便签未保存").FontSize(12).TextColor(c.Theme().Danger)
				flatTip(c, ui.Text(c, edit.err.Error()).MaxLines(2).FontSize(11).TextColor(c.Theme().TextMuted), edit.err.Error())
			})
			iconButton(c, "refresh", "重试保存便签", func() {
				a.retryCanvasNoteCommit(edit)
				a.settleCanvasNoteCommits()
			})
		})
		return
	}
}

func (a *desktop) canvasHistory(e *Editor, redo bool) {
	a.commitCanvasNote()
	for _, w := range a.noteWindows.open {
		if w.edit.canvas == e && w.edit.committed == nil {
			a.commitNoteSession(w.edit)
		}
	}
	a.settleCanvasNoteCommits()
	for i := len(a.notes.pending) - 1; i >= 0; i-- {
		edit := a.notes.pending[i]
		if edit.canvas == e && edit.committed == nil && !edit.discarded && edit.err == nil {
			edit.history = append(edit.history, redo)
			return
		}
	}
	stack := e.undo
	if redo {
		stack = e.redo
	}
	if len(stack) != 0 {
		if d := stack[len(stack)-1].Note; d != nil {
			var other *noteEditSession
			if w := a.noteWindows.open[d.NoteID]; w != nil {
				other = w.edit
			}
			if a.notes.library != nil && a.notes.library.note.ID == d.NoteID {
				other = a.notes.library
			}
			if other != nil {
				a.afterNoteSessionCommit(other, func(err error) {
					if err == nil {
						a.applyCanvasHistory(e, redo)
					}
				})
				return
			}
		}
	}
	a.applyCanvasHistory(e, redo)
}

func (a *desktop) applyCanvasHistory(e *Editor, redo bool) {
	if redo {
		e.Redo()
	} else {
		e.Undo()
	}
	a.discardMissingCanvasNotes(e)
	a.draftKey = ""
}

func (a *desktop) positionCanvasNoteEditor() {
	edit := a.notes.active
	if edit == nil || edit.canvas != a.editor || edit.positioned {
		return
	}
	edit.positioned = true
	q := nodeRect(edit.node, edit.canvas.Assets)
	v := &edit.canvas.View
	_, style := canvasNoteStyle(a.notes.theme, edit.node.NoteColor)
	if float64(style.Body.Size*a.notes.pixelRatio)*v.Zoom < 8 {
		*v = Viewport{X: (a.canvasW-q.W)/2 - q.X, Y: (a.canvasH-q.H)/2 - q.Y, Zoom: 1}
		return
	}
	x, y := q.X*v.Zoom+v.X, q.Y*v.Zoom+v.Y
	maxX := max(0, a.canvasW-q.W*v.Zoom)
	maxY := max(0, a.canvasH-canvasToolsInset-36-q.H*v.Zoom)
	v.X += min(max(0, x), maxX) - x
	v.Y += min(max(0, y), maxY) - y
}

func (a *desktop) canvasNoteEditor(c *ui.Context) {
	edit := a.notes.active
	if edit == nil || edit.canvas != a.editor {
		return
	}
	n := edit.node
	if current := edit.canvas.Node(n.ID); current != nil {
		n = edit.canvas.resolvedNote(*current)
	}
	q, v := nodeRect(n, edit.canvas.Assets), edit.canvas.View
	z := float32(v.Zoom)
	_, style := canvasNoteStyle(c.Theme(), n.NoteColor)
	style.Scale = z
	x := float32(v.X) + float32(q.X)*z + canvasNotePadding*z
	y := float32(v.Y) + float32(q.Y)*z + canvasNotePadding*z
	area := ui.Rect{X: x, Y: y, W: (float32(q.W) - 2*canvasNotePadding) * z, H: (float32(q.H) - 2*canvasNotePadding) * z}
	viewportW, viewportH := float32(a.canvasW), float32(a.canvasH)
	ui.Box(c.Key(edit)).Absolute().Fill().PassThrough().Children(func() {
		a.NoteEditor(c.Key("body"), edit, area.W, area.H, style).Absolute().Left(x).Top(y)
		bar, w := a.noteToolbar(c, edit, viewportW-16, func(color string) { a.setEditingCanvasNoteColor(edit, color) }, noteToolSurface{})
		// Use the same above, then below positioning as nodeToolbar.
		at := canvasNoteToolsRect(area, canvasNotePadding*z, w, viewportW, viewportH)
		bar.Absolute().Left(at.X).Top(at.Y)
		a.NoteEditorOverlays(c, edit, viewportW, viewportH, area)
	})
}

func canvasNoteToolsRect(body ui.Rect, padding, width, viewportW, viewportH float32) ui.Rect {
	x := body.X + body.W/2 - width/2
	y := body.Y - padding - noteToolHeight - 8
	if y < 8 && body.Y+body.H+padding+8+noteToolHeight <= viewportH-8 {
		y = body.Y + body.H + padding + 8
	}
	return ui.Rect{X: max(8, min(viewportW-width-8, x)), Y: max(8, min(viewportH-noteToolHeight-8, y)), W: width, H: noteToolHeight}
}

func (a *desktop) setEditingCanvasNoteColor(edit *noteEditSession, color string) {
	if edit.placing && !edit.tools.provisional {
		edit.node.NoteColor = color
		a.rememberNoteWindowColor(color)
		return
	}
	a.afterNoteSessionCommit(edit, func(err error) {
		if err != nil {
			a.noteToolError(edit, "便签颜色未保存", err)
			return
		}
		if !a.noteSessionLive(edit) || edit.ending {
			return
		}
		content := edit.note.Content()
		content.Color = color
		old, next, err := a.store.changeNote(edit.note.ID, content, edit.note.Revision, nil, nil)
		if err != nil {
			a.noteToolError(edit, "便签颜色未保存", err)
			return
		}
		edit.note = next
		edit.node.NoteColor = next.Color
		if old != next {
			if !edit.placing {
				edit.canvas.recordNoteDelta(NoteDelta{old.ID, edit.node.ID, old.Content(), next.Content()}, nil)
			}
			a.refreshGlobalNote(next.ID)
		}
		a.rememberNoteWindowColor(color)
	})
}

func (a *desktop) toggleCanvasNoteTask(n Node, point Point) bool {
	state := &a.notes
	if state.active != nil && state.active.node.noteIdentity() == n.noteIdentity() {
		return false
	}
	n = a.editor.resolvedNote(n)
	if state.measure == nil || a.isEditingCanvasNote(a.editor, n.ID) {
		return false
	}
	n = a.canvasNoteForPaint(a.editor, n)
	_, layout, local := a.canvasNoteHitLayout(n, point)
	if layout == nil {
		return false
	}
	if _, hit := layout.TaskAt(local); !hit {
		return false
	}
	canvas := a.editor
	a.claimNoteEdit(n.noteIdentity(), nil, func(err error) {
		if err != nil {
			a.message(err.Error())
			return
		}
		if a.editor != canvas || !canvas.visible(n) {
			return
		}
		current := canvas.resolvedNote(n)
		entry, layout, local := a.canvasNoteHitLayout(current, point)
		if layout == nil {
			return
		}
		if block, hit := layout.TaskAt(local); hit {
			current.Config.Text = notedoc.NewState(entry.doc).ToggleTask(block).Doc.Markdown()
			if err := canvas.Edit(current); err != nil {
				a.message(err.Error())
			}
		}
	})
	return true
}

func (a *desktop) canvasNoteForPaint(e *Editor, n Node) Node {
	n = e.resolvedNote(n)
	if !a.isEditingCanvasNote(e, n.ID) {
		if edit := a.noteEditOwner(n.noteIdentity()); edit != nil && !edit.placing {
			n.Config.Text = edit.body
		}
	}
	return n
}

func (a *desktop) isEditingCanvasNote(e *Editor, id string) bool {
	edit := a.notes.active
	return edit != nil && edit.canvas == e && edit.node.ID == id
}

func (a *desktop) paintNewCanvasNote(p *ui.Painter, e *Editor, r ui.Rect, x, y, zoom float32) {
	edit := a.notes.active
	if edit == nil || edit.canvas != e || !edit.placing {
		return
	}
	q := nodeRect(edit.node, e.Assets)
	rect := ui.Rect{X: r.X + x + float32(q.X)*zoom, Y: r.Y + y + float32(q.Y)*zoom,
		W: float32(q.W) * zoom, H: float32(q.H) * zoom}
	e.paintCanvasNote(p, edit.node, rect, r, float32(q.W), min(7*zoom, 4), zoom, true, a)
}

func (a *desktop) commitNoteDraft(edit *noteEditSession) (Note, error) {
	content := edit.note.Content()
	content.Body, content.Title = edit.draft.Body, edit.commits[0].title
	old, next, err := a.store.changeNote(edit.note.ID, content, edit.note.Revision, nil, &edit.draft)
	if err == nil && old != next {
		delta := NoteDelta{NoteID: old.ID, CardID: edit.node.ID, Before: old.Content(), After: next.Content()}
		if h := edit.committed; h != nil {
			h.recordEdit(edit, delta)
		} else {
			e := edit.canvas
			if len(e.undo) > 0 && edit.historyDelta != nil && e.undo[len(e.undo)-1].Note == edit.historyDelta &&
				edit.historyDelta.After == delta.Before {
				edit.historyDelta.After = delta.After
			} else {
				e.recordNoteDelta(delta, nil)
				edit.historyDelta = e.undo[len(e.undo)-1].Note
			}
		}
	}
	return next, err
}

func (a *desktop) applyCommittedNoteHistory(history *noteHistory, redo bool) error {
	id, err := history.apply(a.store, redo)
	if err != nil {
		a.message(err.Error())
	} else if id != "" {
		a.refreshGlobalNote(id)
	}
	return err
}
