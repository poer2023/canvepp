package main

import (
	_ "embed"
	"fmt"
	"net/url"
	"strings"

	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
)

const pinterestHome = "https://www.pinterest.com/"
const pinterestLoginURL = pinterestHome + "login/"
const pinterestSavedLoginURL = pinterestLoginURL + "?next=%2Fme%2Fpins%2F"

//go:embed assets/pinterest-import.js
var pinterestImportTemplate string

//go:embed assets/web-scrollbars.js
var pinterestRails string

var pinterestImportScript = strings.NewReplacer("__CANVEPP_RAILS__", pinterestRails, "__CANVEPP_SCROLL__",
	fmt.Sprintf("{width:%g, edge:%g, idle:%d}", thumbWidth, thumbEdge, scrollIdle.Milliseconds())).Replace(pinterestImportTemplate)

type pinterestWeb struct {
	browser       *pinterestBrowser
	native        core.Ref
	back, forward bool
	nextURL       string
	currentURL    string
	loadError     string
	pending       *Editor
	at            Point
}

type pinterestNavigation struct {
	url           string
	back, forward bool
}
type pinterestLink struct {
	current, target string
	user            bool
}

type webPin struct {
	Image string `json:"image"`
	Pin   string `json:"pin"`
	Name  string `json:"name"`
}

func validPinPage(raw string) bool {
	if !pinterestURL(raw) {
		return false
	}
	u, _ := url.Parse(raw)
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] != "pin" || parts[1] == "" {
		return false
	}
	for _, ch := range parts[1] {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// Third-party pages cannot call Go. Only a user click on a Pinterest page
// can request importing a validated CDN image through this narrow navigation.
func pinFromNavigation(current, raw string, userInitiated bool) (webPin, bool) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || !userInitiated || !pinterestURL(current) || u.Scheme != "canvepp-pinterest" || u.Host != "import" || u.User != nil || u.Fragment != "" || u.Path != "" {
		return webPin{}, false
	}
	q := u.Query()
	if len(q["image"]) != 1 || len(q["pin"]) != 1 || len(q["name"]) > 1 {
		return webPin{}, false
	}
	pin := webPin{Image: q.Get("image"), Pin: q.Get("pin"), Name: q.Get("name")}
	return pin, pinImageURL(pin.Image) && validPinPage(pin.Pin)
}

func safeExternalPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Port() == ""
}

func pinterestLoginNavigation(current, target string, popup bool) bool {
	if !pinterestURL(current) {
		return false
	}
	if popup && (target == "" || target == "about:blank") {
		u, _ := url.Parse(current)
		return strings.Trim(u.Path, "/") == "login"
	}
	if !safeExternalPage(target) {
		return false
	}
	u, _ := url.Parse(target)
	if strings.EqualFold(u.Hostname(), "accounts.google.com") {
		return true
	}
	if pinterestURL(target) {
		path := strings.TrimRight(u.Path, "/")
		return path == "/connect/google" || strings.HasPrefix(path, "/connect/google/")
	}
	return false
}

func (a *desktop) handlePinterestGoogleNavigation(userInitiated bool) {
	if !userInitiated {
		return
	}
	a.publish(func() {
		m := a.materials
		if !a.closing && a.dockVisible() && a.dock.active == dockPinterest && m != nil && !m.showNativePins {
			a.openPinterestInBrowser(pinterestSavedLoginURL)
		}
	})
}

func (a *desktop) openPinterestInBrowser(raw string) {
	if err := nsdesk.Shell.OpenExternal(raw); err != nil {
		a.message("Pinterest 网页未能打开")
	}
}

func (a *desktop) pinterestSiteLogin() {
	a.setPinterestView(false)
	a.initPinterestWeb()
	if pinterestEmbeddedAvailable() {
		b := a.materials.web
		b.nextURL = pinterestSavedLoginURL
		b.native.Command("load", b.nextURL)
		a.invalidateMaterials()
		return
	}
	a.openPinterestInBrowser(pinterestSavedLoginURL)
}

func onPinterestLoginPage(raw string) bool {
	if !pinterestURL(raw) {
		return false
	}
	u, _ := url.Parse(raw)
	return strings.Trim(u.Path, "/") == "login"
}

func (a *desktop) initPinterestWeb() {
	if a.materials != nil && a.materials.web == nil {
		a.materials.web = &pinterestWeb{}
	}
}

func (a *desktop) pinterestWebView(c *ui.Context) {
	if a.wantsPinterestBrowser() {
		a.pinterestBrowserContent(c)
		return
	}
	if pinterestEmbeddedAvailable() {
		a.embeddedPinterest(c)
		return
	}
	ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Children(func() {
		ui.Text(c, "Pinterest")
		ui.Button(c, "在浏览器中打开").OnClick(func() {
			a.openPinterestInBrowser(pinterestSavedLoginURL)
		})
	})
}

func (a *desktop) embeddedPinterest(c *ui.Context) {
	a.initPinterestWeb()
	b := a.materials.web
	ui.Row(c).Height(36).Padding(2, 8).Gap(4).AlignItems(ui.Center).Children(func() {
		disable(iconButton(c, "back", "Pinterest 后退", func() { b.native.Command("back", nil) }), !b.back)
		disable(iconButton(c, "forward", "Pinterest 前进", func() { b.native.Command("forward", nil) }), !b.forward)
		iconButton(c, "refresh", "刷新 Pinterest 网页", func() { b.native.Command("reload", nil) })
		ui.Spacer(c)
		disable(iconButton(c, "login", "Pinterest 网页登录", a.pinterestSiteLogin, "在素材栏使用 Pinterest 邮箱或二维码登录"),
			onPinterestLoginPage(b.currentURL))
		disable(iconButton(c, "plus", "导入当前 Pin 图片", func() {
			b.pending, b.at = a.editor, a.center()
			b.native.Command("read-pin", nil)
		}), !validPinPage(b.currentURL) || b.pending != nil || a.editor == nil)
		iconButton(c, "external", "在本机浏览器打开 Pinterest", func() {
			raw := pinterestHome
			if onPinterestLoginPage(b.currentURL) {
				raw = pinterestSavedLoginURL
			} else if pinterestURL(b.currentURL) {
				raw = b.currentURL
			}
			a.openPinterestInBrowser(raw)
		})
	})
	if b.loadError != "" {
		ui.Text(c, b.loadError).FontSize(12).TextColor(c.Theme().TextMuted).Padding(6, 22)
	}
	ui.Native(c.Key("pinterest-web-content"), core.Native{
		Component: pinterestComponent, Label: "Pinterest 网页内容", Ref: &b.native,
		Props: map[string]any{"start": b.nextURL},
		OnEvent: func(name string, value any) {
			switch name {
			case "navigation":
				state := value.(pinterestNavigation)
				b.currentURL, b.back, b.forward = state.url, state.back, state.forward
				b.loadError = ""
			case "load-error":
				b.loadError = "Pinterest 暂时无法加载，请刷新重试"
				b.pending = nil
			case "login":
				a.handlePinterestGoogleNavigation(value.(bool))
			case "import":
				link := value.(pinterestLink)
				if pin, ok := pinFromNavigation(link.current, link.target, link.user); ok &&
					a.dockVisible() && a.dock.active == dockPinterest && !a.materials.showNativePins {
					a.importPin(pin.Image, pin.Pin, pin.Name)
				}
			case "external":
				raw := value.(string)
				if safeExternalPage(raw) {
					_ = nsdesk.Shell.OpenExternal(raw)
				}
			case "pin":
				pin := value.(webPin)
				target, at := b.pending, b.at
				b.pending = nil
				if target != nil && validPinPage(pin.Pin) && pinImageURL(pin.Image) {
					a.importPinInto(target, at, pin.Image, pin.Pin, pin.Name)
				} else {
					a.message("当前页面没有可导入的 Pin 图片")
				}
			}
			a.invalidateMaterials()
		},
	}).Grow(1).FillWidth()
}
