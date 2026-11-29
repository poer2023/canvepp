"""Measure and verify native note windows in a temporary macOS library."""

import json
from pathlib import Path
import subprocess
import tempfile

artifacts = Path(__file__).resolve().parent
native = artifacts.parent.parent / "native"
main = native / "main.go"
fixture = r'''
func seedNoteWindowReceipt(store *Store) error {
	p := Project{ID: "w1-fixture", Name: "便签窗口验收", SchemaVersion: 1, CreatedAt: timestamp(), UpdatedAt: timestamp()}
	for i := range maxNoteWindows {
		n := newNoteNode(p.ID, Point{X: float64(i%4) * 260, Y: float64(i/4) * 230}, noteColors[i%len(noteColors)].Name)
		body := fmt.Sprintf("# 拍摄计划 %02d\n- [ ] 检查电池\n- [x] 整理照片", i+1)
		body += strings.Repeat("\n保留原图并备注拍摄地点与光线。", 40)
		if err := n.setNoteBody(body); err != nil {
			return err
		}
		p.Graph.Nodes = append(p.Graph.Nodes, n)
	}
	if err := store.Save(p, nil); err != nil {
		return err
	}
	for i, n := range p.Graph.Nodes {
		row := NoteWindow{NodeID: n.ID, X: 80 + float64(12*i), Y: 92 + float64(12*i), Width: 240, Height: 200, Open: true, Pinned: true}
		if err := store.SaveNoteWindow(row); err != nil {
			return err
		}
	}
	_, err := store.DB.Exec("INSERT INTO native_meta VALUES ('restored_library','true'), ('assistant_hotkey','false')")
	return err
}

func runNoteWindowReceipt(a *desktop, phase string, requestQuit func()) {
	check := func(test func() error) {
		result := make(chan error, 1)
		a.win.Update(func() { result <- test() })
		select {
		case err := <-result:
			if err != nil {
				log.Fatal(err)
			}
		case <-time.After(8 * time.Second):
			log.Fatal("timed out waiting for the native window")
		}
	}
	check(func() error { a.win.Show(); return nil })
	time.Sleep(500 * time.Millisecond)
	check(func() error {
		if a.paintCount == 0 {
			return fmt.Errorf("main window did not paint")
		}
		a.restoreNoteWindows()
		return nil
	})
	time.Sleep(500 * time.Millisecond)
	var firstID string
	check(func() error {
		firstID = a.editor.Project.Graph.Nodes[0].ID
		if len(a.noteWindows.open) != maxNoteWindows {
			return fmt.Errorf("expected %d live windows, got %d", maxNoteWindows, len(a.noteWindows.open))
		}
		for id, w := range a.noteWindows.open {
			if !w.win.IsVisible() || w.win.NativeHandle() == 0 {
				return fmt.Errorf("window %s was not realized", id)
			}
			log.Printf("live note window %s frame=%+v", id, w.win.Frame())
		}
		return nil
	})
	wantFrame := core.WindowFrame{X: 136, Y: 94, Width: 358, Height: 261, Move: true}
	compare := func() error {
		got := a.noteWindows.open[firstID].win.Frame()
		if got != wantFrame {
			return fmt.Errorf("window frame drifted: got %+v, want %+v", got, wantFrame)
		}
		return nil
	}
	if phase == "initial" {
		check(func() error { a.noteWindows.open[firstID].win.SetFrame(wantFrame); return nil })
		time.Sleep(500 * time.Millisecond)
		check(compare)
		for range 2 {
			check(func() error {
				a.CloseNoteWindow(firstID)
				if a.IsNoteWindowOpen(firstID) {
					return fmt.Errorf("note window did not close")
				}
				return a.openNoteWindow(a.editor, *a.editor.Node(firstID), false)
			})
			time.Sleep(500 * time.Millisecond)
			check(compare)
		}
		log.Print("two close/reopen cycles retained the exact native frame")
		check(func() error { a.win.Close(); return nil })
		check(func() error {
			if a.win.IsVisible() || len(a.noteWindows.open) != maxNoteWindows {
				return fmt.Errorf("main window close did not preserve the note windows")
			}
			a.noteSessionChanged(a.noteWindows.open[firstID].edit, "主窗口关闭后写入")
			return nil
		})
		log.Print("main window closed with all notes still open; edited one before quitting")
	} else {
		check(compare)
		check(func() error {
			if a.editor.Node(firstID).Config.Text != "主窗口关闭后写入" {
				return fmt.Errorf("quit did not save the floating draft")
			}
			return nil
		})
		log.Print("restart restored the exact native frame and the last edited body")
	}
	a.win.Update(requestQuit)
}
'''

with tempfile.TemporaryDirectory(prefix="canvepp-w1-receipt-") as scratch:
    root = Path(scratch)
    original = main.read_text()
    overlay_main = root / "main.go"
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(main): str(overlay_main)}}))
    binary = root / "CanveppW1QA"
    with (artifacts / "receipt-native.txt").open("w") as log:
        for phase in ("initial", "restart"):
            source = original
            edits = [
                ("os.UserConfigDir()", f"noteReceiptConfigDir({json.dumps(str(root))})"),
                ("Title: title, Width: max(1000, width)", "Title: title, Hidden: true, Width: max(1000, width)"),
                ("\t\ta.restoreNoteWindows()", f'\t\tgo runNoteWindowReceipt(a, "{phase}", requestQuit)'),
            ]
            if phase == "initial":
                edits.append(("\t\tregisterSpatialFonts()", "\t\tif err := seedNoteWindowReceipt(store); err != nil { log.Fatal(err) }\n\t\tregisterSpatialFonts()"))
            for old, new in edits:
                if source.count(old) != 1:
                    raise RuntimeError(f"Cannot apply QA overlay at {old!r}")
                source = source.replace(old, new)
            overlay_main.write_text(source + fixture + '\nfunc noteReceiptConfigDir(dir string) (string, error) { return filepath.Abs(dir) }\n')
            linker = "-X github.com/nsgo-dev/nsgo/core.appID=app.canvepp.native.w1qa -X github.com/nsgo-dev/nsgo/core.appName=CanveppW1QA"
            subprocess.run(["go", "build", "-overlay", str(overlay), "-ldflags", linker, "-o", str(binary), "."], cwd=native, check=True, stdout=log, stderr=subprocess.STDOUT)
            result = artifacts / f"receipt-{phase}.json"
            subprocess.run([str(binary), "--data-dir", str(root / "library"), "--receipt", str(result), "--window-size", "1000x680"], start_new_session=True, check=True, timeout=45, stdout=log, stderr=subprocess.STDOUT)
            receipt = json.loads(result.read_text())["noteWindows"]
            if receipt["open"] != 12 or receipt.get("residentDeltaBytes", 0) <= 0:
                raise SystemExit(f"{phase}: invalid memory receipt {receipt}")
            print(phase, receipt, flush=True)
