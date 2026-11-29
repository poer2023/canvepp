package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
)

func copySnapshotNoteAssets(snapshot *sql.DB, source, dest string) error {
	var exists int
	if err := snapshot.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='note_assets'").Scan(&exists); err != nil || exists == 0 {
		return err
	}
	rows, err := snapshot.Query("SELECT sha,file FROM note_assets")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sha, file string
		if err = rows.Scan(&sha, &file); err != nil {
			return err
		}
		if _, err = copyNoteAsset(source, dest, sha, file); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyNoteAsset(source, dest, sha, file string) (string, error) {
	if hash, ok := noteAssetName(file); !ok || hash != sha {
		return "", errors.New("备份的便签图片路径无效")
	}
	if err := os.MkdirAll(filepath.Join(dest, noteAssetsDir), 0700); err != nil {
		return "", err
	}
	return copyLibraryFile(source, dest, filepath.Join(noteAssetsDir, file), sha, maxImageBytes)
}

// Merging a pre-global library uses a private SQLite copy. The source can be
// a read-only backup or an earlier app's working library.
func normalizeLibraryNotes(db *sql.DB) (*sql.DB, func(), error) {
	var exists int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='notes'").Scan(&exists); err != nil || exists != 0 {
		return db, func() {}, err
	}
	dir, err := os.MkdirTemp("", "canvepp-note-migration-")
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, "canvepp.sqlite")
	if _, err = db.Exec("VACUUM INTO ?", path); err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	store, err := openStore(dir)
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	return store.DB, func() { _ = store.Close(); _ = os.RemoveAll(dir) }, nil
}

func mergeLibraryNotes(src, dst *sql.Tx, source, dest string, created *[]string) (added []Note, skipped int, err error) {
	rows, err := src.Query("SELECT " + noteColumns + " FROM notes")
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		n, err := noteRow(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		exists := noteExists(dst, n.ID)
		if exists == nil {
			skipped++
			continue
		}
		if !errors.Is(exists, errNoteMissing) {
			rows.Close()
			return nil, 0, exists
		}
		if err = insertNote(dst, n, false); err != nil {
			rows.Close()
			return nil, 0, err
		}
		added = append(added, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	for _, n := range added {
		if err = mergeNoteRelations(src, dst, n.ID, source, dest, created); err != nil {
			return nil, 0, err
		}
	}
	return added, skipped, nil
}

func mergeNoteRelations(src, dst *sql.Tx, id, source, dest string, created *[]string) error {
	rows, err := src.Query(`SELECT a.`+`sha,file,mime,width,height,bytes,created_at FROM note_asset_refs r
		JOIN note_assets a ON a.sha=r.sha WHERE r.note_id=?`, id)
	if err != nil {
		return err
	}
	err = func() error {
		defer rows.Close()
		for rows.Next() {
			var a NoteAsset
			if err := rows.Scan(&a.SHA, &a.File, &a.Mime, &a.Width, &a.Height, &a.Bytes, &a.CreatedAt); err != nil {
				return err
			}
			path, err := copyNoteAsset(source, dest, a.SHA, a.File)
			if err != nil {
				return err
			}
			if path != "" {
				*created = append(*created, path)
			}
			if _, err = dst.Exec("INSERT OR IGNORE INTO note_assets VALUES(?,?,?,?,?,?,?)", a.SHA, a.File, a.Mime, a.Width, a.Height, a.Bytes, a.CreatedAt); err != nil {
				return err
			}
			if _, err = dst.Exec("INSERT INTO note_asset_refs VALUES(?,?)", id, a.SHA); err != nil {
				return err
			}
		}
		return rows.Err()
	}()
	if err != nil {
		return err
	}
	for _, table := range []struct {
		name, columns, marks string
		count                int
	}{
		{"note_files", noteFileColumns, "?,?,?,?,?,?,?", 7},
		{"note_windows", "note_id,x,y,width,height,pinned,open", "?,?,?,?,?,?,?", 7},
		{"note_drafts", "note_id,body,updated_at", "?,?,?", 3},
	} {
		rows, err := src.Query("SELECT "+table.columns+" FROM "+table.name+" WHERE note_id=?", id)
		if err != nil {
			return err
		}
		err = func() error {
			defer rows.Close()
			for rows.Next() {
				values, pointers := make([]any, table.count), make([]any, table.count)
				for i := range values {
					pointers[i] = &values[i]
				}
				if err := rows.Scan(pointers...); err != nil {
					return err
				}
				if _, err := dst.Exec("INSERT INTO "+table.name+"("+table.columns+") VALUES("+table.marks+")", values...); err != nil {
					return err
				}
			}
			return rows.Err()
		}()
		if err != nil {
			return err
		}
	}
	return nil
}
