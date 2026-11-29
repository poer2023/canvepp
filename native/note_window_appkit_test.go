//go:build darwin && cgo && canvepp_note_window_test

package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/ebitengine/purego/objc"
)

const noteWindowTestChild = "CANVEPP_NOTE_WINDOW_TEST_CHILD"

func init() {
	if os.Getenv(noteWindowTestChild) != "1" {
		return
	}
	// AppKit's own event loop needs the main thread in this test subprocess.
	if len(os.Args) != 3 || os.Args[1] != "--data-dir" {
		log.Fatal("native window test requires an isolated --data-dir")
	}
	runNoteWindowAppKitTest(os.Args[2])
	os.Exit(0)
}

func TestNativeNoteWindowSurvivesTriggerDisposal(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	note, err := f.store.CreateNote(NoteContent{Body: "G-1 native floating note"})
	if err != nil {
		t.Fatal(err)
	}
	card, err := f.e.PlaceNote(note.ID, Point{40, 50})
	if err != nil || card.ID == card.NoteID {
		t.Fatal("fixture requires two distinct identities", card, err)
	}
	if err := f.a.saves.Flush(); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--data-dir", f.store.Dir)
	cmd.Env = append(os.Environ(), noteWindowTestChild+"=1")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "the pinned AppKit window survived") {
		t.Fatalf("native note window: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

func runNoteWindowAppKitTest(dir string) {
	if err := pinterestAcceptanceDataDir(dir); err != nil {
		log.Fatal(err)
	}
	nsdesk.Run("Canvepp F-1 "+digest([]byte(dir))[:16], func() {
		store, err := openStore(dir)
		if err != nil {
			log.Fatal(err)
		}
		scope := nsdesk.ApplicationScope()
		scope.Cleanup(func() { _ = store.Close() })
		a, err := newDesktop(store)
		if err != nil {
			log.Fatal(err)
		}
		a.win = nsdesk.NewWindow(nsdesk.WindowOptions{
			Title: "Canvepp F-1 Test", Width: 1000, Height: 680, Hidden: true,
			Content: ui.View(func(*ui.Context) {}),
		})
		node := a.editor.Project.Graph.Nodes[0]
		frame := NoteWindow{NoteID: node.NoteID, X: 124, Y: 80, Width: 240, Height: 200, Pinned: true}
		if err := a.persistNoteWindow(frame); err != nil {
			log.Fatal(err)
		}
		_, err = store.DB.Exec(`CREATE TABLE first_open_note_frame(x REAL, y REAL);
			CREATE TRIGGER capture_note_window_open AFTER UPDATE OF open ON note_windows WHEN NEW.open AND NOT OLD.open
			BEGIN INSERT INTO first_open_note_frame VALUES(NEW.x, NEW.y); END;`)
		if err != nil {
			log.Fatal(err)
		}
		trigger := scope.Child()
		trigger.Run(func() { err = a.openNoteWindow(a.editor, node, false) })
		if err != nil {
			log.Fatal(err)
		}
		trigger.Dispose()

		deadline := scope.Now().Add(5 * time.Second)
		var check func()
		check = func() {
			if w := a.noteWindows.open[node.NoteID]; w != nil {
				window := objc.ID(w.win.NativeHandle())
				if window != 0 && objc.Send[bool](window, objc.RegisterName("isVisible")) &&
					objc.Send[int](window, objc.RegisterName("windowNumber")) > 0 &&
					objc.Send[int](window, objc.RegisterName("level")) > 0 && a.IsNoteWindowOpen(node.NoteID) {
					records, err := store.NoteWindows()
					if err != nil || len(records) != 1 || !records[0].Open {
						log.Fatalf("visible AppKit window has no matching saved state: %v %v", records, err)
					}
					var x, y float64
					if err := store.DB.QueryRow("SELECT x, y FROM first_open_note_frame").Scan(&x, &y); err != nil || x != frame.X || y != frame.Y {
						log.Fatalf("opening overwrote the saved position: (%g, %g), want (%g, %g): %v", x, y, frame.X, frame.Y, err)
					}
					log.Print("the pinned AppKit window survived disposal of its trigger scope")
					a.closed = true
					a.removeNoteWindow(w)
					nsdesk.Quit()
					return
				}
			}
			if !scope.Now().Before(deadline) {
				log.Fatal("no visible note NSWindow after disposing the trigger scope")
			}
			scope.AfterFunc(20*time.Millisecond, check)
		}
		scope.AfterFunc(20*time.Millisecond, check)
	})
}
