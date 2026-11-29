package main

import (
	"bytes"
	"errors"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/nsdesk"
	"github.com/nsgo-dev/nsgo/core"
	"golang.org/x/image/bmp"
)

type noteAttachmentMode uint8

const (
	noteAttachmentAuto noteAttachmentMode = iota
	noteAttachmentImage
	noteAttachmentFile
)

type noteAttachment struct {
	image *notedoc.ImageAttrs
	file  NoteFile
}

func linkedNoteImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var header [512]byte
	n, _ := f.Read(header[:])
	switch http.DetectContentType(header[:n]) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

func storeNoteAttachments(s *Store, id string, mode noteAttachmentMode, paths []string, clipboard []byte) ([]noteAttachment, error) {
	var attachments []noteAttachment
	var result error
	addImage := func(data []byte, alt string) error {
		img, err := s.ImportNoteAsset(id, data)
		if err == nil {
			attachments = append(attachments, noteAttachment{image: &notedoc.ImageAttrs{Src: img.Source(), Alt: alt, Align: notedoc.AlignLeft}})
		}
		return err
	}
	if len(clipboard) > 0 {
		clipboard, err := noteClipboardImage(clipboard)
		if err != nil {
			return nil, err
		}
		err = addImage(clipboard, "剪贴板图片")
		return attachments, err
	}
	for _, path := range paths {
		if _, err := noteFileInfo(path); err != nil {
			result = errors.Join(result, err)
			continue
		}
		if mode == noteAttachmentImage || mode == noteAttachmentAuto && linkedNoteImage(path) {
			data, err := readBounded(path, maxImageBytes)
			if err == nil {
				err = addImage(data, filepath.Base(path))
			}
			result = errors.Join(result, err)
		} else {
			file, err := s.AddNoteFile(id, path)
			if err == nil {
				attachments = append(attachments, noteAttachment{file: file})
			}
			result = errors.Join(result, err)
		}
	}
	return attachments, result
}

// Windows may provide a DIB as BMP. Convert only clipboard images to a
// supported stored format, keeping the import limits before decoding.
func noteClipboardImage(data []byte) ([]byte, error) {
	if len(data) > maxImageBytes {
		return nil, errors.New("便签图片须在 20 MB 以内")
	}
	if !bytes.HasPrefix(data, []byte("BM")) {
		return data, nil
	}
	cfg, err := bmp.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return nil, errors.New("便签图片须在 4000 万像素以内")
	}
	im, err := bmp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, im); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (a *desktop) noteSessionLive(edit *noteEditSession) bool {
	if a.closing || a.closed || edit.discarded {
		return false
	}
	if a.notes.active == edit || a.notes.library == edit {
		return true
	}
	w := a.noteWindows.open[edit.node.noteIdentity()]
	return w != nil && w.edit == edit && !w.closing
}

func (a *desktop) chooseNoteAttachment(edit *noteEditSession, mode noteAttachmentMode) {
	if !a.noteSessionLive(edit) || edit.tools.busy || edit.tools.scope == nil {
		return
	}
	options := core.PickFilesOptions{Title: "插入文件链接", Multiple: true}
	if mode == noteAttachmentImage {
		options.Title = "插入图片"
		options.Types = []string{"png", "jpg", "jpeg", "webp", "gif"}
		options.TypesName = "图片"
	}
	edit.tools.busy = true
	apply := edit.input.AtSelection()
	edit.tools.scope.PickFiles(options, func(files []core.File, err error) {
		edit.tools.busy = false
		if !a.noteSessionLive(edit) {
			return
		}
		if err != nil {
			a.noteToolError(edit, "未能选择附件", err)
		}
		var paths []string
		for _, file := range files {
			paths = append(paths, file.Path)
		}
		if len(paths) == 0 {
			edit.input.Focus()
			return
		}
		a.insertNoteAttachments(edit, mode, paths, nil, apply)
	})
}

func (a *desktop) insertNoteAttachments(edit *noteEditSession, mode noteAttachmentMode, paths []string, data []byte, apply func(func(notedoc.State) notedoc.State) bool) {
	if !a.noteSessionLive(edit) || edit.tools.scope == nil || edit.tools.busy {
		return
	}
	if apply == nil {
		apply = edit.input.AtSelection()
	}
	edit.tools.busy = true
	edit.tools.err = ""
	// Reserve the ID before decoding so an attachment can be the first
	// content in either a quick note or a canvas note. Keep it off the
	// canvas until there is a document change.
	s, id, note := a.store, edit.node.noteIdentity(), edit.note
	if note.ID == "" {
		note = newNote(id, NoteContent{Color: edit.node.NoteColor, SkinOverride: edit.note.SkinOverride})
		if err := s.createNoteWithID(note); err != nil {
			edit.tools.busy = false
			a.noteToolError(edit, "附件未插入", err)
			return
		}
		edit.note, edit.node.NoteID = note, id
		edit.tools.provisional = true
	}
	scope := nsdesk.ApplicationScope()
	if scope == nil {
		scope = edit.tools.scope
	}
	go func() {
		attachments, err := storeNoteAttachments(s, id, mode, paths, data)
		scope.Post(func() {
			edit.tools.busy = false
			if !a.noteSessionLive(edit) {
				a.discardUnplacedNote(edit)
				return
			}
			if len(attachments) != 0 && !apply(func(state notedoc.State) notedoc.State {
				return insertNoteAttachmentBlocks(state, attachments)
			}) {
				err = errors.Join(err, errors.New("编辑位置已变化，请重新插入附件"))
			}
			if err != nil {
				a.discardUnplacedNote(edit)
				a.noteToolError(edit, "附件未全部插入", err)
			}
			edit.input.Focus()
			a.invalidateNoteTools(edit)
		})
	}()
}

func insertNoteAttachmentBlocks(state notedoc.State, attachments []noteAttachment) notedoc.State {
	for i, attachment := range attachments {
		if attachment.image != nil {
			state = state.InsertImage(*attachment.image)
		} else {
			if i > 0 && attachments[i-1].image == nil {
				state = state.Enter()
			}
			state = state.InsertFileLink(attachment.file.ID, attachment.file.Name)
		}
	}
	return state
}

func (a *desktop) discardUnplacedNote(edit *noteEditSession) {
	if edit.tools.busy || !edit.tools.provisional || !edit.placing {
		return
	}
	id := edit.note.ID
	if err := a.store.TrashNote(id, edit.note.Revision); err != nil {
		a.noteToolError(edit, "空便签未清除", err)
		return
	}
	n, err := a.store.Note(id)
	if err == nil {
		err = a.store.PurgeNote(id, n.Revision)
	}
	if err != nil {
		a.noteToolError(edit, "空便签未清除", err)
	}
	edit.note, edit.node.NoteID, edit.tools.provisional = Note{SkinOverride: edit.note.SkinOverride}, "", false
}
