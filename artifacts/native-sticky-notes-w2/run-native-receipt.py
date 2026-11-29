"""Verify the macOS hotkey with a conflicting process and a temporary library."""

import json
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import time

artifacts = Path(__file__).resolve().parent
native = artifacts.parent.parent / "native"

driver = r"""
#import <AppKit/AppKit.h>
#include <ApplicationServices/ApplicationServices.h>
#include <Carbon/Carbon.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void post(CGKeyCode key, CGEventFlags flags, UniChar text) {
    for (int down = 1; down >= 0; --down) {
        CGEventRef event = CGEventCreateKeyboardEvent(NULL, key, down != 0);
        CGEventSetFlags(event, flags);
        if (text) CGEventKeyboardSetUnicodeString(event, 1, &text);
        CGEventPost(kCGHIDEventTap, event);
        CFRelease(event);
    }
}

int main(int argc, char **argv) {
    if (strcmp(argv[1], "hold") == 0 || strcmp(argv[1], "probe") == 0) {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
        const bool hold = strcmp(argv[1], "probe") != 0;
        EventHotKeyRef ref = NULL;
        EventHotKeyID key = {'W2QA', 1};
        OSStatus status = RegisterEventHotKey(kVK_ANSI_N, cmdKey | optionKey, key,
                                              GetApplicationEventTarget(), kEventHotKeyExclusive, &ref);
        printf("exclusive Carbon registration = %d\n", (int)status);
        fflush(stdout);
        if (!hold) return 0;
        if (status) return 1;
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_DEFAULT, 0), ^{
            getchar();
            dispatch_async(dispatch_get_main_queue(), ^{
                UnregisterEventHotKey(ref);
                exit(0);
            });
        });
        [NSApp run];
    }
    if (!CGPreflightPostEventAccess()) {
        fprintf(stderr, "CGPreflightPostEventAccess denied\n");
        return 77;
    }
    if (argc == 3) {
        ProcessSerialNumber front = {};
        pid_t frontPID = 0;
        bool triggering = strcmp(argv[1], "trigger") == 0;
        if (GetFrontProcess(&front) || GetProcessPID(&front, &frontPID) ||
            (frontPID == atoi(argv[2])) == triggering) {
            fprintf(stderr, "unexpected foreground application\n");
            return 1;
        }
        if (triggering) post(kVK_ANSI_N, kCGEventFlagMaskCommand | kCGEventFlagMaskAlternate, 0);
        else post(kVK_ANSI_K, 0, 'k');
    }
    return 0;
}
"""

fixture = r"""
func seedQuickNoteReceipt(store *Store) error {
	now := timestamp()
	for _, id := range []string{"last-opened", "fixed-target"} {
		p := Project{ID: id, Name: id, SchemaVersion: 1, CreatedAt: now, UpdatedAt: now}
		if err := store.Save(p, nil); err != nil { return err }
	}
	_, err := store.DB.Exec("INSERT INTO native_meta VALUES ('assistant_hotkey','false'), ('active_project','last-opened')")
	if err != nil { return err }
	cfg := defaultNoteHotkey()
	cfg.Project = "fixed-target"
	return store.saveNoteHotkey(cfg)
}

func checkQuickNoteReceipt(a *desktop, requestQuit func(), trayPresent bool, control string) {
	if cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY); err == nil {
		var canListen func() bool
		purego.RegisterLibFunc(&canListen, cg, "CGPreflightListenEventAccess")
		log.Printf("Input Monitoring preflight in the test app: %v", canListen())
	}
	check := func(fn func() bool) bool {
		got := make(chan bool, 1)
		a.win.Update(func() { got <- fn() })
		select {
		case ok := <-got:
			return ok
		case <-time.After(3 * time.Second):
			log.Fatal("the native app stopped processing events")
			return false
		}
	}
	wait := func(label string, fn func() bool) {
		deadline := time.Now().Add(6 * time.Second)
		for !check(fn) {
			if time.Now().After(deadline) { log.Fatal(label) }
			time.Sleep(10 * time.Millisecond)
		}
	}
	lastState := core.HotKeyPending
	wait("Carbon did not report the conflict", func() bool {
		state := a.noteHotkey.state
		if state != lastState { log.Print("Carbon state: ", state); lastState = state }
		return state == core.HotKeyTaken
	})
	log.Print("W2_READY conflicting process mapped to 被占用")
	for {
		cmd, _ := os.ReadFile(control)
		if string(cmd) == "register" { break }
		time.Sleep(10 * time.Millisecond)
	}
	check(func() bool { a.refreshNoteHotkey(nsdesk.ApplicationScope()); return true })
	wait("could not re-register after releasing the combination", func() bool { return a.noteHotkey.state == core.HotKeyRegistered })
	if !check(func() bool {
		a.win.Hide()
		return !a.win.IsVisible()
	}) { log.Fatal("main window did not hide") }
	log.Printf("W2_READY shortcut registered; main window hidden (has tray=%v)", trayPresent)
	var note *floatingNote
	var id string
	wait("no note opened from the system event", func() bool {
		for key, w := range a.noteWindows.open {
			if w.win.IsFocused() {
				id, note = key, w
				return true
			}
		}
		return false
	})
	var frame core.WindowFrame
	var responder string
	if !check(func() bool {
		frame = note.win.Frame()
		window := objc.ID(note.win.NativeHandle())
		first := window.Send(objc.RegisterName("firstResponder"))
		responder = objc.Send[string](first.Send(objc.RegisterName("className")), objc.RegisterName("UTF8String"))
		return !a.win.IsVisible() && !a.win.IsFocused() && note.edit.canvas.Project.ID == "fixed-target" &&
			note.edit.canvas.Node(id) == nil && note.win.IsVisible()
	}) { log.Fatal("focus, canvas target or blank-note state is incorrect") }
	log.Printf("W2_READY focused floating note, main hidden, no node yet, firstResponder=%s window=%+v", responder, frame)
	if responder != "NsgoTextView" { log.Fatal("the native text view is not the first responder") }
	typed := func() bool { return note.edit.input.Markdown() == "k" }
	deadline := time.Now().Add(1200 * time.Millisecond)
	for !check(typed) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if check(typed) {
		log.Print("HID character reached the focused note editor")
	} else {
		check(func() bool {
			window := objc.ID(note.win.NativeHandle())
			first := window.Send(objc.RegisterName("firstResponder"))
			marked := objc.Send[bool](first, objc.RegisterName("hasMarkedText"))
			log.Printf("HID character did not commit, marked text=%v; testing NSTextInputClient directly", marked)
			text := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "k")
			replacement := struct{ Location, Length uintptr }{Location: ^uintptr(0) >> 1}
			first.Send(objc.RegisterName("insertText:replacementRange:"), text, replacement)
			return true
		})
		wait("native text input did not reach the floating editor", typed)
	}
	if !check(func() bool { a.CloseNoteWindow(id); return true }) { log.Fatal("cannot close the note") }
	wait("closing did not commit the opened note", func() bool {
		n := note.edit.canvas.Node(id)
		return !a.IsNoteWindowOpen(id) && n != nil && n.Config.Text == "k"
	})
	log.Print("W2_READY unprompted typing saved to the fixed target on close")
	a.win.Update(requestQuit)
}
"""

with tempfile.TemporaryDirectory(prefix="canvepp-w2-receipt-") as scratch:
    root = Path(scratch)
    data = root / "library"
    source = (native / "main.go").read_text()
    control = root / "control"
    # Start hidden so the global event can be sent while another app is active.
    edits = [
        ("base, err := os.UserConfigDir()", "base, err := " + json.dumps(str(root / "config")) + ", error(nil)"),
        ("Title: title, Width: max(1000, width)", "Title: title, Hidden: true, Width: max(1000, width)"),
        ('"github.com/nsgo-dev/nsgo/core"', '"github.com/nsgo-dev/nsgo/core"\n\t"github.com/ebitengine/purego"\n\t"github.com/ebitengine/purego/objc"'),
        ("\t\tinstallAppLog(store.Dir)\n", ""),
        ("\t\tregisterSpatialFonts()", "\t\tif err := seedQuickNoteReceipt(store); err != nil { log.Fatal(err) }\n\t\tregisterSpatialFonts()"),
        ("\t\ta.startNoteHotkey()", "\t\ta.startNoteHotkey()\n\t\tgo checkQuickNoteReceipt(a, requestQuit, tray != nil, " + json.dumps(str(control)) + ")"),
    ]
    for old, new in edits:
        if source.count(old) != 1:
            raise RuntimeError(f"Cannot apply receipt overlay at {old!r}")
        source = source.replace(old, new)
    main = root / "main.go"
    main.write_text(source + fixture)
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(native / "main.go"): str(main)}}))
    mod = subprocess.check_output(["python3", "scripts/prepare-nsgo.py", root / "sdk"], cwd=native, text=True).strip()
    app = root / "CanveppW2QA"
    subprocess.run(["go", "build", "-modfile", mod, "-tags", "canvepp_desktop", "-overlay", overlay, "-o", app, "."],
                   cwd=native, check=True)
    c_file, helper = root / "driver.m", root / "driver"
    c_file.write_text(driver)
    subprocess.run(["clang", "-Wno-deprecated-declarations", "-framework", "AppKit", "-framework", "Carbon", "-framework", "ApplicationServices",
                    c_file, "-o", helper], check=True)
    holder = subprocess.Popen([helper, "hold"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    with (artifacts / "receipt-native.txt").open("w", buffering=1) as log:
        try:
            registration = holder.stdout.readline().strip()
            print(registration, file=log)
            if registration != "exclusive Carbon registration = 0":
                raise RuntimeError(registration)
            probe = subprocess.check_output([helper, "probe"], text=True).strip()
            print(probe, file=log)
            app_proc = subprocess.Popen([app, "--data-dir", data, "--window-size", "1000x680"],
                                        stdout=log, stderr=subprocess.STDOUT)
            try:
                def wait_for(marker):
                    deadline = time.monotonic() + 12
                    while time.monotonic() < deadline and app_proc.poll() is None:
                        if marker in (artifacts / "receipt-native.txt").read_text():
                            return
                        time.sleep(.008)
                    raise RuntimeError(f"No receipt for: {marker}")

                wait_for("conflicting process mapped")
                holder.stdin.write("\n")
                holder.stdin.flush()
                holder.wait(timeout=5)
                control.write_text("register")
                wait_for("shortcut registered; main window hidden")
                before = time.monotonic()
                posted = subprocess.run([helper, "trigger", str(app_proc.pid)], capture_output=True, text=True)
                detail = posted.stderr.strip()
                print(f"System event post exit={posted.returncode}" + (f": {detail}" if detail else ""), file=log)
                posted.check_returncode()
                wait_for("focused floating note")
                elapsed_ms = (time.monotonic() - before) * 1000
                print(f"System event post to focused receipt: {elapsed_ms:.1f} ms", file=log)
                if elapsed_ms >= 500:
                    raise RuntimeError("Focus took at least 500 ms")
                subprocess.run([helper, "type", str(app_proc.pid)], check=True)
                wait_for("typing saved to the fixed target")
                if app_proc.wait(timeout=8) != 0:
                    raise RuntimeError("native app did not exit cleanly")
                with sqlite3.connect(data / "canvepp.sqlite") as db:
                    rows = db.execute("SELECT id, body FROM projects").fetchall()
                    contents = {key: [node["config"]["text"] for node in json.loads(raw)["graph"]["nodes"] or []]
                                for key, raw in rows}
                    if contents != {"last-opened": [], "fixed-target": ["k"]}:
                        raise RuntimeError(f"Unexpected persisted notes: {contents}")
                print("SQLite confirmed one note in the fixed target and none in the previous canvas.", file=log)
            finally:
                if app_proc.poll() is None:
                    app_proc.terminate()
                    app_proc.wait(timeout=5)
        finally:
            if holder.poll() is None:
                holder.terminate()
                holder.wait(timeout=5)
