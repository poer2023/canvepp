package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestWebImportRequiresUserClickAndPinterestSources(t *testing.T) {
	q := url.Values{"image": {"https://i.pinimg.com/originals/a.png"}, "pin": {"https://www.pinterest.com/pin/123/"}, "name": {"茶杯"}}
	raw := "canvepp-pinterest://import?" + q.Encode()
	if p, ok := pinFromNavigation(pinterestHome, raw, true); !ok || p.Name != "茶杯" {
		t.Fatal("valid click rejected", p)
	}
	for _, tc := range []struct {
		page, raw string
		click     bool
	}{
		{pinterestHome, raw, false}, {"https://evil.test/", raw, true},
		{pinterestHome, raw + "&image=https://i.pinimg.com/b.jpg", true},
		{pinterestHome, "canvepp-pinterest://user@import?" + q.Encode(), true},
		{pinterestHome, raw + "#hidden", true},
	} {
		if _, ok := pinFromNavigation(tc.page, tc.raw, tc.click); ok {
			t.Fatal("unsafe import accepted", tc)
		}
	}
	for _, invalid := range []string{"https://www.pinterest.com/me/", "https://www.pinterest.com/pin/", "https://www.pinterest.com/pin/123/other", "https://www.pinterest.com/pin/script", "https://pinterest.com.evil.test/pin/123/"} {
		if validPinPage(invalid) {
			t.Fatal("invalid pin", invalid)
		}
	}
}

func TestPinterestThirdPartyLoginNavigation(t *testing.T) {
	for _, tc := range []struct {
		page, target string
		popup, login bool
	}{
		{pinterestHome, "https://accounts.google.com/o/oauth2/auth?state=website", true, true},
		{pinterestLoginURL, "https://accounts.google.com/gsi/select", false, true},
		{pinterestLoginURL, "about:blank", true, true},
		{pinterestHome, "about:blank", true, true},
		{pinterestHome, "", true, true},
		{pinterestHome, "about:blank", false, false},
		{pinterestSavedPage, "about:blank", true, false},
		{pinterestHome, pinterestHome + "connect/google/", false, true},
		{pinterestHome, pinterestHome + "connect/line/callback/", false, true},
		{pinterestLoginURL, "https://access.line.me/oauth2/v2.1/authorize", true, true},
		{pinterestLoginURL, "https://access.line.me.evil.test/", true, false},
		{pinterestHome, "https://accounts.google.com.evil.test/", true, false},
		{pinterestHome, "https://accounts.google.com@evil.test/", false, false},
		{"https://evil.test/", "https://accounts.google.com/", true, false},
		{pinterestHome, pinterestHome + "connect/google-lookalike/", false, false},
		{pinterestHome, pinterestHome + "pin/123/", true, false},
		{pinterestHome, pinterestLoginURL, false, false},
	} {
		if got := pinterestLoginNavigation(tc.page, tc.target, tc.popup); got != tc.login {
			t.Errorf("third-party login %s → %s (popup=%t): got %t, want %t", tc.page, tc.target, tc.popup, got, tc.login)
		}
	}
}

func TestPinterestFirstPartyLoginPopup(t *testing.T) {
	for _, tc := range []struct {
		page, target string
		link, allow  bool
	}{
		{pinterestHome, pinterestLoginURL, false, true},
		{pinterestLoginURL, pinterestSavedPage, false, true},
		{pinterestHome, pinterestHome + "pin/123/", true, true},
		{pinterestHome, pinterestHome + "pin/123/", false, false},
		{pinterestLoginURL, "https://elsewhere.test/", true, false},
		{"https://elsewhere.test/", pinterestLoginURL, false, false},
	} {
		if got := pinterestPopupInPlace(tc.page, tc.target, tc.link); got != tc.allow {
			t.Errorf("in-place popup %s → %s (link=%t): got %t, want %t", tc.page, tc.target, tc.link, got, tc.allow)
		}
	}
}

func TestPinterestLoginReturnToSaved(t *testing.T) {
	login, err := url.Parse(pinterestSavedLoginURL)
	if err != nil || !onPinterestLoginPage(pinterestSavedLoginURL) ||
		login.ResolveReference(&url.URL{Path: login.Query().Get("next")}).String() != pinterestSavedPage {
		t.Fatal("the official login URL must return to Saved")
	}

	b := &pinterestWeb{}
	b.navigated(pinterestNavigation{url: pinterestHome})
	if b.startURL != "" {
		t.Fatal("ordinary browsing changed the default start URL")
	}
	b.beginLogin()
	b.navigated(pinterestNavigation{url: pinterestSavedLoginURL})
	b.loginBlocked = true
	b.navigated(pinterestNavigation{url: pinterestSavedLoginURL})
	if b.startURL != pinterestSavedLoginURL || !b.loginBlocked {
		t.Fatal("repeated notifications for the same login page must keep the login route and hint")
	}
	b.navigated(pinterestNavigation{url: "about:blank"})
	if b.startURL != pinterestSavedLoginURL {
		t.Fatal("an unrelated page must not replace the login route")
	}
	b.navigated(pinterestNavigation{url: pinterestSavedPage, back: true})
	if b.startURL != pinterestSavedPage || b.currentURL != pinterestSavedPage || b.loginBlocked || !b.back {
		t.Fatal("the next mount should reopen Saved with the same WebKit session")
	}
}

func BenchmarkPinterestLoginNavigation(b *testing.B) {
	for b.Loop() {
		pinterestLoginNavigation(pinterestLoginURL, "https://accounts.google.com/o/oauth2/auth", true)
	}
}

func TestPinterestBrowserImageDrop(t *testing.T) {
	const page = "https://www.pinterest.com/pin/123/"
	const image = "https://i.pinimg.com/1200x/b.jpg"
	header := "Version:0.9\r\nStartHTML:0000000100\r\nSourceURL:" + page + "\r\n"
	markup := `<img alt="茶杯" src="https://i.pinimg.com/236x/b.jpg" srcset="https://i.pinimg.com/236x/b.jpg 236w, https://i.pinimg.com/1200x/b.jpg 1200w, https://elsewhere.test/b.jpg 1600w"><img src="https://i.pinimg.com/unrelated.jpg">`
	drop := browserPin(map[string]string{"text/html": header + markup})
	if drop != (webPin{Image: image, Pin: page, Name: "茶杯"}) {
		t.Fatalf("missing source or full-size image: %+v", drop)
	}
	drop = browserPin(map[string]string{"text/html": header + `<a href="/pin/456/">` + markup + `</a>`})
	if drop.Pin != "https://www.pinterest.com/pin/456/" {
		t.Fatalf("dragged card should take precedence over the source page: %+v", drop)
	}
	drop = browserPin(map[string]string{"text/plain": "https://example.test/image.png"})
	if drop != (webPin{}) {
		t.Fatalf("unsupported link accepted: %+v", drop)
	}
}

func TestPinterestImageMetadataInBody(t *testing.T) {
	const image = "https://i.pinimg.com/1200x/b.jpg"
	source := `<html><head><meta property="og:image" content="https://example.test/other.jpg"></head><body><meta content="` + image + `" property="og:image"></body></html>`
	if got := pinPageImage(strings.NewReader(source)); got != image {
		t.Fatalf("missing Pinterest image metadata after the head: %q", got)
	}
}
