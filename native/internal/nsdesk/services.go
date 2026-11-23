package nsdesk

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

var ErrSecretNotFound = errors.New("Canvepp: missing credential")

type secretService struct{ name string }

var Secrets = secretService{name: "app.canvepp.native"}

func (secretService) Service(name string) secretService { return secretService{name} }
func (s secretService) native() (core.Secrets, error) {
	if appScope == nil {
		return core.Secrets{}, core.ErrSecretsUnavailable
	}
	store := credentials
	store.Service = s.name
	return store, nil
}
func (s secretService) Get(key string) ([]byte, error) {
	store, err := s.native()
	if err != nil {
		return nil, err
	}
	value, ok, err := store.Get(key)
	if err == nil && !ok {
		err = ErrSecretNotFound
	}
	return []byte(value), err
}
func (s secretService) Set(key string, data []byte) error {
	store, err := s.native()
	if err != nil {
		return err
	}
	return store.Set(key, string(data))
}
func (s secretService) Delete(key string) error {
	store, err := s.native()
	if err != nil {
		return err
	}
	return store.Delete(key)
}

type display struct {
	ID               int64
	ScaleFactor      float64
	Bounds, WorkArea Rectangle
	primary          bool
}

type screenService struct{}

var Screen screenService

func pointsRect(b core.Bounds) Rectangle {
	return Rectangle{int(b.Origin.X), int(b.Origin.Y), int(b.Size.Width), int(b.Size.Height)}
}

func (screenService) Displays() []display {
	if workspace == nil || workspace.scope == nil {
		return nil
	}
	displays := workspace.scope.Env().Displays()
	result := make([]display, 0, len(displays))
	for _, d := range displays {
		result = append(result, display{displayID(d.ID), float64(d.Scale), pointsRect(d.Frame), pointsRect(d.VisibleFrame), d.Main})
	}
	return result
}
func (s screenService) PrimaryDisplay() display {
	ds := s.Displays()
	for _, d := range ds {
		if d.primary {
			return d
		}
	}
	if len(ds) != 0 {
		return ds[0]
	}
	return display{ScaleFactor: 1, WorkArea: Rectangle{Width: 1280, Height: 800}}
}
func (s screenService) DisplayMatching(r Rectangle) display {
	best, area := s.PrimaryDisplay(), 0
	for _, d := range s.Displays() {
		b := d.Bounds
		w := max(0, min(b.X+b.Width, r.X+r.Width)-max(b.X, r.X))
		h := max(0, min(b.Y+b.Height, r.Y+r.Height)-max(b.Y, r.Y))
		if w*h > area {
			best, area = d, w*h
		}
	}
	return best
}

type FileFilter struct {
	Name       string
	Extensions []string
}

type OpenDialogOptions struct {
	Parent                                                  *Window
	Title, DefaultPath                                      string
	Multiple, Directory, CreateDirectories, ShowHiddenFiles bool
	Filters                                                 []FileFilter
}

type dialogService struct{}

var Dialog dialogService

func fileScope(w *Window) *core.Scope {
	if w == nil {
		w = workspace
	}
	if w == nil {
		return nil
	}
	return w.scope
}

func (dialogService) Open(opts OpenDialogOptions) ([]string, error) {
	scope := fileScope(opts.Parent)
	if scope == nil {
		return nil, errors.New("文件选择器尚未打开")
	}
	type result struct {
		paths []string
		err   error
	}
	ch := make(chan result, 1)
	done := make(chan struct{})
	scope.Post(func() {
		scope.Cleanup(func() { close(done) })
		var types []string
		var typesName string
		for _, filter := range opts.Filters {
			if typesName == "" {
				typesName = filter.Name
			}
			types = append(types, filter.Extensions...)
		}
		if opts.Directory {
			scope.PickDirectories(core.PickDirectoriesOptions{Title: opts.Title, Start: opts.DefaultPath, Multiple: opts.Multiple}, func(files []core.Directory, err error) {
				var paths []string
				for _, file := range files {
					paths = append(paths, file.Path)
				}
				ch <- result{paths, err}
			})
		} else {
			scope.PickFiles(core.PickFilesOptions{Title: opts.Title, Start: opts.DefaultPath, Multiple: opts.Multiple, Types: types, TypesName: typesName}, func(files []core.File, err error) {
				var paths []string
				for _, file := range files {
					paths = append(paths, file.Path)
				}
				ch <- result{paths, err}
			})
		}
	})
	select {
	case ret := <-ch:
		return ret.paths, ret.err
	case <-done:
		return nil, errors.New("文件选择已结束")
	}
}

func SaveFile(owner *Window, filename string, data []byte) (bool, error) {
	scope := fileScope(owner)
	if scope == nil {
		return false, errors.New("保存窗口尚未打开")
	}
	type result struct {
		saved bool
		err   error
	}
	ch := make(chan result, 1)
	done := make(chan struct{})
	scope.Post(func() {
		scope.Cleanup(func() { close(done) })
		scope.SaveFile(core.SaveOptions{Name: filename, Data: data}, func(saved bool, _ string, err error) {
			ch <- result{saved, err}
		})
	})
	select {
	case ret := <-ch:
		return ret.saved, ret.err
	case <-done:
		return false, errors.New("保存窗口已关闭")
	}
}

type shellService struct{}

var Shell shellService

func (shellService) OpenExternal(link string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("/usr/bin/open", link)
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", link)
	default:
		command = exec.Command("xdg-open", link)
	}
	return command.Run()
}
func (shellService) ShowItemInFolder(path string) {
	if scope := fileScope(workspace); scope != nil {
		scope.Post(func() { scope.RevealFile(path, func(error) {}) })
	}
}

func OpenPath(path string) error {
	if path == "" || !filepath.IsAbs(path) {
		return os.ErrInvalid
	}
	return Shell.OpenExternal(path)
}

type shortcutService struct{}

var GlobalShortcut shortcutService

func (shortcutService) Register(accelerator string, fn func()) error {
	key := strings.ToLower(strings.ReplaceAll(accelerator, "CmdOrCtrl", "mod"))
	hotkey := desktop.RegisterHotKey(appScope, key, fn)
	if hotkey == nil {
		return errors.New("无法注册全局快捷键")
	}
	return nil
}

func ShowNotification(id, title, body string) error {
	if appScope == nil || workspace == nil {
		return errors.New("通知窗口尚未打开")
	}
	return workspace.scope.ShowNotification(core.Notification{ID: id, Title: title, Body: body}, nil)
}

func OnNotificationPress(fn func(string)) {
	appScope.OnNotificationPress(fn)
}
