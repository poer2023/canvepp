package main

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const noteAssetsDir = "note-assets"
const noteAssetColumns = "sha,file,mime,width,height,bytes,created_at"

type NoteAsset struct {
	SHA       string `json:"sha"`
	File      string `json:"file"`
	Mime      string `json:"mime"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"createdAt"`
}

func (a NoteAsset) Source() string { return "note-asset:" + a.File }

func noteAssetName(file string) (sha string, ok bool) {
	ext := filepath.Ext(file)
	switch ext {
	case ".png", ".jpg", ".webp", ".gif":
	default:
		return "", false
	}
	sha = strings.TrimSuffix(file, ext)
	_, err := hex.DecodeString(sha)
	return sha, len(sha) == 64 && err == nil && strings.ToLower(sha) == sha
}

func (s *Store) ImportNoteAsset(noteID string, data []byte) (NoteAsset, error) {
	if len(data) == 0 || len(data) > maxImageBytes {
		return NoteAsset{}, errors.New("便签图片须在 20 MB 以内")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return NoteAsset{}, err
	}
	ext := format
	if ext == "jpeg" {
		ext = "jpg"
	}
	a := NoteAsset{SHA: digest(data), Mime: "image/" + format, Width: cfg.Width, Height: cfg.Height,
		Bytes: int64(len(data)), CreatedAt: timestamp()}
	a.File = a.SHA + "." + ext
	if _, ok := noteAssetName(a.File); !ok || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return NoteAsset{}, errors.New("仅支持 4000 万像素以内的 PNG、JPEG、WebP、GIF")
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return NoteAsset{}, err
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	if err = s.activeNote(noteID); err != nil {
		return NoteAsset{}, err
	}
	folder := filepath.Join(s.Dir, noteAssetsDir)
	if err = os.MkdirAll(folder, 0700); err != nil {
		return NoteAsset{}, err
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return NoteAsset{}, err
	}
	defer root.Close()
	folderInfo, err := root.Lstat(noteAssetsDir)
	if err != nil {
		return NoteAsset{}, err
	}
	if !folderInfo.IsDir() {
		return NoteAsset{}, errors.New("便签图片目录无效")
	}
	rel := filepath.Join(noteAssetsDir, a.File)
	file, err := root.Open(rel)
	created := false
	if err == nil {
		old, readErr := readBoundedFile(file, maxImageBytes)
		file.Close()
		if readErr != nil || digest(old) != a.SHA {
			return NoteAsset{}, errors.New("便签图片内容校验失败")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return NoteAsset{}, err
	} else if err = atomicFile(filepath.Join(s.Dir, rel), data); err != nil {
		return NoteAsset{}, err
	} else {
		created = true
	}
	committed := false
	defer func() {
		if created && !committed {
			_ = root.Remove(rel)
		}
	}()
	tx, err := s.DB.Begin()
	if err != nil {
		return NoteAsset{}, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO note_assets("+noteAssetColumns+") VALUES(?,?,?,?,?,?,?) ON CONFLICT(sha) DO NOTHING",
		a.SHA, a.File, a.Mime, a.Width, a.Height, a.Bytes, a.CreatedAt); err != nil {
		return NoteAsset{}, err
	}
	if err = tx.QueryRow("SELECT created_at FROM note_assets WHERE sha=?", a.SHA).Scan(&a.CreatedAt); err != nil {
		return NoteAsset{}, err
	}
	if _, err = tx.Exec("INSERT INTO note_asset_refs VALUES(?,?) ON CONFLICT DO NOTHING", noteID, a.SHA); err != nil {
		return NoteAsset{}, err
	}
	if err = tx.Commit(); err != nil {
		return NoteAsset{}, err
	}
	committed = true
	return a, nil
}

// noteAsset resolves a source only through an attachment owned by the note.
func (s *Store) noteAsset(noteID, src string) (NoteAsset, error) {
	file, ok := strings.CutPrefix(src, "note-asset:")
	sha, valid := noteAssetName(file)
	if !ok || !valid {
		return NoteAsset{}, errors.New("无效便签图片引用")
	}
	var asset NoteAsset
	err := s.DB.QueryRow(`SELECT a.sha,a.file,a.mime,a.width,a.height,a.bytes,a.created_at
		FROM note_assets a JOIN note_asset_refs r ON r.sha=a.sha
		WHERE r.note_id=? AND a.sha=? AND a.file=?`, noteID, sha, file).
		Scan(&asset.SHA, &asset.File, &asset.Mime, &asset.Width, &asset.Height, &asset.Bytes, &asset.CreatedAt)
	return asset, err
}

// ReadNoteAsset verifies ownership and returns the content-addressed bytes.
func (s *Store) ReadNoteAsset(noteID, src string) ([]byte, error) {
	_, data, err := s.readOwnedNoteAsset(noteID, src)
	return data, err
}

func (s *Store) readOwnedNoteAsset(noteID, src string) (NoteAsset, []byte, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	asset, err := s.noteAsset(noteID, src)
	if err != nil {
		return NoteAsset{}, nil, err
	}
	data, err := s.readNoteAsset(asset.File, asset.SHA)
	return asset, data, err
}

func (s *Store) readNoteAsset(file, sha string) ([]byte, error) {
	if hash, ok := noteAssetName(file); !ok || hash != sha {
		return nil, errors.New("无效便签图片文件")
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.Join(noteAssetsDir, file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := readBoundedFile(f, maxImageBytes)
	if err != nil {
		return nil, err
	}
	if digest(b) != sha {
		return nil, errors.New("便签图片内容校验失败")
	}
	return b, nil
}

type NoteFile struct {
	ID         string `json:"id"`
	NoteID     string `json:"noteId"`
	Path       string `json:"-"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
	AddedAt    string `json:"addedAt"`
}

const noteFileColumns = "id,note_id,path,name,size,modified_at,added_at"

func (f NoteFile) Link() string { return "file-ref:" + f.ID }

func (s *Store) activeNote(id string) error {
	n, err := s.Note(id)
	if err != nil || n.DeletedAt != "" {
		return errNoteMissing
	}
	return nil
}

func noteFileInfo(path string) (NoteFile, error) {
	if !filepath.IsAbs(path) {
		return NoteFile{}, errors.New("便签文件链接必须使用绝对路径")
	}
	path = filepath.Clean(path)
	stat, err := os.Stat(path)
	if err != nil {
		return NoteFile{}, err
	}
	if !stat.Mode().IsRegular() {
		return NoteFile{}, errors.New("便签文件链接必须指向文件")
	}
	return NoteFile{Path: path, Name: filepath.Base(path), Size: stat.Size(), ModifiedAt: stat.ModTime().UTC().Format(time.RFC3339Nano)}, nil
}

func (s *Store) AddNoteFile(noteID, path string) (NoteFile, error) {
	f, err := noteFileInfo(path)
	if err != nil {
		return NoteFile{}, err
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	if err = s.activeNote(noteID); err != nil {
		return NoteFile{}, err
	}
	f.ID, f.NoteID, f.AddedAt = "file_"+uuid(), noteID, timestamp()
	_, err = s.DB.Exec("INSERT INTO note_files("+noteFileColumns+") VALUES(?,?,?,?,?,?,?)", f.ID, noteID, f.Path, f.Name, f.Size, f.ModifiedAt, f.AddedAt)
	return f, err
}

func noteFileRow(row interface{ Scan(...any) error }) (NoteFile, error) {
	var f NoteFile
	err := row.Scan(&f.ID, &f.NoteID, &f.Path, &f.Name, &f.Size, &f.ModifiedAt, &f.AddedAt)
	return f, err
}

func (s *Store) NoteFile(noteID, id string) (NoteFile, error) {
	return noteFileRow(s.DB.QueryRow("SELECT "+noteFileColumns+" FROM note_files WHERE note_id=? AND id=?", noteID, id))
}

func (s *Store) RelocateNoteFile(noteID, id, path string) (NoteFile, error) {
	f, err := noteFileInfo(path)
	if err != nil {
		return NoteFile{}, err
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	if err = s.activeNote(noteID); err != nil {
		return NoteFile{}, err
	}
	return noteFileRow(s.DB.QueryRow("UPDATE note_files SET path=?,name=?,size=?,modified_at=? WHERE note_id=? AND id=? RETURNING "+noteFileColumns,
		f.Path, f.Name, f.Size, f.ModifiedAt, noteID, id))
}

func cloneNoteAttachments(tx *sql.Tx, prior string, next *Note) error {
	if _, err := tx.Exec("INSERT INTO note_asset_refs(note_id,sha) SELECT ?,sha FROM note_asset_refs WHERE note_id=?", next.ID, prior); err != nil {
		return err
	}
	files, err := noteJSONRows(tx, "SELECT id,path FROM note_files WHERE note_id=?", prior)
	if err != nil {
		return err
	}
	body := next.Body
	for _, f := range files {
		id := "file_" + uuid()
		if _, err = tx.Exec(`INSERT INTO note_files(id,note_id,path,name,size,modified_at,added_at)
			SELECT ?,?,path,name,size,modified_at,added_at FROM note_files WHERE id=?`, id, next.ID, f.id); err != nil {
			return err
		}
		body = strings.ReplaceAll(body, "file-ref:"+f.id, "file-ref:"+id)
	}
	if body != next.Body {
		if err = validateNoteBody(body); err != nil {
			return err
		}
		next.Body = body
		_, err = tx.Exec("UPDATE notes SET body=? WHERE id=?", body, next.ID)
	}
	return err
}
