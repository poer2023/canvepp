package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/nsdesk"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type noteExportEntry struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	File      string   `json:"file"`
	Color     string   `json:"color"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
	Assets    []string `json:"assets,omitempty"`
}

func (a *desktop) exportLibraryNotes() {
	if a.closing || a.notesLibrary.export.busy {
		return
	}
	a.leaveNotesLibrary(func() {
		task := &a.notesLibrary.export
		*task = settingsTask{busy: true}
		go func() {
			paths, err := nsdesk.Dialog.Open(nsdesk.OpenDialogOptions{
				Parent: a.win, Title: "选择便签导出位置", Directory: true, CreateDirectories: true,
			})
			var result string
			var count int
			if err == nil && len(paths) > 0 {
				result, count, err = a.store.exportNotesMarkdown(paths[0])
			}
			a.publish(func() {
				*task = settingsTask{}
				if err != nil {
					task.message, task.failed = err.Error(), true
				} else if result != "" {
					a.pushNoticeAction(fmt.Sprintf("已导出 %d 张便签", count), "database", "显示导出文件夹", func() {
						nsdesk.Shell.ShowItemInFolder(result)
					})
				}
			})
		}()
	})
}

func (s *Store) exportNotesMarkdown(parent string) (result string, count int, err error) {
	notes, err := s.ListNotes("", false)
	if err != nil {
		return "", 0, err
	}
	dir, err := os.MkdirTemp(parent, "Canvepp-便签-")
	if err != nil {
		return "", 0, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	manifest := struct {
		SchemaVersion int               `json:"schemaVersion"`
		Notes         []noteExportEntry `json:"notes"`
	}{1, make([]noteExportEntry, 0, len(notes))}
	names := make(map[string]bool, len(notes))
	savedAssets := make(map[string]bool)
	for _, note := range notes {
		doc := notedoc.Parse(note.Body)
		title := note.Title
		if title == "" {
			// The visible text avoids embedding a link destination in the filename or index.
			title = noteName(doc.PlainText())
		}
		name := uniqueNoteExportFile(title, names)
		record := noteExportEntry{ID: note.ID, Title: title, File: name, Color: note.Color, CreatedAt: note.CreatedAt, UpdatedAt: note.UpdatedAt}
		sources := make(map[string]string)
		for i := range doc.Blocks {
			block := &doc.Blocks[i]
			for j := range block.Runs {
				run := &block.Runs[j]
				if isLocalNoteExportLink(run.Link) {
					run.Link = ""
				}
			}
			if block.Kind != notedoc.Image {
				continue
			}
			src := block.Image.Src
			if sources[src] != "" {
				continue
			}
			file, _ := strings.CutPrefix(src, "note-asset:")
			path := "assets/" + file
			if !savedAssets[path] {
				data, readErr := s.ReadNoteAsset(note.ID, src)
				if readErr != nil {
					return "", 0, fmt.Errorf("无法读取「%s」的图片：%w", title, readErr)
				}
				if err = os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
					return "", 0, err
				}
				if err = os.WriteFile(filepath.Join(dir, "assets", file), data, 0600); err != nil {
					return "", 0, err
				}
				savedAssets[path] = true
			}
			record.Assets = append(record.Assets, path)
			sources[src] = path
		}
		markdown := doc.ExportMarkdownWithImages(sources)
		if err = os.WriteFile(filepath.Join(dir, name), []byte(markdown+"\n"), 0600); err != nil {
			return "", 0, err
		}
		manifest.Notes = append(manifest.Notes, record)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", 0, err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), append(data, '\n'), 0600); err != nil {
		return "", 0, err
	}
	return dir, len(notes), nil
}

func isLocalNoteExportLink(link string) bool {
	link = strings.ToLower(strings.TrimSpace(link))
	return strings.HasPrefix(link, "file:") || strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") ||
		strings.HasPrefix(link, `\`) || len(link) >= 3 && link[1] == ':' && strings.ContainsRune("/\\", rune(link[2]))
}

func uniqueNoteExportFile(title string, names map[string]bool) string {
	base := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, title)
	base = strings.Trim(base, " .")
	if base == "" {
		base = "未命名便签"
	}
	stem, _, _ := strings.Cut(base, ".")
	stem = strings.TrimRight(strings.ToUpper(stem), " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		base = "_" + base
	default:
		if len(stem) > 3 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
			strings.Contains("123456789¹²³", stem[3:]) {
			base = "_" + base
		}
	}
	for len(base) > 200 {
		_, n := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-n]
	}
	base = strings.TrimRight(base, " .")
	fold := cases.Fold()
	for index := 1; ; index++ {
		file := base + ".md"
		if index > 1 {
			file = fmt.Sprintf("%s (%d).md", base, index)
		}
		key := fold.String(norm.NFKC.String(file))
		if !names[key] {
			names[key] = true
			return file
		}
	}
}
