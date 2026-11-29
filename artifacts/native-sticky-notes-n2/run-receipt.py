"""Exercise the native canvas input handler in a temporary QA build."""

import json
import os
from pathlib import Path
import subprocess
import tempfile


artifacts = Path(__file__).resolve().parent
native = artifacts.parent.parent / "native"
main = native / "main.go"
fixture = r'''
func seedNoteReceipt(store *Store) error {
	p := Project{ID: "n2-fixture", Name: "便签性能验收", SchemaVersion: 1, CreatedAt: timestamp(), UpdatedAt: timestamp()}
	for i := range 300 {
		at := Point{X: float64(24 + (i%20)*260), Y: float64(24 + (i/20)*220)}
		n := newNoteNode(p.ID, at, noteColors[i%len(noteColors)].Name)
		body := fmt.Sprintf("# 拍摄计划 %03d\n**保留**原图与 *RAW*\n- [x] 相机与电池\n- [ ] 整理 `shoot/raw`\n1. [参考路线](https://example.test)\n  - ~~旧机身~~\n日出前集合 👩‍💻", i+1)
		body += strings.Repeat("\n更多原始照片与拍摄记录，沿途标注注意事项。", 31)
		if err := n.setNoteBody(body); err != nil {
			return err
		}
		p.Graph.Nodes = append(p.Graph.Nodes, n)
	}
	if err := store.Save(p, nil); err != nil {
		return err
	}
	_, err := store.DB.Exec("INSERT INTO native_meta VALUES ('appearance','light'), ('restored_library','true'), ('assistant_hotkey','false')")
	return err
}

func runNoteReceipt(a *desktop, mode string) {
	ticker := time.NewTicker(17 * time.Millisecond)
	defer ticker.Stop()
	ready := make(chan bool, 1)
	for tries := 0; ; tries++ {
		<-ticker.C
		a.win.Update(func() {
			warm := len(a.editor.noteLayouts) == 300
			for _, entry := range a.editor.noteLayouts {
				warm = warm && entry.layout != nil
			}
			ready <- warm
		})
		if <-ready {
			break
		}
		if tries >= 180 {
			log.Fatal("fixture did not lay out 300 notes at fit zoom")
		}
	}
	var down ui.InputEvent
	var fit Viewport
	a.win.Update(func() {
		clear(a.frameTimes)
		fit = a.editor.View
		log.Printf("N-2 %s: %d notes fitted to %.0fx%.0f at %f zoom, pixel ratio %f", mode,
			len(a.editor.noteLayouts), a.canvasW, a.canvasH, fit.Zoom, a.pixelRatio)
		n := a.editor.Project.Graph.Nodes[0]
		down = ui.InputEvent{Kind: ui.InputPointerDown, X: float32(fit.X + (n.Position.X+120)*fit.Zoom), Y: float32(fit.Y + (n.Position.Y+100)*fit.Zoom)}
		if mode == "drag" {
			a.canvasInput(down)
		}
	})
	for i := range 180 {
		<-ticker.C
		a.win.Update(func() {
			if mode == "drag" {
				move := down
				move.Kind = ui.InputPointerMove
				move.X += float32(i%20) * .6
				a.canvasInput(move)
				return
			}
			scale := float32(1.008)
			if i%2 == 1 {
				scale = float32(fit.Zoom / a.editor.View.Zoom)
			}
			a.canvasInput(ui.InputEvent{Kind: ui.InputZoom, X: float32(a.canvasW/2), Y: float32(a.canvasH/2), Scale: scale})
		})
	}
	<-ticker.C
	a.win.Update(func() {
		if mode == "drag" {
			down.Kind = ui.InputPointerUp
			a.canvasInput(down)
		}
	})
	<-ticker.C
	a.win.Update(func() {
		a.exitFromTray = true
		a.win.Close()
	})
}
'''

with tempfile.TemporaryDirectory(prefix="canvepp-n2-receipt-") as scratch:
    root = Path(scratch)
    source = main.read_text()
    edits = (
        ("os.UserConfigDir()", 'filepath.Abs(os.Getenv("CANVEPP_N2_FIXTURE_ROOT"))'),
        ("\t\tregisterSpatialFonts()", "\t\tif err := seedNoteReceipt(store); err != nil { log.Fatal(err) }\n\t\tregisterSpatialFonts()"),
        ("\n\t}, append(pinterestNativeOptions()", '\n\t\tgo runNoteReceipt(a, os.Getenv("CANVEPP_N2_RECEIPT_MODE"))\n\t}, append(pinterestNativeOptions()'),
    )
    for old, new in edits:
        if source.count(old) != 1:
            raise RuntimeError(f"Cannot apply QA overlay at {old!r}")
        source = source.replace(old, new)
    overlay_main = root / "main.go"
    overlay_main.write_text(source + fixture)
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(main): str(overlay_main)}}))
    binary = root / "CanveppN2QA"
    linker = "-X github.com/nsgo-dev/nsgo/core.appID=app.canvepp.native.n2qa -X github.com/nsgo-dev/nsgo/core.appName=CanveppN2QA"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-ldflags", linker, "-o", str(binary), "."], cwd=native, check=True)
    for mode in ("drag", "zoom"):
        env = dict(os.environ, CANVEPP_N2_FIXTURE_ROOT=str(root), CANVEPP_N2_RECEIPT_MODE=mode)
        result = artifacts / f"receipt-{mode}.json"
        with (artifacts / f"receipt-{mode}.txt").open("w") as log:
            subprocess.run([str(binary), "--data-dir", str(root / mode), "--receipt", str(result), "--window-size", "1440x900"], env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=60)
        receipt = json.loads(result.read_text())
        print(mode, {k: receipt[k] for k in ("canvasCards", "zoom", "paintSamples", "paintCPU_p95_ms")}, flush=True)
        if receipt["canvasCards"] != 300 or receipt["paintSamples"] < 160 or receipt["paintCPU_p95_ms"] > 4:
            raise SystemExit(f"{mode}: the 300-note performance gate failed")
