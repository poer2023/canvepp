package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

type noteFileHover struct {
	noteID, id string
	at         ui.Point
	card       ui.Element
	leaveAt    time.Time
	file       NoteFile
	loaded     bool
	exists     bool
	checking   bool
	busy       bool
	err        string
}

func noteFileHighRisk(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".bat", ".cmd", ".ps1", ".lnk", ".url", ".msi", ".scr", ".com", ".app", ".sh", ".command", ".vbs", ".js", ".jar":
		return true
	}
	return false
}

func noteFileStatus(s *Store, noteID, id string) (NoteFile, bool, error) {
	if err := s.activeNote(noteID); err != nil {
		return NoteFile{}, false, err
	}
	file, err := s.NoteFile(noteID, id)
	if err != nil {
		return NoteFile{}, false, err
	}
	current, err := noteFileInfo(file.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return file, false, nil
		}
		return file, false, err
	}
	file.Name, file.Size, file.ModifiedAt = current.Name, current.Size, current.ModifiedAt
	return file, true, nil
}

func (a *desktop) openNoteLink(scope *core.Scope, noteID, link string, report func(error)) {
	if a.openNoteReference(link, report) || scope == nil {
		return
	}
	if id := notedoc.FileRefID(link); id != "" {
		a.openNoteFile(scope, noteID, id, false, report)
	} else if validNoteURL(link) {
		scope.OpenURL(link, func(opened bool) {
			if !opened {
				report(errors.New("系统未能打开网址"))
			}
		})
	}
}

func (a *desktop) openNoteFile(scope *core.Scope, noteID, id string, reveal bool, report func(error)) {
	store := a.store
	go func() {
		file, exists, err := noteFileStatus(store, noteID, id)
		var resolved string
		if exists && !reveal {
			resolved, err = filepath.EvalSymlinks(file.Path)
		}
		scope.Post(func() {
			if a.closing || a.closed {
				return
			}
			if err != nil {
				report(err)
				return
			}
			if !exists {
				scope.ShowAlert(core.AlertConfig{
					Title: "找不到原文件", Message: file.Name + " 已移动或删除。请选择文件的新位置。",
					Cancelable: true,
					Actions:    []core.AlertAction{{Label: "重新定位"}, {Label: "取消", Role: core.AlertCancel}},
				}, func(choice int) {
					if choice == 0 {
						a.relocateNoteFile(scope, noteID, id, report)
					}
				})
				return
			}
			if reveal {
				scope.RevealFile(file.Path, func(err error) {
					if err != nil {
						report(err)
					}
				})
				return
			}
			open := func() {
				if a.closing || a.closed {
					return
				}
				go func() {
					// Recheck after the user responds. An edited reference
					// or changed symlink must go through the risk check again.
					current, _, err := noteFileStatus(store, noteID, id)
					if err == nil {
						var target string
						target, err = filepath.EvalSymlinks(current.Path)
						if err == nil && (current.Path != file.Path || target != resolved) {
							err = errors.New("文件位置已变化，请重新打开")
						}
					}
					if err == nil {
						err = nsdesk.OpenPath(file.Path)
					}
					if err != nil {
						scope.Post(func() { report(err) })
					}
				}()
			}
			if noteFileHighRisk(file.Path) || noteFileHighRisk(resolved) {
				scope.ShowAlert(core.AlertConfig{
					Title: "打开高风险文件？", Message: "打开「" + file.Name + "」可能运行程序或脚本并修改你的设备。仅在信任文件来源时继续。",
					Cancelable: true,
					Actions:    []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "仍然打开", Role: core.AlertDestructive}},
				}, func(choice int) {
					if choice == 1 {
						open()
					}
				})
			} else {
				open()
			}
		})
	}()
}

func (a *desktop) relocateNoteFile(scope *core.Scope, noteID, id string, done func(error)) {
	scope.PickFiles(core.PickFilesOptions{Title: "重新定位便签文件"}, func(files []core.File, err error) {
		if err != nil || len(files) == 0 || a.closing || a.closed {
			done(err)
			return
		}
		path := files[0].Path
		go func() {
			_, err := a.store.RelocateNoteFile(noteID, id, path)
			scope.Post(func() { done(err) })
		}()
	})
}

func fileLinkSize(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func (a *desktop) noteFilePopup(c *ui.Context, h *noteFileHover, noteID, link string, x, y, width, height float32, blur func()) {
	id := notedoc.FileRefID(link)
	if id != "" && (h.id != id || h.noteID != noteID) {
		*h = noteFileHover{noteID: noteID, id: id, at: ui.Point{X: x, Y: y}}
	}
	if h.id == "" {
		return
	}
	if id != "" || h.busy || h.card.Valid() && (h.card.Hovered() || h.card.FocusWithin()) {
		h.leaveAt = time.Time{}
	} else if h.leaveAt.IsZero() {
		h.leaveAt = c.Now().Add(250 * time.Millisecond)
		c.After(250 * time.Millisecond)
	} else if !c.Now().Before(h.leaveAt) {
		*h = noteFileHover{}
		return
	}
	scope := c.DesktopScope()
	load := func() {
		if h.checking {
			return
		}
		h.checking = true
		noteID, id := h.noteID, h.id
		go func() {
			file, exists, err := noteFileStatus(a.store, noteID, id)
			scope.Post(func() {
				if h.noteID != noteID || h.id != id {
					return
				}
				h.file, h.exists, h.checking, h.loaded = file, exists, false, true
				if err != nil {
					h.err = err.Error()
				}
				c.Invalidate()
			})
		}()
	}
	if !h.loaded {
		scope.Post(load)
	}
	w := min(260, width-12)
	top := h.at.Y + 5
	if top+112 > height {
		top = h.at.Y - 112
	}
	h.card = a.chromeSurface(c, ui.Column(c.Key("note-file-popup")), 8).Label("便签文件").
		Absolute().Top(max(6, top)).Left(max(6, min(width-w-6, h.at.X-10))).Width(w).Padding(8).Gap(2)
	h.card.Children(func() {
		if !h.loaded {
			ui.Text(c, "正在读取文件状态").Role(ui.RoleStatus).FontSize(12)
			return
		}
		if h.file.ID != "" {
			flatTip(c, ui.Text(c, h.file.Name).SingleLine().FontSize(13), h.file.Name)
			modified := h.file.ModifiedAt
			if ts, err := time.Parse(time.RFC3339Nano, modified); err == nil {
				modified = ts.Local().Format("2006-01-02 15:04")
			}
			ui.Text(c, fileLinkSize(h.file.Size)+" · "+modified).FontSize(11).TextColor(c.Theme().TextMuted)
			status := "文件存在"
			if !h.exists {
				status = "原文件已移动或删除"
			}
			ui.Text(c, status).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		if h.err != "" {
			flatTip(c, ui.Text(c, h.err).Role(ui.RoleStatus).SingleLine().FontSize(11).TextColor(c.Theme().Danger), h.err)
		}
		if h.file.ID == "" {
			return
		}
		noteID, id := h.noteID, h.id
		report := func(err error) {
			if h.noteID != noteID || h.id != id {
				return
			}
			h.busy, h.err = false, ""
			if err != nil {
				h.err = err.Error()
			}
			load()
			c.Invalidate()
		}
		ui.Row(c).Children(func() {
			label := "在访达中显示"
			if runtime.GOOS == "windows" {
				label = "在资源管理器中显示"
			}
			disable(iconButton(c, "external", "打开文件", func() {
				a.openNoteFile(scope, noteID, id, false, report)
			}), !h.exists || h.busy).OnBlur(blur)
			disable(iconButton(c, "external", label, func() {
				a.openNoteFile(scope, noteID, id, true, report)
			}), !h.exists || h.busy).OnBlur(blur)
			disable(iconButton(c, "refresh", "重新定位", func() {
				h.busy = true
				a.relocateNoteFile(scope, noteID, id, report)
			}), h.busy).OnBlur(blur)
		})
	})
}

func (a *desktop) NoteEditorOverlays(c *ui.Context, edit *noteEditSession, width, height float32, area ui.Rect) {
	if edit.tools.linkEdit != nil {
		a.noteLinkInput(c, edit, width, height, area)
		return
	}
	view := edit.tools.editor
	var link string
	x, y, over := view.PointerPosition()
	if over {
		link = edit.input.LinkAt(x, y)
	}
	a.noteFilePopup(c, &edit.tools.file, edit.node.noteIdentity(), link, area.X+x, area.Y+y, width, height, func() { edit.input.CheckBlur(c) })
	if edit.tools.err != "" {
		a.chromeSurface(c, ui.Row(c.Key("note-tools-error")), 6).Absolute().Left(6).Bottom(6).MaxWidth(width-12).
			Padding(4, 8).AlignItems(ui.Center).Gap(4).Children(func() {
			flatTip(c, ui.Text(c, edit.tools.err).Role(ui.RoleStatus).Grow(1).MinWidth(0).MaxLines(2).
				FontSize(11).TextColor(c.Theme().Danger), edit.tools.err)
			iconButton(c, "close", "关闭附件提示", func() { edit.tools.err = ""; edit.input.Focus() }).
				OnBlur(func() { edit.input.CheckBlur(c) })
		})
	}
}
