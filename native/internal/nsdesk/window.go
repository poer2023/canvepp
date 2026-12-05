package nsdesk

import (
	"context"
	"runtime"

	"canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

var appScope *core.Scope
var appCtx context.Context
var workspace *Window
var credentials core.Secrets

// Run binds desktop services to the scope which owns all Canvepp windows.
func Run(key string, ready func(), options ...nsgo.Option) {
	options = append(options, nsgo.InstanceKey(key))
	nsgo.Run(func(app *core.Scope) {
		appScope = app
		var cancelApp context.CancelFunc
		appCtx, cancelApp = context.WithCancel(context.Background())
		app.Cleanup(cancelApp)
		credentials = app.Secrets()
		desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)
		ready()
	}, options...)
}

type Rectangle struct{ X, Y, Width, Height int }
type Vibrancy = core.WindowMaterial
type TitleBarStyle = core.TitleBarStyle

const (
	TitleBarHidden  = core.TitleBarHidden
	VibrancyNone    = core.WindowMaterialNone
	VibrancyPopover = core.WindowMaterialPopover
)

type WindowOptions struct {
	Title                                    string
	X, Y, Width, Height, MinWidth, MinHeight int
	Frame                                    core.WindowFrame
	Parent                                   *Window
	TitleBarStyle                            TitleBarStyle
	Vibrancy                                 Vibrancy
	Content                                  nsview.View
	BackgroundColor                          string
	CornerRadius                             int
	Hidden, Frameless, Panel, SkipTaskbar, AlwaysOnTop, AutoHideMenuBar, HideWindowButtons,
	DisableResize, DisableMinimize, DisableMaximize, DisableFullScreen, UseContentSize, NoShadow, AllWorkspaces bool
}

type CloseEvent struct{ prevent func() }

func (e *CloseEvent) PreventDefault() { e.prevent() }

type FileDropEvent struct{ Paths []string }

type Window struct {
	window                            *desktop.Window
	scope                             *core.Scope
	surface                           *nsview.Surface
	title                             string
	frame                             core.WindowFrame
	frameChanged                      []func(core.WindowFrame)
	closeHandlers                     []func(*CloseEvent)
	closed, show, hide, focus, resize []func()
	drop                              []func(*FileDropEvent)
}

func NewWindow(opts WindowOptions) *Window {
	frame := opts.Frame
	if frame.Width <= 0 || frame.Height <= 0 {
		frame = core.WindowFrame{X: core.Points(opts.X), Y: core.Points(opts.Y), Width: core.Points(opts.Width),
			Height: core.Points(opts.Height), Move: opts.X != 0 || opts.Y != 0}
	}
	workspaces := desktop.WindowWorkspacesCurrent
	if opts.AllWorkspaces {
		workspaces = desktop.WindowWorkspacesAll
	}
	w := &Window{title: opts.Title, frame: frame}
	content := func(scope *core.Scope) core.Node {
		w.scope = scope
		if opts.TitleBarStyle == TitleBarHidden || opts.Frameless {
			desktop.SetTitleBar(scope, desktop.TitleBarHidden, 32)
		}
		if opts.AlwaysOnTop {
			desktop.SetWindowLevel(scope, desktop.WindowLevelFloating)
		}
		if opts.HideWindowButtons || opts.Frameless {
			desktop.SetWindowControls(scope, desktop.WindowControls{Hidden: true})
		} else if runtime.GOOS == "darwin" && opts.TitleBarStyle == TitleBarHidden {
			desktop.SetWindowControls(scope, desktop.WindowControls{TrafficLights: core.Point{X: 9}})
		}
		if opts.AutoHideMenuBar {
			desktop.SetMenuBar(scope, desktop.MenuBarAutoHide)
		}
		nsview.RegisterFonts(scope)
		w.surface = nsview.NewSurface(scope, opts.Content, func(paths []string) {
			for _, handle := range w.drop {
				handle(&FileDropEvent{paths})
			}
		})
		scope.Cleanup(func() {
			for _, f := range w.closed {
				f()
			}
		})
		w.observe()
		return w.surface.Node()
	}
	w.window = desktop.OpenWindow(appScope, desktop.WindowOptions{
		Title: opts.Title, Width: frame.Width, Height: frame.Height, Frame: frame,
		Hidden: opts.Hidden, SkipTaskbar: opts.SkipTaskbar, Material: opts.Vibrancy,
		NoShadow: opts.NoShadow, Workspaces: workspaces,
		Transparent: opts.Frameless || opts.Panel,
		Constraints: core.WindowConstraints{
			MinWidth: core.Points(opts.MinWidth), MinHeight: core.Points(opts.MinHeight),
			NoResize: opts.DisableResize, NoMinimize: opts.DisableMinimize, NoMaximize: opts.DisableMaximize || opts.DisableFullScreen,
		},
	}, content)
	if workspace == nil && !opts.Frameless && !opts.Panel {
		workspace = w
		desktop.SetMainWindow(appScope, w.window)
	}
	if w.window == nil {
		return w
	}
	w.window.OnClosing(appScope, func(ev *desktop.WindowClosing) {
		for _, f := range w.closeHandlers {
			f(&CloseEvent{ev.Cancel})
		}
	})
	return w
}

func (w *Window) observe() {
	var seen bool
	var active bool
	var last core.Size
	var lastFrame core.WindowFrame
	w.scope.Effect(func() {
		env := w.scope.Env()
		windowSize := env.Window()
		focused := env.Lifecycle() == core.LifecycleActive
		frame := env.WindowFrame()
		if frame.Width > 0 && frame.Height > 0 && frame != lastFrame {
			lastFrame = frame
			for _, f := range w.frameChanged {
				f(frame)
			}
		}
		if seen && windowSize != last {
			for _, f := range w.resize {
				f()
			}
		}
		if focused && !active {
			for _, f := range w.focus {
				f()
			}
		}
		last, active, seen = windowSize, focused, true
	})
}

func (w *Window) OnClose(fn func(*CloseEvent))       { w.closeHandlers = append(w.closeHandlers, fn) }
func (w *Window) OnClosed(fn func())                 { w.closed = append(w.closed, fn) }
func (w *Window) OnShow(fn func())                   { w.show = append(w.show, fn) }
func (w *Window) OnHide(fn func())                   { w.hide = append(w.hide, fn) }
func (w *Window) OnFocus(fn func())                  { w.focus = append(w.focus, fn) }
func (w *Window) OnResize(fn func())                 { w.resize = append(w.resize, fn) }
func (w *Window) OnFileDrop(fn func(*FileDropEvent)) { w.drop = append(w.drop, fn) }

func (w *Window) Show() {
	w.window.Show()
	for _, fn := range w.show {
		fn()
	}
}
func (w *Window) Hide() {
	w.window.Hide()
	for _, fn := range w.hide {
		fn()
	}
}
func (w *Window) Focus() { w.window.Focus() }
func (w *Window) Close() {
	if w.IsDestroyed() {
		return
	}
	canceled := false
	for _, handler := range w.closeHandlers {
		handler(&CloseEvent{func() { canceled = true }})
	}
	if !canceled {
		w.window.Close()
	}
}
func (w *Window) IsVisible() bool   { return w.window.Visible() }
func (w *Window) IsDestroyed() bool { return w == nil || w.window.Closed() }
func (w *Window) IsMinimized() bool {
	return !w.IsDestroyed() && w.scope.Env().Minimized()
}
func (w *Window) IsFocused() bool {
	return !w.IsDestroyed() && hasWindowFocus(w.title)
}
func (w *Window) Restore() { w.window.Focus() }
func (w *Window) Bounds() Rectangle {
	if w == nil || w.scope == nil {
		return Rectangle{}
	}
	f := w.Frame()
	return Rectangle{int(f.X), int(f.Y), int(f.Width), int(f.Height)}
}

func (w *Window) Frame() core.WindowFrame {
	if w == nil {
		return core.WindowFrame{}
	}
	if w.scope != nil {
		if f := w.scope.Env().WindowFrame(); f.Width > 0 && f.Height > 0 {
			return f
		}
	}
	return w.frame
}

func (w *Window) OnFrameChanged(fn func(core.WindowFrame)) {
	w.frameChanged = append(w.frameChanged, fn)
}

func (w *Window) SetFrame(f core.WindowFrame) { w.scope.SetWindowFrame(f) }

func (w *Window) SetFloating(pinned bool) {
	level, workspaces := desktop.WindowLevelNormal, desktop.WindowWorkspacesCurrent
	if pinned {
		level, workspaces = desktop.WindowLevelFloating, desktop.WindowWorkspacesAll
	}
	desktop.SetWindowLevel(w.scope, level)
	desktop.SetWindowWorkspaces(w.scope, workspaces)
}

func (w *Window) SetPosition(x, y int) {
	w.scope.SetWindowFrame(core.WindowFrame{X: core.Points(x), Y: core.Points(y), Move: true})
}
func (w *Window) SetContentSize(width, height int) {
	w.scope.SetWindowFrame(core.WindowFrame{Width: core.Points(width), Height: core.Points(height)})
}
func (w *Window) SetVibrancy(material Vibrancy) {
	if w != nil && w.scope != nil {
		w.scope.SetWindowMaterial(material)
	}
}
func (w *Window) NativeHandle() uintptr { return nativeWindow(w.title) }
func (w *Window) Invalidate() {
	if w != nil && w.surface != nil && !w.IsDestroyed() {
		w.surface.Invalidate()
	}
}
func (w *Window) Update(fn func()) {
	if w != nil && w.scope != nil {
		w.scope.Post(func() {
			fn()
			w.Invalidate()
		})
	}
}

func WindowFocus() {
	if workspace != nil {
		workspace.Focus()
	}
}
func ApplicationScope() *core.Scope { return appScope }

// ApplicationContext survives reactive renders and ends at application shutdown.
func ApplicationContext() context.Context { return appCtx }
func OnOpenLink(fn func(string)) {
	desktop.OnOpenLinks(appScope, func(links []string) {
		for _, link := range links {
			fn(link)
		}
	})
}
func OnReopen(fn func())               { desktop.OnReopen(appScope, fn) }
func SetMainMenu(menu []core.MenuItem) { desktop.SetApplicationMenu(appScope, menu) }
func OnQuit(fn func()) {
	desktop.OnQuitRequest(appScope, func(e *desktop.QuitRequest) {
		e.Cancel()
		fn()
	})
}
func Quit() { appScope.Quit() }

func setSystemAppearance(name string) {
	appearance := core.AppearanceSystem
	switch name {
	case "light":
		appearance = core.AppearanceLight
	case "dark":
		appearance = core.AppearanceDark
	}
	appScope.SetAppearance(appearance)
}

type ThemeSource string
type themeService struct{}

var Theme themeService

func (themeService) SetSource(source ThemeSource) { setSystemAppearance(string(source)) }

type Tray = core.Tray

func NewWorkspaceTray(title string, icon []byte, open, quit func()) *Tray {
	if runtime.GOOS != "windows" {
		return nil
	}
	return desktop.NewTray(appScope, desktop.TrayOptions{
		Icon: icon, Tooltip: title, OnClick: open,
		Menu: func() []core.MenuItem {
			return []core.MenuItem{{Label: "打开 Canvepp", OnSelect: open}, {Label: "退出 Canvepp", OnSelect: quit}}
		},
	})
}
