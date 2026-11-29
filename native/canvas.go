package main

import (
	"canvepp/native/internal/notedoc"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	ui "canvepp/native/internal/nsview"
)

const (
	canvasCorner            = 10
	canvasInset             = 6
	canvasToolsInset        = 14
	windowFooterInset       = canvasInset + canvasToolsInset
	nodeToolbarDismissDelay = 240 * time.Millisecond
)

func (a *desktop) canvasView(c *ui.Context) {
	surface := ui.Box(c.Key("canvas-stage")).Grow(1).FillHeight().MinWidth(160).Radius(canvasCorner).Clip().Background(c.Theme().Background)
	a.applyWorkspaceSkin(c, surface)
	surface.Children(func() {
		desc := ""
		if a.editor != nil {
			desc = fmt.Sprintf("%d 个节点", len(a.editor.Project.Graph.Nodes))
			if n := len(a.editor.Selection); n > 0 {
				desc += fmt.Sprintf("，已选中 %d 个；Tab 切换选中，方向键微调位置", n)
				if a.selectedNoteToolbarNode() != nil {
					desc += "，Shift + Enter 进入便签工具栏"
				}
			}
		}
		box := ui.Box(c.Key("image-canvas")).Absolute().Fill().Radius(canvasCorner).Clip().Focusable().Bind(&a.canvas).Label("图片画布").Description(desc).HandleInput(a.canvasInput)
		r := box.Bounds()
		a.canvasW, a.canvasH = float64(r.W), float64(r.H)
		if r.W <= 0 || r.H <= 0 {
			// A newly mounted canvas has no committed bounds yet. Do not clamp
			// a remembered free panel position against a zero-sized surface.
			w, h := c.Size()
			a.canvasW, a.canvasH = float64(max(160, w-a.sidebarWidth()-6)), float64(max(160, h-12))
		}
		if a.editor == nil {
			return
		}
		e := a.editor
		e.syncCanvasTextBounds(c.ShapeText)
		if a.fitNext && r.W > 0 {
			e.Fit(float64(r.W), float64(r.H))
			a.fitNext = false
		}
		a.focusCanvasNode()
		a.prepareNoteImages(c)
		a.notes.scope = c.DesktopScope()
		a.notes.theme, a.notes.measure, a.notes.pixelRatio = c.Theme(), c.TextWidth, c.PixelRatio()
		if !box.Hovered() {
			a.notes.pointer = false
		}
		a.positionCanvasNoteEditor()
		view := Rect{-e.View.X / e.View.Zoom, -e.View.Y / e.View.Zoom, a.canvasW / e.View.Zoom, a.canvasH / e.View.Zoom}
		if a.images != nil && !a.panelDragging {
			a.requestCanvasThumbs(c, e, view)
		}
		a.canvasMaterialDrop(c, box, e)
		if files := box.DroppedFiles(); len(files) > 0 {
			at := e.World(a.pointer)
			if edit := a.notes.active; edit != nil && nodeRect(edit.node, e.Assets).Contains(at) {
				c.DesktopScope().Post(func() { a.insertNoteAttachments(edit, noteAttachmentAuto, files, nil, nil) })
			} else {
				a.importFiles(files, at)
			}
		}
		if box.FileDragOver() {
			box.Border(2, c.Theme().Text)
		}
		resizeHandle, resizeHint := a.canvasNoteResizeCursor(box)
		switch {
		case resizeHandle != nil:
			box.Cursor(resizeHandle.cursor)
			if resizeHint {
				hintAtPointer(c, box, canvasNoteResizeHint)
			}
		case a.gesture == "pan" || a.gesture == "drag":
			box.Cursor(ui.CursorGrabbing)
		case a.space:
			box.Cursor(ui.CursorGrab)
		case a.textPlacing:
			box.Cursor(ui.CursorText)
		case a.hover != "" && a.gesture == "":
			if n := e.Node(a.hover); n != nil && e.visible(*n) {
				if e.positionLocked(n) {
					box.Cursor(ui.CursorPointer)
					hintAtPointer(c, box, e.resolvedNote(*n).Name+" · 位置已锁定")
				} else {
					box.Cursor(ui.CursorGrab)
					hintAtPointer(c, box, e.resolvedNote(*n).Name+" · 拖动移动")
				}
			}
		default:
			box.Cursor(ui.CursorDefault)
		}
		if !a.canvas.Focused(c) {
			a.space = false
		}
		var imageNoteID string
		var noteImage notedoc.ImageAttrs
		box.ContextMenu(func(m *ui.Menu) {
			if !m.HasChoice() {
				at := e.World(a.pointer)
				if n := e.Node(e.Hit(at)); n != nil && n.isNote() {
					noteImage, imageNoteID = a.canvasNoteImage(*n, at), n.noteIdentity()
				}
			}
			if noteImage.Src != "" {
				a.noteImageMenu(m, c.DesktopScope(), imageNoteID, noteImage, nil)
				return
			}
			if m.Item("新建图片").Shortcut(ui.Cmd, ui.KeyN).Chosen() {
				a.addNode(e.World(a.pointer))
			}
			if m.Item("插入文字").Chosen() {
				a.beginCanvasText(e.World(a.pointer), nil)
			}
			if m.Item("插入便签").Chosen() {
				a.insertCanvasNote(e.World(a.pointer))
			}
			if m.Item("导入图片…").Chosen() {
				a.chooseImages()
			}
			for _, source := range []string{dockPinterest, dockEagle} {
				if m.Item("从 " + source + " 导入…").Chosen() {
					a.openDock(source)
				}
			}
			if id := e.Hit(e.World(a.pointer)); id != "" {
				if n := e.Node(id); n.isText() && m.Item("编辑文字").Chosen() {
					a.beginCanvasText(n.Position, n)
				}
				if n := e.Node(id); n.isNote() && len(e.Selection) == 1 && e.Selection[id] {
					if m.Item("用作提示词").Chosen() {
						a.useNoteAsPrompt(e, n)
					}
				}
				if e.Node(id).isNote() {
					a.noteWindowContextMenu(m, e, id)
				}
				if m.Item(a.nodeLockLabel(e.Node(id))).Disabled(e.Project.LayoutLocked).Chosen() {
					e.toggleNodeLock(id)
				}
				var links []Edge
				for _, link := range e.Project.Graph.Edges {
					if link.Source == id || link.Target == id {
						links = append(links, link)
					}
				}
				if len(links) > 0 {
					m.Submenu("断开连线", func(sub *ui.Menu) {
						for _, link := range links {
							source, target := e.Node(link.Source), e.Node(link.Target)
							if source != nil && target != nil && sub.Item(source.Name+" → "+target.Name).Chosen() {
								e.Do(command{Label: "断开连线", RemovedEdges: []Edge{link}})
							}
						}
					})
				}
			}
			m.Separator()
			if m.Item("复制").Disabled(len(e.Selection) == 0).Shortcut(ui.Cmd, ui.KeyC).Chosen() {
				a.copySelection()
			}
			if m.Item("粘贴").Shortcut(ui.Cmd, ui.KeyV).Chosen() {
				a.paste()
			}
			if m.Item("删除").Disabled(len(e.Selection) == 0).Chosen() {
				a.moveSelectionToTrash()
			}
		})
		motion := a.generationMotion(c)
		a.syncImageReveals(c, view, motion)
		box.Draw(func(p *ui.Painter, r ui.Rect) { a.paintCanvas(p, r, motion) })
		a.canvasGenerationAccessibility(c)
		a.canvasNoteEditor(c)
		a.canvasNoteFileHover(c, box)
		if len(e.Project.Graph.Nodes) == 0 && !a.panel.Open && a.gesture == "" && !a.textPlacing && a.textEdit == nil && a.notes.active == nil {
			a.emptyCanvasActions(c, box)
		}
		if n := e.Node(a.hover); n != nil && a.gesture == "" && !a.panelDragging {
			if r := a.nodeToolbar(*n); r.W > 0 {
				if n.isNote() {
					a.noteHoverToolbar(c, box, n, r)
				} else {
					a.imageHoverToolbar(c, box, n, r)
				}
			}
		} else {
			a.hoverExitAt = time.Time{}
		}
		undoX, zoomRight := float32(14), float32(14)
		if a.panel.Open {
			pr := a.panelRect()
			if pr.Y+pr.H > float32(a.canvasH)-58 {
				if pr.X < 100 {
					undoX = pr.X + pr.W + 10
				}
				if pr.X+pr.W > float32(a.canvasW)-284 {
					zoomRight = float32(a.canvasW) - pr.X + 10
				}
			}
		}
		undoBottom := float32(canvasToolsInset)
		viewGap, percentW := float32(2), float32(38)
		if a.canvasW < 380 {
			undoBottom += 40
			undoX, zoomRight = 14, 14
			viewGap, percentW = 0, 32
		}
		a.chromeSurface(c, ui.Row(c.Key("undo-redo-tools")).Absolute().Bottom(undoBottom).Left(undoX).Height(34).Padding(2, 4).Gap(2).AlignItems(ui.Center), 10).Children(func() {
			disable(iconButton(c, "undo", "撤销", func() { a.canvasHistory(e, false) }), len(e.undo) == 0)
			disable(iconButton(c, "redo", "重做", func() { a.canvasHistory(e, true) }), len(e.redo) == 0)
		})
		a.chromeSurface(c, ui.Row(c.Key("canvas-view-tools")).Absolute().Bottom(canvasToolsInset).Right(zoomRight).Height(34).Padding(2, 4).Gap(viewGap).AlignItems(ui.Center), 10).Children(func() {
			choiceIcon(c, "type", "文字工具", a.textPlacing || a.textEdit != nil, a.toggleCanvasTextTool).Description("按 T，在画布上点按放置文字")
			iconButton(c, "sticky-note", "新建便签", func() { a.insertCanvasNote(a.noteInsertionPoint(false)) }, "新建便签 · N")
			iconButton(c.Key("zoom-out"), "minus", "缩小画布", func() { e.ZoomAt(Point{a.canvasW / 2, a.canvasH / 2}, .8) })
			ui.Textf(c, "%.0f%%", e.View.Zoom*100).FontFeatures("tnum").Width(percentW).FontSize(10)
			iconButton(c.Key("zoom-in"), "plus", "放大画布", func() { e.ZoomAt(Point{a.canvasW / 2, a.canvasH / 2}, 1.25) })
			layoutLockButton(c, e.Project.LayoutLocked, lockAction("画布布局", e.Project.LayoutLocked), e.toggleCanvasLock)
			iconButton(c, "chat", "打开助手输入条", a.showAssistant, "打开助手 · ⌘ ⇧ Space")
			iconButton(c.Key("zoom-fit"), "expand", "适应画布", func() { e.Fit(a.canvasW, a.canvasH) })
		})
		if !a.textPlacing && a.textEdit == nil && a.notes.active == nil && (len(e.Selection) == 0 || len(a.draftSelection) > 0 || a.notePromptNode() != nil) {
			a.floatingInspector(c)
		}
		a.canvasTextEditor(c)
		a.canvasNoteSaveError(c, e)
		if e.saveError != "" {
			toolSurface(c, ui.Row(c.Key("save-error")).Role(ui.RoleStatus).Label("画布未保存").Absolute().Bottom(56).Left(14).MaxWidth(float32(a.canvasW)-28).Padding(6, 10).Gap(8).AlignItems(ui.Center), 6).Children(func() {
				uiIcon(c, "warning", 16).TextColor(c.Theme().Danger)
				ui.Column(c).MaxWidth(366).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, "画布未保存").FontSize(12).TextColor(c.Theme().Danger)
					flatTip(c, ui.Text(c, e.saveError).MaxLines(2).FontSize(11).TextColor(c.Theme().TextMuted), e.saveError)
				})
				activityIcon(c, "refresh", "重试保存", "正在重试保存", e.retryingSave, a.saves == nil, func() { e.retryingSave = true; a.saves.Put(e) })
			})
		}
	})
}
func lockAction(subject string, locked bool) string {
	if locked {
		return "解锁" + subject
	}
	return "锁定" + subject
}
func (a *desktop) nodeLockLabel(n *Node) string {
	if a.editor.Project.LayoutLocked {
		return "画布布局已锁定"
	}
	return lockAction("节点位置", n.PositionLocked)
}
func layoutLockButton(c *ui.Context, locked bool, label string, toggle func()) ui.Element {
	icon := "unlock"
	if locked {
		icon = "lock"
	}
	return choiceIcon(c, icon, label, locked, toggle)
}
func (a *desktop) nodeToolbar(n Node) ui.Rect {
	buttons := 4
	if n.isNote() && !a.isEditingCanvasNote(a.editor, n.ID) {
		buttons = canvasNoteToolbarButtons
	} else if !n.isImage() {
		return ui.Rect{}
	}
	q, v := nodeRect(n, a.editor.Assets), a.editor.View
	// 30 pt buttons, 4 pt gaps and 5 pt padding on each edge.
	w, h := float32(30*buttons+4*(buttons-1)+10), float32(40)
	x := float32((q.X+q.W/2)*v.Zoom+v.X) - w/2
	y := float32(q.Y*v.Zoom+v.Y) - h - 10
	if y < 36 {
		y = float32((q.Y+q.H)*v.Zoom+v.Y) + 10
	}
	if y < 36 || y+h > float32(a.canvasH)-8 || (q.X+q.W)*v.Zoom+v.X < 0 || q.X*v.Zoom+v.X > a.canvasW {
		// Never pin tools over the image when zoomed in. The inspector and
		// context menu remain available when both outside edges are offscreen.
		return ui.Rect{}
	}
	return ui.Rect{X: max(8, min(float32(a.canvasW)-w-8, x)), Y: y, W: w, H: h}
}

func (a *desktop) imageHoverToolbar(c *ui.Context, canvas ui.Element, n *Node, r ui.Rect) {
	e := a.editor
	bar := a.chromeSurface(c, ui.Row(c.Key("image-toolbar:"+n.ID)), 8).
		Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Padding(5).Gap(4).Label("图片工具栏")
	overTools := bar.Hovered()
	bar.Children(func() {
		asset, ok := e.Assets[n.Asset]
		buttons := [...]ui.Element{
			disable(iconButton(c, "expand", "放大图片", func() { a.preview(asset) }), !ok),
			disable(iconButton(c, "download", "下载图片", func() { a.exportImage(asset) }), !ok),
			disable(layoutLockButton(c, e.positionLocked(n), a.nodeLockLabel(n), func() { e.toggleNodeLock(n.ID) }), e.Project.LayoutLocked),
			iconButton(c, "trash", "删除图片", func() {
				clear(e.Selection)
				e.Selection[n.ID] = true
				a.draftKey = ""
				a.moveSelectionToTrash()
			}),
		}
		for _, button := range buttons {
			overTools = overTools || button.Hovered() || button.FocusVisible()
		}
	})
	a.dismissNodeToolbar(c, canvas, bar, n, r, overTools)
}

func (a *desktop) dismissNodeToolbar(c *ui.Context, canvas, bar ui.Element, n *Node, r ui.Rect, overTools bool) {
	// The strip includes the gap between the node and its toolbar.
	p := a.pointer
	inStrip := p.X >= float64(r.X-4) && p.X <= float64(r.X+r.W+4) &&
		p.Y >= float64(r.Y-11) && p.Y <= float64(r.Y+r.H+11)
	e := a.editor
	overNode := canvas.Hovered() && (inStrip || nodeRect(*n, e.Assets).Contains(e.World(p)))
	if overTools || overNode {
		a.hoverExitAt = time.Time{}
		return
	}
	// A leave and the next enter may reach the surface in different commits.
	now := c.Now()
	if a.hoverExitAt.IsZero() {
		a.hoverExitAt = now.Add(nodeToolbarDismissDelay)
	}
	if remaining := a.hoverExitAt.Sub(now); remaining > 0 {
		c.After(remaining)
	} else {
		a.hover, a.hoverExitAt = "", time.Time{}
		bar.Hidden(true)
	}
}

// NSGo sends editing menu roles to the native text field first. The canvas
// handles the same commands when the workspace owns the keyboard.
func (a *desktop) canvasMenuAction(command string) func() {
	return func() {
		if a.left != "画布" || a.editor == nil || a.previewOpen || a.closing || a.gesture != "" ||
			a.win == nil || !a.win.IsFocused() {
			return
		}
		a.canvasInput(ui.InputEvent{Kind: ui.InputCommand, Text: command})
		a.win.Invalidate()
	}
}

func (a *desktop) canvasInput(ev ui.InputEvent) bool {
	if a.previewOpen {
		return false
	}
	if a.gesture != canvasNoteResizeGesture && a.hotkeyEnabled && a.hotkey == nil && a.hotkeyStatus != "全局监听已开启" {
		kind := -1
		switch ev.Kind {
		case ui.InputKeyDown:
			kind = 0
			if ev.Key == ui.KeySpace && ev.Mods == 0 {
				kind = 1
			}
		case ui.InputKeyUp:
			kind = 0
			if ev.Key == ui.KeySpace && ev.Mods == 0 {
				kind = 2
			}
		case ui.InputPointerDown:
			kind = 0
		}
		if kind >= 0 && a.localSpace.feed(kind, time.Duration(time.Now().UnixNano())) {
			a.space = false
			a.showAssistant()
			return true
		}
	}

	if a.editor == nil || a.closing {
		return false
	}
	if edit := a.notes.active; edit != nil && ev.Kind == ui.InputCommand {
		switch ev.Text {
		case "undo":
			edit.input.Undo()
		case "redo":
			edit.input.Redo()
		case "selectAll":
			edit.input.SelectAll()
		}
		return true
	}
	e := a.editor
	p := Point{float64(ev.X), float64(ev.Y)}
	if a.motionTrace != nil {
		a.motionTrace.input(ev, a.gesture, "canvas")
	}
	if a.gesture == canvasNoteResizeGesture {
		return a.resizeCanvasNoteInput(ev, p)
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		if ev.Mods == ui.Shift && ev.Key == ui.KeyEnter && !ev.Repeat && a.focusSelectedNoteToolbar() {
			return true
		}
		if ev.Mods == 0 && !ev.Repeat {
			switch ev.Key {
			case ui.KeyN:
				a.insertCanvasNote(a.noteInsertionPoint(true))
				return true
			case ui.KeyEnter:
				if a.openSelectedCanvasNote() {
					return true
				}
			}
		}
		if ev.Mods == 0 && ev.Key == ui.KeyT && !ev.Repeat {
			a.toggleCanvasTextTool()
			return true
		}
		if ev.Key == ui.KeySpace {
			a.space = true
			return true
		}
		if ev.Mods == ui.Cmd {
			switch ev.Key {
			case ui.KeyA:
				for _, n := range e.Project.Graph.Nodes {
					e.Selection[n.ID] = true
				}
				a.draftKey = ""
				return true
			case ui.KeyC:
				a.copySelection()
				return true
			case ui.KeyV:
				a.paste()
				return true
			case ui.KeyZ:
				a.canvasHistory(e, false)
				return true
			case ui.KeyN:
				a.addNode(a.center())
				return true
			case ui.KeyO:
				a.chooseImages()
				return true
			case ui.KeyS:
				a.changed(e)
				return true
			}
		}
		if ev.Mods == ui.Cmd|ui.Shift && ev.Key == ui.KeyZ {
			a.canvasHistory(e, true)
			return true
		}
		if ev.Key == ui.KeyTab {
			a.tabSelection(e, ev.Mods&ui.Shift != 0)
			return true
		}
		if ev.Mods&(ui.Cmd|ui.Ctrl) == 0 {
			step := 1.0
			if ev.Mods&ui.Shift != 0 {
				step = 10
			}
			var dx, dy float64
			switch ev.Key {
			case ui.KeyLeft:
				dx = -step
			case ui.KeyRight:
				dx = step
			case ui.KeyUp:
				dy = -step
			case ui.KeyDown:
				dy = step
			}
			if dx != 0 || dy != 0 {
				// NSGo delivers repeated presses but no native arrow key-up.
				// A non-repeat press always starts a new undo step.
				e.nudgeSelection(string(ev.Key), ev.Repeat, dx, dy)
				return true
			}
		}
		if ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete {
			if len(e.Selection) > 0 {
				a.moveSelectionToTrash()
			}
			return true
		}
		if ev.Key == ui.KeyEscape {
			if a.textPlacing || a.textEdit != nil {
				a.commitCanvasText()
				a.textPlacing = false
				return true
			}
			if a.gesture == "drag" {
				e.MoveDrag(0, 0)
				e.drag = nil
			}
			a.gesture = ""
			a.selectionRect = nil
			clear(e.Selection)
			a.draftKey = ""
			return true
		}
	case ui.InputKeyUp:
		if e.nudgeKey != "" && string(ev.Key) == e.nudgeKey {
			e.nudgeKey = ""
			return true
		}
		if ev.Key == ui.KeySpace {
			a.space = false
			return true
		}
	case ui.InputCommand:
		switch ev.Text {
		case "copy":
			a.copySelection()
		case "paste":
			a.paste()
		case "undo":
			a.canvasHistory(e, false)
		case "redo":
			a.canvasHistory(e, true)
		case "delete":
			a.moveSelectionToTrash()
		case "selectAll":
			for _, n := range e.Project.Graph.Nodes {
				e.Selection[n.ID] = true
			}
		default:
			return false
		}
		return true
	case ui.InputZoom:
		e.ZoomAt(p, float64(ev.Scale))
		return true
	case ui.InputScroll:
		if a.scrollPans && ev.Precise && ev.Mods&(ui.Ctrl|ui.Cmd) == 0 {
			e.View.X -= float64(ev.DX)
			e.View.Y -= float64(ev.DY)
			return true
		}
		notches := canvasWheelNotches(float64(ev.DY), ev.Precise)
		e.ZoomAt(p, math.Pow(1.06, -max(-4, min(4, notches))))
		return true
	case ui.InputPointerDown:
		e.nudgeKey = ""
		a.pointer, a.notes.pointer = p, true
		if ev.Button == 1 {
			a.commitCanvasNote()
			if id := e.Hit(e.World(p)); id != "" && !e.Selection[id] {
				clear(e.Selection)
				e.Selection[id] = true
				a.draftKey = ""
			}
			return false
		}
		if ev.Button != 0 && ev.Button != 2 {
			return false
		}
		a.start = p
		a.panStart = e.View
		if a.space || ev.Button == 2 {
			a.gesture = "pan"
			return true
		}
		if a.textPlacing {
			a.beginCanvasText(e.World(p), nil)
			return true
		}
		a.commitCanvasText()
		world := e.World(p)
		id := e.Hit(world)
		note := e.Node(id)
		wasEditing := note != nil && a.isEditingCanvasNote(e, note.ID)
		a.commitCanvasNote()
		if a.beginCanvasNoteResize(p) {
			return true
		}
		if note != nil && note.isNote() && !wasEditing {
			if image := a.canvasNoteImage(*note, world); image.Src != "" {
				a.openNoteImage(a.notes.scope, note.noteIdentity(), image, nil)
				return true
			}
			if ev.Clicks == 2 {
				a.beginCanvasNote(*note, false, &world)
				return true
			}
			if ev.Clicks < 2 {
				if link := a.canvasNoteLink(*note, world); link != "" {
					a.openNoteLink(a.notes.scope, note.noteIdentity(), link, func(err error) { a.message(err.Error()) })
					return true
				}
				if a.toggleCanvasNoteTask(*note, world) {
					return true
				}
			}
		}
		if ev.Clicks == 2 && id != "" {
			if n := e.Node(id); n != nil {
				if n.isText() {
					a.beginCanvasText(n.Position, n)
					return true
				}
				if asset, ok := e.Assets[n.Asset]; ok {
					a.preview(asset)
					return true
				}
			}
		}
		if id != "" {
			if e.Node(id).isImage() {
				a.panel.Open = true
			}
			if ev.Mods&(ui.Shift|ui.Cmd) != 0 {
				if e.Selection[id] {
					delete(e.Selection, id)
				} else {
					e.Selection[id] = true
				}
				a.draftKey = ""
			} else if !e.Selection[id] {
				clear(e.Selection)
				e.Selection[id] = true
				a.draftKey = ""
			}
			if !e.positionLocked(e.Node(id)) && e.Selection[id] {
				e.BeginDrag()
				a.gesture = "drag"
			}
		} else {
			a.gesture = "select"
			a.addSelection = ev.Mods&ui.Shift != 0
			if !a.addSelection {
				clear(e.Selection)
			}
			world := e.World(p)
			a.selectionRect = &Rect{X: world.X, Y: world.Y}
			a.draftKey = ""
		}
		return true
	case ui.InputPointerMove:
		a.pointer, a.notes.pointer = p, true
		if a.textPlacing && a.gesture == "" {
			return false
		}
		switch a.gesture {
		case "pan":
			e.View.X = a.panStart.X + p.X - a.start.X
			e.View.Y = a.panStart.Y + p.Y - a.start.Y
		case "drag":
			e.MoveDrag((p.X-a.start.X)/e.View.Zoom, (p.Y-a.start.Y)/e.View.Zoom)
		case "select":
			s, t := e.World(a.start), e.World(p)
			a.selectionRect = &Rect{math.Min(s.X, t.X), math.Min(s.Y, t.Y), math.Abs(t.X - s.X), math.Abs(t.Y - s.Y)}
		default:
			hover := e.Hit(e.World(p))
			if hover == a.hover {
				n := e.Node(hover)
				return n != nil && n.isNote()
			}
			if hover == "" {
				if n := e.Node(a.hover); n != nil && a.nodeToolbar(*n).W > 0 {
					// The toolbar owns dismissal while the pointer is between views.
					return false
				}
			}
			a.hover, a.hoverExitAt = hover, time.Time{}
		}
		return true
	case ui.InputPointerUp:
		switch a.gesture {
		case "drag":
			e.EndDrag()
		case "select":
			if a.selectionRect != nil && a.selectionRect.W+a.selectionRect.H > 4 {
				e.SelectRect(*a.selectionRect, a.addSelection)
			}
			a.draftKey = ""
		case "pan":
			a.changed(e)
		}
		a.gesture = ""
		a.selectionRect = nil
		return true
	}
	return false
}
func (a *desktop) paintCanvas(p *ui.Painter, r ui.Rect, motion bool) {
	start := time.Now()
	if a.motionTrace != nil {
		a.motionTrace.paint(start)
	}
	defer func() {
		a.frameTimes[a.frameHead%len(a.frameTimes)] = time.Since(start).Nanoseconds()
		a.frameHead++
		a.paintCount++
		if a.firstPaint.IsZero() {
			a.firstPaint = time.Now()
		}
	}()
	if a.editor == nil {
		return
	}
	t := p.Theme()
	e := a.editor
	if len(e.noteLayouts) != 0 {
		p.ReserveOps(e.notePaintOps + e.notePaintOps/8)
	}
	firstOp := p.OpCount()
	generations := a.canvasGenerations()
	z := float32(e.View.Zoom)
	ox, oy := float32(e.View.X), float32(e.View.Y)
	gridTheme := *t
	if a.skinPreferences.Workspace != "" {
		gridTheme.Background = ui.Transparent
	}
	drawCanvasGrid(p, r, &gridTheme, ox, oy, z)
	view := Rect{-e.View.X / e.View.Zoom, -e.View.Y / e.View.Zoom, float64(r.W) / e.View.Zoom, float64(r.H) / e.View.Zoom}
	p.Clip(r, canvasCorner, func() {
		var points [257][2]float32
		for _, edge := range e.Project.Graph.Edges {
			source, target := e.Node(edge.Source), e.Node(edge.Target)
			if source == nil || target == nil || !e.visible(*source) || !e.visible(*target) {
				continue
			}
			sr, tr := nodeRect(*source, e.Assets), nodeRect(*target, e.Assets)
			route := imageConnection(
				ui.Rect{X: r.X + ox + float32(sr.X)*z, Y: r.Y + oy + float32(sr.Y)*z, W: float32(sr.W) * z, H: float32(sr.H) * z},
				ui.Rect{X: r.X + ox + float32(tr.X)*z, Y: r.Y + oy + float32(tr.Y)*z, W: float32(tr.W) * z, H: float32(tr.H) * z})
			if !route.visible(r) {
				continue
			}
			curve := route.points(points[:0])
			edgeColor, edgeWidth := t.TextMuted.Mix(t.Background, .63), float32(1)
			if len(e.Selection) > 0 || a.hover != "" {
				edgeColor = t.Border
			}
			related := e.Selection[source.ID] || e.Selection[target.ID]
			if a.hover != "" {
				related = a.hover == source.ID || a.hover == target.ID
			}
			if related {
				edgeColor, edgeWidth = t.TextMuted, 1.25
			}
			// Opaque strokes stay on the GPU polyline path, even when de-emphasized.
			p.StrokePolyline(curve, edgeWidth, edgeColor)
		}
		// Project axis-aligned cards into screen coordinates. A scaled rounded
		// clip forces MyGo to rasterize and upload a new CPU mask whenever a
		// card moves. Screen-space clips stay in the GPU's rounded-rect shader.
		for _, n := range e.Project.Graph.Nodes {
			if !e.visible(n) {
				continue
			}
			q := nodeRect(n, e.Assets)
			if !view.Intersects(q) {
				continue
			}
			rect := ui.Rect{X: r.X + ox + float32(q.X)*z, Y: r.Y + oy + float32(q.Y)*z, W: float32(q.W) * z, H: float32(q.H) * z}
			radius := min(7*z, float32(4))
			if n.Adobe != nil {
				radius = 0
			}
			asset, hasAsset := e.Assets[n.Asset]
			state := generations[n.ID]
			editing := a.textEdit != nil && a.textEdit.editor == e && a.textEdit.id == n.ID
			if n.isNote() {
				editing = a.isEditingCanvasNote(e, n.ID)
				n = a.canvasNoteForPaint(e, n)
				e.paintCanvasNote(p, n, rect, r, float32(q.W), radius, z, editing, a)
				if a.IsNoteWindowOpen(n.noteIdentity()) {
					paintNoteWindowPin(p, n, rect, r)
				}
			} else if n.isText() {
				a.paintCanvasText(p, n, rect, z)
			} else if hasAsset {
				bitmap := a.canvasBitmap(asset, thumbnailTier(float32(max(q.W, q.H)*e.View.Zoom), p.Scale(), asset))
				var checkSize float32
				if n.Adobe == nil && (e.Selection[n.ID] || a.hover == n.ID) {
					checkSize = 12 * z
				}
				reveal, revealing := a.imageReveals[n.ID]
				visible := canvasGenerationRect(rect, r)
				if revealing && reveal.start.IsZero() {
					paintImageTiles(p, rect, radius, nil, -1, motion)
					paintGenerationCaption(p, visible, "decoding", false)
				} else {
					drawCanvasPhoto(p, r, rect, radius, bitmap, checkSize)
					if revealing && bitmap != nil {
						progress := float32(p.Now().Sub(reveal.start)) / float32(imageRevealDuration)
						if progress < 1 {
							paintImageTiles(p, rect, radius, bitmap, max(0, progress), motion)
						}
					}
					if state.animates() {
						// Keep the first result visible while the remaining versions generate.
						paintGenerationCaption(p, visible, state.status, true)
					}
				}
			} else if state.animates() {
				paintImageTiles(p, rect, radius, nil, -1, motion)
				paintGenerationCaption(p, canvasGenerationRect(rect, r), state.status, false)
			} else {
				p.Fill(rect, t.Surface, radius)
				if state.status != "" && state.status != "succeeded" {
					paintCanvasGenerationTerminal(p, state, canvasGenerationRect(rect, r))
				} else {
					p.Icon(icons["spark"], ui.Rect{X: rect.X + rect.W/2 - 12*z, Y: rect.Y + rect.H/2 - 12*z, W: 24 * z, H: 24 * z}, t.TextMuted)
				}
			}
			if editing {
				continue
			}
			if e.Selection[n.ID] {
				p.Stroke(ui.Rect{X: rect.X - 1.5, Y: rect.Y - 1.5, W: rect.W + 3, H: rect.H + 3}, t.Text, radius+1.5, 1.15)
			} else if a.hover == n.ID {
				p.Stroke(ui.Rect{X: rect.X - 1.5, Y: rect.Y - 1.5, W: rect.W + 3, H: rect.H + 3}, t.TextMuted, radius+1.5, .8)
			}
		}
		a.paintNewCanvasNote(p, e, r, ox, oy, z)
		if m := a.materials; m != nil {
			for _, drop := range m.importing {
				if drop.editor != e || drop.source != "pinterest" {
					continue
				}
				rect := ui.Rect{X: r.X + ox + float32(drop.at.X)*z, Y: r.Y + oy + float32(drop.at.Y)*z, W: 240 * z, H: 200 * z}
				p.Fill(rect, t.Surface, min(7*z, float32(4)))
				p.Icon(icons["download"], ui.Rect{X: rect.X + rect.W/2 - 9, Y: rect.Y + rect.H/2 - 9, W: 18, H: 18}, t.TextMuted)
			}
		}
		e.paintCanvasNoteHandles(p, r)
		if q := a.selectionRect; q != nil {
			rect := ui.Rect{X: r.X + ox + float32(q.X)*z, Y: r.Y + oy + float32(q.Y)*z, W: float32(q.W) * z, H: float32(q.H) * z}
			p.Fill(rect, t.Text.Alpha(.06), 0)
			p.Stroke(rect, t.TextMuted, 0, 1)
		}
	})
	if len(e.noteLayouts) != 0 {
		e.notePaintOps = p.OpCount() - firstOp
	}
}

// thumbRequest holds one visible image's desired cache tier.
type thumbRequest struct {
	asset Asset
	tier  int
}

// downgradeTiers lowers the whole set one step at a time until its estimated
// weight fits the budget share, so a large visible set stops thrashing the
// cache instead of evicting its neighbours.
func downgradeTiers(requests []thumbRequest, budget int64) {
	total := int64(0)
	for _, r := range requests {
		total += thumbnailBytes(r.asset, r.tier)
	}
	for total > budget*4/5 {
		downgraded := false
		total = 0
		for i, r := range requests {
			if lower := lowerTier(r.tier); lower != r.tier {
				requests[i].tier = lower
				downgraded = true
			}
			total += thumbnailBytes(r.asset, requests[i].tier)
		}
		if !downgraded {
			return
		}
	}
}

// requestCanvasThumbs picks a shared tier for the visible set, then requests
// each card at it.
func (a *desktop) requestCanvasThumbs(c *ui.Context, e *Editor, view Rect) {
	ratio := c.PixelRatio()
	var requests []thumbRequest
	for _, n := range e.Project.Graph.Nodes {
		q := nodeRect(n, e.Assets)
		if !view.Intersects(q) {
			continue
		}
		asset, ok := e.Assets[n.Asset]
		if !ok {
			continue
		}
		requests = append(requests, thumbRequest{asset, thumbnailTier(float32(max(q.W, q.H)*e.View.Zoom), ratio, asset)})
	}
	downgradeTiers(requests, a.images.budget)
	for _, r := range requests {
		a.images.Request(r.asset, r.tier)
	}
}

// canvasBitmap draws the best cached tier: the requested one first, then a
// larger tier, then a smaller one, so cards never go blank between tiers.
func (a *desktop) canvasBitmap(asset Asset, tier int) *ui.Bitmap {
	if a.images == nil {
		return nil
	}
	if b := a.images.Get(asset, tier); b != nil {
		return b
	}
	for _, t := range thumbnailTiers {
		if t > tier {
			if b := a.images.Get(asset, t); b != nil {
				return b
			}
		}
	}
	for i := len(thumbnailTiers) - 1; i >= 0; i-- {
		if thumbnailTiers[i] < tier {
			if b := a.images.Get(asset, thumbnailTiers[i]); b != nil {
				return b
			}
		}
	}
	return nil
}

func drawCanvasPhoto(p *ui.Painter, _ ui.Rect, photo ui.Rect, radius float32, bitmap *ui.Bitmap, checkSize float32) {
	p.Clip(photo, radius, func() {
		if checkSize > 0 {
			drawCheckers(p, photo, checkSize)
		}
		if bitmap != nil {
			p.Image(bitmap, photo, ui.Contain)
		}
	})
}

var checker = func() *ui.Bitmap {
	im := image.NewRGBA(image.Rect(0, 0, 240, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 240; x++ {
			v := uint8(255)
			if (x/12+y/12)%2 == 0 {
				v = 238
			}
			im.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return ui.NewBitmap(im)
}()

type canvasGridTileKey struct {
	step, scale    float32
	phaseX, phaseY float32
	ink, paper     ui.Color
}

const canvasGridTileSize = 256

var canvasGridTileCache struct {
	sync.Mutex
	key  canvasGridTileKey
	tile *ui.Bitmap
}

func (key canvasGridTileKey) layout() (count int, period, span float32) {
	count = max(1, int(canvasGridTileSize/key.step))
	period = float32(count) * key.step
	return count, period, min(period, canvasGridTileSize)
}

func canvasGridStep(zoom float32) float32 {
	step := 32 * zoom
	for step > 0 && step < 22 {
		step *= 2
	}
	return step
}

func canvasGridTile(key canvasGridTileKey) *ui.Bitmap {
	canvasGridTileCache.Lock()
	defer canvasGridTileCache.Unlock()
	if canvasGridTileCache.key == key && canvasGridTileCache.tile != nil {
		return canvasGridTileCache.tile
	}
	count, _, span := key.layout()
	pixels := int(math.Ceil(float64(span * key.scale)))
	bitmap := image.NewRGBA(image.Rect(0, 0, pixels, pixels))
	scale := float32(pixels) / span
	rasterCanvasGrid(bitmap, count, key.step*scale, scale, (2+key.phaseX)*scale, (2+key.phaseY)*scale, key.ink, key.paper)
	tile := ui.NewBitmap(bitmap)
	canvasGridTileCache.key, canvasGridTileCache.tile = key, tile
	return tile
}

func drawCanvasGrid(p *ui.Painter, r ui.Rect, theme *ui.Theme, ox, oy, zoom float32) {
	step := canvasGridStep(zoom)
	if step <= 0 || math.IsNaN(float64(step)) || math.IsInf(float64(step), 0) {
		return
	}
	x0 := r.X + float32(math.Mod(float64(ox), float64(step))) - 2
	y0 := r.Y + float32(math.Mod(float64(oy), float64(step))) - 2
	key := canvasGridTileKey{step: step, scale: max(1, p.Scale()), ink: theme.Border, paper: theme.Background}
	if pitch := step * key.scale; pitch == float32(math.Floor(float64(pitch))) {
		// At an integral device-pixel pitch all dots have the same subpixel
		// phase. Bake it into the tile so the blit needs no interpolation.
		x := float32(math.Floor(float64(x0*key.scale))) / key.scale
		y := float32(math.Floor(float64(y0*key.scale))) / key.scale
		key.phaseX, key.phaseY = x0-x, y0-y
		x0, y0 = x, y
	}
	_, period, span := key.layout()
	tile := canvasGridTile(key)
	size, _ := tile.Size()
	src := ui.Rect{W: float32(size), H: float32(size)}
	p.Clip(r, 0, func() {
		for y := y0; y < r.Y+r.H; y += period {
			for x := x0; x < r.X+r.W; x += period {
				p.ImageRegion(tile, src, ui.Rect{X: x, Y: y, W: span, H: span}, ui.ImageOptions{})
			}
		}
	})
}

func drawCheckers(p *ui.Painter, r ui.Rect, step float32) {
	scale := max(step/12, .01)
	tile := 240 * scale
	for y := r.Y; y < r.Y+r.H; y += tile {
		for x := r.X; x < r.X+r.W; x += tile {
			w, h := min(tile, r.X+r.W-x), min(tile, r.Y+r.H-y)
			p.ImageRegion(checker, ui.Rect{W: w / scale, H: h / scale}, ui.Rect{X: x, Y: y, W: w, H: h}, ui.ImageOptions{})
		}
	}
}
func fitPreview(r ui.Rect, asset Asset) Viewport {
	if r.W <= 0 || r.H <= 0 || asset.Width <= 0 || asset.Height <= 0 {
		return Viewport{}
	}
	w, h := float64(r.W), float64(r.H)
	x, y := float64(asset.Width), float64(asset.Height)
	z := math.Min(w/x, h/y)
	return Viewport{(w - x*z) / 2, (h - y*z) / 2, z}
}

func (a *desktop) previewModal(c *ui.Context) {
	if a.notePreview != nil {
		a.noteImagePreviewModal(c)
		return
	}
	w, h := c.Size()
	asset := a.previewAsset
	close := func() {
		a.previewOpen, a.previewPanning = false, false
		if a.images != nil {
			a.images.Release(asset)
		}
		if a.left == "画布" {
			a.canvas.FocusAfterUpdate()
		}
	}
	ui.DialogBase(c, &a.previewOpen, close, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .6))
		panel.Size(w-40, h-40).Padding(0).Radius(10).Clip().Background(c.Theme().Background).Gap(0).Label("查看原图")
		originalImagePreview(c, asset, &a.previewView, &a.previewPanning, &a.previewDrag, close, func() {
			if i, n := a.previewPosition(); n > 1 {
				ui.Textf(c, "%d / %d", i+1, n).FontFeatures("tnum").FontSize(11).TextColor(c.Theme().TextMuted)
			}
			star, starTip := "star", "收藏图片（F）"
			if asset.Favorite {
				star, starTip = "star-fill", "取消收藏（F）"
			}
			iconButton(c, "prev", "上一张（←）", func() { a.previewStep(-1) })
			iconButton(c, "next", "下一张（→）", func() { a.previewStep(1) })
			iconButton(c, star, starTip, a.togglePreviewFavorite)
			iconButton(c, "download", "下载", func() { a.exportImage(asset) })
		}, func(key ui.Key) bool {
			switch key {
			case "f":
				a.togglePreviewFavorite()
			case ui.KeyLeft:
				a.previewStep(-1)
			case ui.KeyRight:
				a.previewStep(1)
			default:
				return false
			}
			return true
		}, func() *ui.Bitmap {
			if a.images == nil {
				return nil
			}
			b := a.images.Get(asset, 0)
			for i := len(thumbnailTiers) - 1; b == nil && i >= 0; i-- {
				b = a.images.Get(asset, thumbnailTiers[i])
			}
			return b
		})
	})
}

func originalImagePreview(c *ui.Context, asset Asset, view *Viewport, panning *bool, drag *Point, close, tools func(), key func(ui.Key) bool, bitmap func() *ui.Bitmap) ui.Element {
	ui.Row(c).Height(44).Padding(0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		name := asset.Name
		if name == "" {
			name = imageTitle(asset)
		}
		fittingLabel(c, name, 13, 500).Grow(1)
		ui.Textf(c, "%d × %d · %s", asset.Width, asset.Height, imageByteSize(asset.Bytes)).FontFeatures("tnum").FontSize(11).TextColor(c.Theme().TextMuted)
		if tools != nil {
			tools()
		}
		iconButton(c, "close", "关闭", close)
	})
	box := ui.Box(c.Key("large-preview")).Grow(1).FillWidth().Clip().Background(c.Theme().Background).Focusable().Label("原图预览")
	fit := fitPreview(box.Bounds(), asset)
	if view.Zoom <= 0 {
		*view = fit
	}
	dragHint(c, box, *panning, "拖动平移 · 滚动缩放").HandleInput(func(ev ui.InputEvent) bool {
		if key != nil && ev.Kind == ui.InputKeyDown && ev.Mods == 0 && !ev.Repeat && key(ev.Key) {
			return true
		}
		v := view
		if v.Zoom <= 0 {
			return false
		}
		zoom := func(f float64) {
			x, y := float64(ev.X), float64(ev.Y)
			wx, wy := (x-v.X)/v.Zoom, (y-v.Y)/v.Zoom
			lo, hi := .02, 4.0
			if fit.Zoom > 0 {
				lo, hi = min(lo, fit.Zoom), max(hi, fit.Zoom)
			}
			v.Zoom = max(lo, min(hi, v.Zoom*f))
			v.X = x - wx*v.Zoom
			v.Y = y - wy*v.Zoom
		}
		switch ev.Kind {
		case ui.InputScroll:
			if ev.Precise && ev.Mods&(ui.Ctrl|ui.Cmd) == 0 {
				v.X -= float64(ev.DX)
				v.Y -= float64(ev.DY)
			} else {
				zoom(math.Exp(-float64(ev.DY) * .005))
			}
		case ui.InputZoom:
			zoom(float64(ev.Scale))
		case ui.InputPointerDown:
			*panning = true
			*drag = Point{float64(ev.X) - v.X, float64(ev.Y) - v.Y}
		case ui.InputPointerUp:
			*panning = false
		case ui.InputPointerMove:
			if *panning {
				v.X = float64(ev.X) - drag.X
				v.Y = float64(ev.Y) - drag.Y
			}
		default:
			return false
		}
		return true
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		if view.Zoom <= 0 {
			*view = fitPreview(r, asset)
		}
		p.Clip(r, 0, func() {
			if b := bitmap(); b != nil {
				v := *view
				p.Image(b, ui.Rect{X: r.X + float32(v.X), Y: r.Y + float32(v.Y), W: float32(float64(asset.Width) * v.Zoom), H: float32(float64(asset.Height) * v.Zoom)}, ui.Contain)
			}
		})
	})
	return box
}

// tabSelection moves keyboard selection through the nodes in paint order.
func (a *desktop) tabSelection(e *Editor, backward bool) {
	nodes := e.Project.Graph.Nodes
	if len(nodes) == 0 {
		return
	}
	index := -1
	for i := len(nodes) - 1; i >= 0; i-- {
		if e.Selection[nodes[i].ID] {
			index = i
			break
		}
	}
	if !backward && index == -1 {
		index = len(nodes) - 1
	}
	clear(e.Selection)
	if len(e.Selection) == 0 {
		a.draftKey = ""
	}
	var next int
	if backward {
		next = (index - 1 + len(nodes)) % len(nodes)
	} else {
		next = (index + 1) % len(nodes)
	}
	e.Selection[nodes[next].ID] = true
	a.draftKey = ""
	a.focusNodeID = nodes[next].ID
}

// previewPosition locates the previewed asset inside the current picture list.
func (a *desktop) previewPosition() (int, int) {
	o := a.pictureOverview()
	for i, e := range o.entries {
		if e.asset != nil && e.asset.ID == a.previewAsset.ID && e.asset.ProjectID == a.previewAsset.ProjectID {
			return i, len(o.entries)
		}
	}
	return -1, len(o.entries)
}

// previewStep moves the preview to the previous or next picture in the list.
func (a *desktop) previewStep(dir int) {
	i, n := a.previewPosition()
	if i < 0 || n == 0 {
		return
	}
	j := (i + dir + n) % n
	entry := a.pictureOverview().entries[j]
	if entry.asset == nil {
		return
	}
	a.previewAsset = *entry.asset
	a.previewView = Viewport{Zoom: 0}
	a.previewPanning = false
	if a.images != nil {
		a.images.Request(a.previewAsset, 0)
	}
}

func (a *desktop) togglePreviewFavorite() {
	asset := a.previewAsset
	if asset.ID == "" {
		return
	}
	if err := a.store.SetAssetFavorite(asset, !asset.Favorite); err != nil {
		a.message("收藏状态保存失败：" + err.Error())
		return
	}
	a.previewAsset.Favorite = !asset.Favorite
}

func (a *desktop) performanceReceipt() map[string]any {
	times := make([]int64, 0, len(a.frameTimes))
	for _, v := range a.frameTimes {
		if v > 0 {
			times = append(times, v)
		}
	}
	sortTimes(times)
	p95 := 0.0
	if len(times) > 0 {
		p95 = float64(times[int(float64(len(times)-1)*.95)]) / 1e6
	}
	return map[string]any{"paintSamples": len(times), "paintCPU_p95_ms": p95, "startupToFirstPaint_ms": a.firstPaint.Sub(a.openedAt).Milliseconds(), "nativePaintCount": a.paintCount, "metric": "CPU command construction only; not end-to-end GPU FPS", "cacheBytes": func() int64 {
		if a.images == nil {
			return 0
		}
		return a.images.bytes
	}(), "canvasCards": len(a.editor.Project.Graph.Nodes), "zoom": a.editor.View.Zoom, "motion": a.motionTrace.receipt(), "noteWindows": a.noteWindowReceipt()}
}
func sortTimes(x []int64) {
	for i := 1; i < len(x); i++ {
		for j := i; j > 0 && x[j] < x[j-1]; j-- {
			x[j], x[j-1] = x[j-1], x[j]
		}
	}
}
