package main

import (
	"bytes"
	"errors"
	"image"
	"path/filepath"
	"runtime"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

type noteOriginalImage struct {
	asset   Asset
	bitmap  *ui.Bitmap
	view    Viewport
	drag    Point
	panning bool
	restore func()
}

func (a *desktop) noteImageReporter(edit *noteEditSession) func(error) {
	return func(err error) {
		if edit != nil {
			a.noteToolError(edit, "便签图片", err)
		} else {
			a.message(err.Error())
		}
	}
}

func (s *Store) noteImageFile(asset NoteAsset) (string, error) {
	root, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, noteAssetsDir, asset.File)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if resolved != path {
		return "", errors.New("便签图片文件位置已变化")
	}
	return resolved, nil
}

func (a *desktop) noteImageMenu(m *ui.Menu, scope *core.Scope, noteID string, attrs notedoc.ImageAttrs, edit *noteEditSession) {
	if m.Item("查看大图").Chosen() {
		a.openNoteImage(scope, noteID, attrs, edit)
	}
	revealLabel := "在访达中显示"
	if runtime.GOOS == "windows" {
		revealLabel = "在资源管理器中显示"
	}
	open := m.Item("用默认应用打开").Chosen()
	reveal := m.Item(revealLabel).Chosen()
	copyImage := m.Item("复制图片").Chosen()
	if scope == nil || !(open || reveal || copyImage) || a.store == nil || a.closing || a.closed {
		return
	}
	report := a.noteImageReporter(edit)
	store := a.store
	go func() {
		asset, data, err := store.readOwnedNoteAsset(noteID, attrs.Src)
		var path string
		if err == nil && !copyImage {
			path, err = store.noteImageFile(asset)
		}
		if err == nil && open {
			err = nsdesk.OpenPath(path)
		}
		scope.Post(func() {
			if a.closing || a.closed {
				return
			}
			if err != nil {
				report(err)
			} else if reveal {
				scope.RevealFile(path, func(err error) {
					if err != nil {
						report(err)
					}
				})
			} else if copyImage {
				scope.SetClipboardImage(data)
			}
		})
	}()
}

func (a *desktop) openNoteImage(scope *core.Scope, noteID string, attrs notedoc.ImageAttrs, edit *noteEditSession) {
	if scope == nil || a.store == nil || a.closing || a.closed || a.previewOpen || a.notePreviewLoading {
		return
	}
	a.notePreviewLoading = true
	previous := core.FocusedRef(scope)
	var floating *floatingNote
	if edit != nil {
		edit.tools.previewing = true
		if w := a.noteWindows.open[noteID]; w != nil && w.edit == edit {
			floating = w
		}
	}
	restore := func() {
		if edit != nil {
			edit.tools.previewing = false
		}
		scope.AfterFunc(time.Millisecond, func() {
			if previous != nil {
				previous.Focus()
			} else if edit != nil && floating == nil && a.notes.active == edit {
				edit.input.Focus()
			}
		})
	}
	store := a.store
	report := a.noteImageReporter(edit)
	// Deliver through the application scope so disposal of the originating
	// editor while decoding cannot leave the loading gate set.
	dispatch := nsdesk.ApplicationScope()
	if dispatch == nil {
		dispatch = scope
	}
	go func() {
		meta, data, err := store.readOwnedNoteAsset(noteID, attrs.Src)
		var bitmap *ui.Bitmap
		if err == nil {
			var decoded image.Image
			decoded, _, err = image.Decode(bytes.NewReader(data))
			if err == nil {
				bitmap = ui.NewBitmap(decoded)
			}
		}
		dispatch.Post(func() {
			a.notePreviewLoading = false
			if a.closing || a.closed || edit != nil && !a.noteSessionLive(edit) {
				if edit != nil {
					edit.tools.previewing = false
				}
				return
			}
			if err != nil {
				restore()
				report(err)
				return
			}
			name := attrs.Alt
			if name == "" {
				name = "便签图片"
			}
			preview := &noteOriginalImage{
				asset:  Asset{Name: name, Width: meta.Width, Height: meta.Height, Bytes: meta.Bytes},
				bitmap: bitmap, restore: restore,
			}
			if floating != nil && floating.win != nil && !floating.win.IsDestroyed() {
				a.showFloatingNoteImage(floating.win, floating.record.Pinned, preview)
				return
			}
			if a.previewOpen {
				restore()
				return
			}
			a.notePreview, a.previewOpen = preview, true
			if a.notePreviewRedraw != nil {
				a.notePreviewRedraw()
			}
		})
	}()
}

func (a *desktop) showFloatingNoteImage(owner *nsdesk.Window, pinned bool, preview *noteOriginalImage) {
	var win *nsdesk.Window
	close := func() { win.Close() }
	win = nsdesk.NewWindow(nsdesk.WindowOptions{
		Title: "查看原图", Width: 860, Height: 640, MinWidth: 320, MinHeight: 240, SkipTaskbar: true, AlwaysOnTop: pinned,
		Content: func(c *ui.Context) {
			c.SetTheme(workspaceTheme(c, a.appearance))
			c.OnShortcut(0, ui.KeyEscape, close)
			ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
				preview.content(c, close)
			})
		},
	})
	win.OnClosed(func() {
		if !a.closing && !a.closed && !owner.IsDestroyed() {
			owner.Focus()
		}
		preview.restore()
	})
}

func (p *noteOriginalImage) content(c *ui.Context, close func()) {
	originalImagePreview(c, p.asset, &p.view, &p.panning, &p.drag, close, nil, func(key ui.Key) bool {
		if key != ui.KeyEscape {
			return false
		}
		close()
		return true
	}, func() *ui.Bitmap { return p.bitmap }).AutoFocus()
}

func (a *desktop) closeNoteImagePreview() {
	preview := a.notePreview
	a.previewOpen, a.notePreview = false, nil
	if preview != nil {
		preview.restore()
	}
}

func (a *desktop) noteImagePreviewModal(c *ui.Context) {
	preview := a.notePreview
	w, h := c.Size()
	close := a.closeNoteImagePreview
	ui.DialogBase(c, &a.previewOpen, close, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .6))
		panel.Size(w-40, h-40).Padding(0).Radius(10).Clip().Background(c.Theme().Background).Gap(0).Label("查看原图")
		preview.content(c, close)
	})
}
