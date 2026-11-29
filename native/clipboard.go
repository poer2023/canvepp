package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/nsdesk"
)

const cardPrefix = "CANVEPP_NATIVE_V1\n"

func clipboardCardItem(clip Clipboard) nsdesk.CardClipboard {
	graph := encode(clip)
	text := cardPrefix + string(graph)
	if len(clip.Nodes) == 1 {
		n := clip.Nodes[0]
		switch {
		case n.isNote():
			text = notedoc.Parse(n.Config.Text).ExportMarkdown()
		case n.isText():
			text = n.Config.Text
		}
	}
	return nsdesk.CardClipboard{Text: text, Graph: graph}
}

func (a *desktop) copySelection() {
	if a.editor == nil {
		return
	}
	clip := a.editor.Copy()
	if len(clip.Nodes) == 0 {
		return
	}
	item := clipboardCardItem(clip)
	sequence, err := nsdesk.Clipboard.WriteCards(item, 0)
	if err != nil {
		a.message(err.Error())
		return
	}
	if len(clip.Nodes) == 1 {
		switch n := clip.Nodes[0]; {
		case n.isNote():
			a.message("已复制便签")
			return
		case n.isText():
			a.message("已复制文字")
			return
		}
	}
	a.message("已复制选中内容")
	if sequence == 0 || len(clip.Nodes) != 1 {
		return
	}
	asset, ok := a.editor.Assets[clip.Nodes[0].Asset]
	if !ok {
		return
	}
	go func() {
		path, err := a.store.AssetPath(asset)
		if err != nil {
			return
		}
		data, err := readBounded(path, maxStoredImageBytes)
		if err != nil || digest(data) != asset.SHA {
			return
		}
		if asset.Mime != "image/png" {
			bitmap, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return
			}
			var buffer bytes.Buffer
			if png.Encode(&buffer, bitmap) != nil {
				return
			}
			data = buffer.Bytes()
		}
		a.publish(func() {
			item.Image = data
			_, _ = nsdesk.Clipboard.WriteCards(item, sequence)
		})
	}()
}

func (a *desktop) paste() {
	a.pasteFromClipboard(nsdesk.Clipboard)
}

type canvasPasteSource interface {
	ReadCards() []byte
	ReadText(func(string))
	ReadFiles(func([]string))
	ReadImage(func([]byte, error))
}

func (a *desktop) pasteFromClipboard(clipboard canvasPasteSource) {
	if a.editor == nil {
		return
	}
	target := a.editor
	valid := func() bool { return a.editor == target && !a.closing }
	if a.pasteCards(clipboard.ReadCards()) {
		return
	}
	clipboard.ReadText(func(text string) {
		if !valid() {
			return
		}
		if raw, found := strings.CutPrefix(text, cardPrefix); found && a.pasteCards([]byte(raw)) {
			return
		}
		if pin := strings.TrimSpace(text); len(pin) <= 8192 && (validPinPage(pin) || pinImageURL(pin)) {
			a.importBrowserPin(target, a.center(), browserPin(map[string]string{"text/plain": pin}))
			return
		}
		clipboard.ReadFiles(func(paths []string) {
			if !valid() {
				return
			}
			if len(paths) != 0 {
				a.importFiles(paths, a.center())
				return
			}
			clipboard.ReadImage(func(raw []byte, err error) {
				if !valid() {
					return
				}
				if len(raw) == 0 {
					switch {
					case err != nil:
						a.message("无法读取剪贴板图片")
					case text != "":
						a.pasteTextAsNote(text)
					default:
						a.message("剪贴板中没有可粘贴的内容")
					}
					if a.win != nil {
						a.win.Invalidate()
					}
					return
				}
				at := a.center()
				go func() {
					node := newNode(target.Project.ID, at)
					asset, err := a.store.ImportImage(raw, target.Project.ID, node.ID, "剪贴板图片.png", "import", "", nil)
					a.publish(func() {
						if err != nil {
							a.message(err.Error())
							return
						}
						target.Assets[asset.ID] = asset
						node.Asset, node.Name = asset.ID, asset.Name
						target.AddNamed([]Node{node}, nil, "导入")
						a.draftKey = ""
					})
				}()
			})
		})
	})
}

func (a *desktop) pasteTextAsNote(text string) {
	if err := validateNoteBody(text); err != nil {
		a.message(err.Error())
		return
	}
	e := a.editor
	if e.Project.DeletedAt != "" {
		return
	}
	at := a.noteInsertionPoint(false)
	size := currentNoteSize()
	at.X -= size.X / 2
	at.Y -= size.Y / 2
	n := newNoteNode(e.Project.ID, at, a.notes.color)
	n.Config.Text = notedoc.FromPlainText(text).Markdown()
	if err := e.AddNamed([]Node{n}, nil, "粘贴"); err != nil {
		a.message(err.Error())
		return
	}
	a.draftKey = ""
}

func (a *desktop) pasteCards(raw []byte) bool {
	if len(raw) == 0 || len(raw) >= 4<<20 {
		return false
	}
	var clip Clipboard
	if json.Unmarshal(raw, &clip) != nil {
		return false
	}
	if clip.ProjectID != a.editor.Project.ID {
		a.pasteAcrossCanvases(clip)
		return true
	}
	if err := a.editor.Paste(clip, a.center()); err != nil {
		a.message(err.Error())
	}
	a.draftKey = ""
	if a.win != nil {
		a.win.Invalidate()
	}
	return true
}

func (a *desktop) pasteAcrossCanvases(clip Clipboard) {
	source := a.editors[clip.ProjectID]
	if source == nil {
		a.message("原画布不可用，请改为复制原图")
		return
	}
	// Validate before writing anything. Use a throwaway model so failed input
	// cannot alter the current canvas or its undo history.
	check := newEditor(Project{ID: clip.ProjectID}, nil, nil)
	check.Assets = source.Assets
	if err := check.Paste(clip, Point{}); err != nil {
		a.message(err.Error())
		return
	}
	target, at := a.editor, a.center()
	if len(target.Project.Graph.Nodes)+len(clip.Nodes) > target.Project.nodeLimit() {
		a.message("画布项目数量超过限制")
		return
	}
	assets := []Asset{}
	for _, n := range clip.Nodes {
		if asset, ok := source.Assets[n.Asset]; ok {
			assets = append(assets, asset)
		}
	}
	paste := func(mapped map[string]Asset) {
		for i := range clip.Nodes {
			if asset, ok := mapped[clip.Nodes[i].Asset]; ok {
				target.Assets[asset.ID] = asset
				clip.Nodes[i].Asset = asset.ID
			}
		}
		clip.ProjectID = target.Project.ID
		if err := target.Paste(clip, at); err != nil {
			a.message(err.Error())
		}
		a.draftKey = ""
	}
	if len(assets) == 0 {
		paste(nil)
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	go func() {
		mapped, err := a.store.CloneAssets(assets, target.Project.ID)
		a.publish(func() {
			if err != nil {
				a.message(err.Error())
				return
			}
			paste(mapped)
		})
	}()
}
func (s *Store) CloneAssets(assets []Asset, project string) (map[string]Asset, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	mapped := map[string]Asset{}
	for _, src := range assets {
		if _, ok := mapped[src.ID]; ok {
			continue
		}
		path, err := s.AssetPath(src)
		if err != nil {
			return nil, err
		}
		b, err := readBounded(path, maxStoredImageBytes)
		if err != nil {
			return nil, err
		}
		if digest(b) != src.SHA {
			return nil, errors.New("原图校验失败")
		}
		asset := src
		asset.ID = uuid()
		asset.AssetID = uuid()
		asset.ProjectID = project
		asset.NodeID = ""
		asset.Parents = []string{src.ID}
		if _, err = tx.Exec("INSERT INTO assets VALUES(?,?,?,?)", asset.ID, project, string(encode(asset)), asset.File); err != nil {
			return nil, err
		}
		mapped[src.ID] = asset
	}
	return mapped, tx.Commit()
}
