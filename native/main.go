package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	nsdesktop "github.com/nsgo-dev/nsgo/desktop"
)

func main() {
	debug.SetMemoryLimit(192 << 20)
	base, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	productionDir := filepath.Join(base, "CanveppNative")
	defaultDir := productionDir
	if core.App().ID != "app.canvepp.native" {
		defaultDir = filepath.Join(base, "CanveppNSGoPreview")
	}
	dir := flag.String("data-dir", defaultDir, "本地数据目录")
	legacy := flag.String("import-legacy", "", "首次导入的旧版数据目录")
	stickyNotes := flag.String("import-sticky-notes", "", "导入含 notes 目录的旧便签工作区")
	receipt := flag.String("receipt", "", "关闭时保存原生性能记录")
	shortcutTrace := flag.String("shortcut-trace", "", "限时两分钟的快捷键事件诊断，不含输入内容")
	windowSize := flag.String("window-size", "1440x900", "窗口初始尺寸")
	check := flag.Bool("check-account", false, "只读检查 Codex 订阅连接")
	importOnly := flag.Bool("import-only", false, "只导入旧数据，不打开窗口")
	flag.Parse()
	if core.App().ID != "app.canvepp.native" && libraryIdentity(*dir) == libraryIdentity(productionDir) {
		log.Fatal("NSGo 预览版需要独立资料库")
	}
	if err := pinterestAcceptanceDataDir(*dir); err != nil {
		log.Fatal(err)
	}
	if *shortcutTrace != "" {
		if err := startShortcutTrace(*shortcutTrace); err != nil {
			log.Fatal(err)
		}
		defer stopShortcutTrace()
	}
	if *check {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		c, err := startCodex(ctx)
		if err != nil {
			log.Fatal(err)
		}
		defer c.Close()
		plan, err := c.Account(ctx)
		if err != nil {
			log.Fatal(err)
		}
		image, err := c.imageCapability(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(encode(map[string]any{"connected": true, "plan": plan, "imageGeneration": image})))
		return
	}
	// Keep the default instance identity. Additional libraries get their own
	// lock so opening one cannot redirect its data path to another window.
	profileDir := libraryIdentity(*dir)
	name := pinterestAppName
	if profileDir != libraryIdentity(defaultDir) {
		name += " " + digest([]byte(profileDir))[:16]
	}
	if *importOnly {
		if err := importStartupData(*dir, *legacy, *stickyNotes); err != nil {
			log.Fatal(err)
		}
		return
	}
	nsdesk.Run(name, func() {
		store, err := openStore(*dir)
		if err != nil {
			log.Fatal(err)
		}
		installAppLog(store.Dir, os.Stderr)
		nsdesk.ApplicationScope().Cleanup(func() { _ = store.Close() })
		if err := store.importStartupData(*legacy, *stickyNotes); err != nil {
			log.Fatal(err)
		}
		registerSpatialFonts()
		a, err := newDesktop(store)
		if err != nil {
			log.Fatal(err)
		}
		nsdesk.ApplicationScope().Cleanup(a.stopCompanion)
		var restoredLibrary string
		_ = store.DB.QueryRow("SELECT value FROM native_meta WHERE key='restored_library'").Scan(&restoredLibrary)
		title := core.App().Name
		if title == "" {
			title = pinterestAppName
		}
		revealWorkspace := func() {
			if a.win != nil && !a.closing && !a.closed {
				a.win.Show()
				a.win.Focus()
			}
		}
		if restoredLibrary == "true" {
			title += " · " + filepath.Base(store.Dir)
		}
		nsdesk.OnReopen(revealWorkspace)
		activateGenerationNotice := bindGenerationNoticeActivation(a, nil)
		nsdesk.Theme.SetSource(nsdesk.ThemeSource(a.appearance))
		if *receipt != "" {
			a.motionTrace = &motionTrace{}
		}
		pendingPinterest := false
		nsdesk.OnOpenLink(func(raw string) {
			u, err := url.Parse(raw)
			if err == nil && u.Scheme == "canvepp" && u.User == nil && u.Host == "materials" && u.Path == "/pinterest" && u.RawQuery == "" && u.Fragment == "" {
				if a.win == nil {
					pendingPinterest = true
					return
				}
				a.returnToPinterestCollections()
				nsdesk.WindowFocus()
				a.win.Show()
				a.win.Focus()
			}
		})
		nsdesk.SetMainMenu([]core.MenuItem{
			{Label: "Canvepp", Items: []core.MenuItem{{Role: nsdesktop.MenuAbout}, {Label: "设置…", Shortcut: "mod+,", OnSelect: a.toggleSettings}, {Separator: true}, {Role: nsdesktop.MenuQuit}}},
			{Label: "文件", Items: []core.MenuItem{
				{Label: "新建画布", Shortcut: "mod+shift+n", OnSelect: a.createCanvas},
				{Label: "导入图片…", Shortcut: "mod+o", OnSelect: a.chooseImages},
				{Label: "导出备份…", OnSelect: func() { a.backup(a.win) }},
				{Role: nsdesktop.MenuClose},
			}},
			{Label: "编辑", Items: []core.MenuItem{
				{Role: nsdesktop.MenuUndo, OnSelect: a.canvasMenuAction("undo")},
				{Role: nsdesktop.MenuRedo, OnSelect: a.canvasMenuAction("redo")},
				{Separator: true},
				{Role: nsdesktop.MenuCut},
				{Role: nsdesktop.MenuCopy, OnSelect: a.canvasMenuAction("copy")},
				{Role: nsdesktop.MenuPaste, OnSelect: a.canvasMenuAction("paste")},
				{Role: nsdesktop.MenuSelectAll, OnSelect: a.canvasMenuAction("selectAll")},
			}},
			{Label: "窗口", Role: nsdesktop.MenuWindowMenu, Items: []core.MenuItem{{Role: nsdesktop.MenuMinimize}, {Role: nsdesktop.MenuZoom}, {Role: nsdesktop.MenuBringAllToFront}}},
		})
		width, height := 1440, 900
		if n, _ := fmt.Sscanf(*windowSize, "%dx%d", &width, &height); n != 2 {
			width, height = 1440, 900
		}
		win := nsdesk.NewWindow(nsdesk.WindowOptions{Title: title, Width: max(1000, width), Height: max(680, height), MinWidth: 1000, MinHeight: 680, TitleBarStyle: nsdesk.TitleBarHidden, Vibrancy: nsdesk.VibrancyPopover, Content: ui.View(a.view)})
		a.attach(win)
		a.applyWindowMaterial()
		requestQuit := func() {
			a.exitFromTray = true
			win.Close()
		}
		tray, trayErr := newWorkspaceTray(name, title, revealWorkspace, requestQuit)
		if trayErr != nil {
			log.Printf("启动托盘图标：%v", trayErr)
		}
		nsdesk.OnQuit(requestQuit)
		if restoredLibrary != "true" {
			a.registerAdobeShortcut()
		}
		a.startExplorerPreview()
		var restorePinterestDock bool
		_ = store.DB.QueryRow("SELECT value FROM native_meta WHERE key='pinterest_dock_open'").Scan(&restorePinterestDock)
		if restorePinterestDock && !pendingPinterest {
			a.openWorkspace("画布")
			a.openDock(dockPinterest)
		}
		if pendingPinterest {
			a.returnToPinterestCollections()
			nsdesk.WindowFocus()
		}
		activateGenerationNotice()
		win.OnClose(func(ev *nsdesk.CloseEvent) {
			if a.closed {
				return
			}
			ev.PreventDefault()
			if a.closing || a.notesLibrary.switching {
				return
			}
			if (tray != nil || len(a.noteWindows.open) > 0) && !a.exitFromTray {
				a.closing = true
				a.commitCanvasText()
				a.afterWorkspaceNoteCommits(func(err error) {
					a.closing = false
					if err != nil {
						a.exitFromTray = false
						a.message("保存失败，窗口保持打开：" + err.Error())
						return
					}
					a.saveLayout()
					if a.exitFromTray {
						win.Close()
					} else {
						win.Hide()
					}
				})
				return
			}
			if a.backupSettings.busy || a.importSettings.busy || a.importNoteSettings.busy || a.restoreSettings.busy || a.openLibrarySettings.busy || a.notesLibrary.export.busy {
				a.exitFromTray = false
				revealWorkspace()
				a.message("资料库操作完成后即可关闭")
				win.Invalidate()
				return
			}
			if a.adobeBusy {
				a.closeAfterAdobe = true
				a.message("Adobe 快照完成后关闭窗口")
				win.Invalidate()
				return
			}
			if a.materials != nil && len(a.materials.importing) > 0 {
				a.exitFromTray = false
				revealWorkspace()
				a.message("图片正在导入，完成后即可关闭")
				win.Invalidate()
				return
			}
			a.closing = true
			exitFailed := func(err error) {
				a.closing = false
				a.exitFromTray = false
				a.lockNoteWindows(false)
				revealWorkspace()
				a.message("保存失败，窗口保持打开：" + err.Error())
			}
			a.commitCanvasText()
			if err := a.lockNoteWindows(true); err != nil {
				exitFailed(err)
				return
			}
			a.afterWorkspaceNoteCommits(func(noteErr error) {
				if noteErr == nil {
					noteErr = a.flushNoteWindowFrames()
				}
				if noteErr != nil {
					exitFailed(noteErr)
					return
				}
				a.saveLayout()
				reopenPinterestDock := a.dockVisible() && a.dock.active == dockPinterest
				activeID := ""
				if a.editor != nil {
					activeID = a.editor.Project.ID
				}
				for _, e := range a.editors {
					a.saves.Put(e)
				}
				if *receipt != "" {
					if err := os.WriteFile(*receipt, encode(a.performanceReceipt()), 0600); err != nil {
						log.Print(err)
					}
				}
				go func() {
					err := a.saves.Flush()
					if err == nil && activeID != "" {
						_, err = store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES('active_project',?)", activeID)
					}
					if err == nil {
						_, err = store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES('pinterest_dock_open',?)", reopenPinterestDock)
					}
					a.publish(func() {
						if err == nil {
							err = a.flushNoteWindowFrames()
						}
						if err != nil {
							exitFailed(err)
							return
						}
						a.closed = true
						a.stopCompanion()
						a.noteHotkey.unregister()
						if tray != nil {
							tray.Remove()
						}
						a.stopExplorerPreview()
						for _, w := range a.noteWindows.open {
							a.removeNoteWindow(w)
						}
						if a.hotkey != nil {
							a.hotkey.Stop()
						}
						if a.assistant != nil && a.assistant.win != nil {
							a.assistant.win.Close()
						}
						if a.settingsWin != nil {
							a.settingsWin.Close()
						}
						if a.materials != nil {
							a.materials.stop()
						}
						close(a.images.stop)
						win.Close()
						nsdesk.Quit()
					})
				}()
			})
		})
		a.startCompanion()
		a.restoreNoteWindows()
		a.startNoteHotkey()
	}, pinterestNativeOptions()...)
}

func importStartupData(dir, legacy, stickyNotes string) error {
	store, err := openStore(dir)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.importStartupData(legacy, stickyNotes)
}

func (s *Store) importStartupData(legacy, stickyNotes string) error {
	if err := importInto(s, legacy); err != nil || stickyNotes == "" {
		return err
	}
	report, err := s.importStickyNotes(stickyNotes)
	if err != nil {
		return fmt.Errorf("旧便签导入失败: %w", err)
	}
	fmt.Println(string(encode(report)))
	return nil
}

func importInto(store *Store, source string) error {
	if source == "" {
		return nil
	}
	var done string
	err := store.DB.QueryRow("SELECT value FROM native_meta WHERE key='legacy_import'").Scan(&done)
	if err == nil {
		return nil
	}
	count, err := store.ImportLegacy(source)
	if err != nil {
		return fmt.Errorf("旧资料导入失败: %w", err)
	}
	log.Printf("导入 %d 张画布", count)
	return nil
}

func libraryIdentity(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	return dir
}
