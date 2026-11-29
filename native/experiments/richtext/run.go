package richtext

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/nsgo"
	rich "github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// Run opens the isolated R-1 sample window.
func Run() {
	data := flag.String("data-dir", "", "existing empty temporary directory")
	wide := flag.Bool("wide", false, "open at 1440 × 900")
	dark := flag.Bool("dark", false, "open in dark appearance")
	flag.Parse()
	if err := checkDataDir(*data); err != nil {
		log.Fatal(err)
	}
	appearance := core.AppearanceLight
	if *dark {
		appearance = core.AppearanceDark
	}
	width, height := core.Points(1000), core.Points(680)
	if *wide {
		width, height = 1440, 900
	}
	nsgo.Run(func(app *core.Scope) {
		desktop.OpenWindow(app, desktop.WindowOptions{Title: "Canvepp R-1 — NSGo rich editor", Width: width, Height: height}, func(cx *core.Scope) core.Node {
			zoom := core.NewSignal(cx, core.Points(1))
			status := core.NewSignal(cx, "等待输入")
			report := func(event string) {
				status.Set(event)
				fmt.Println(event)
			}
			session, err := newSession(sample, report)
			if err != nil {
				log.Fatal(err)
			}
			return probeView(cx, session, zoom, status, report, new(rich.Ref))
		})
	}, nsgo.Appearance(appearance), nsgo.InstanceKey("canvepp-r1"))
}

func checkDataDir(path string) error {
	if path == "" {
		return fmt.Errorf("pass --data-dir with a new temporary directory")
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return err
	}
	// Check the lexical path before resolving it so the probe cannot open a library.
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !isTempChild(filepath.Clean(os.TempDir()), absolute) && !isTempChild(temp, absolute) {
		return fmt.Errorf("--data-dir must be inside %s", os.TempDir())
	}
	dir, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return err
	}
	if !isTempChild(temp, dir) {
		return fmt.Errorf("--data-dir must resolve inside %s", temp)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("--data-dir must be empty")
	}
	return nil
}

func isTempChild(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}
