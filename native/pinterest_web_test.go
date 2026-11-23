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

func TestPinterestLoginHandoffTargets(t *testing.T) {
	for _, tc := range []struct {
		page, target string
		popup, login bool
	}{
		{pinterestHome, "https://accounts.google.com/o/oauth2/auth?state=website", true, true},
		{pinterestLoginURL, "https://accounts.google.com/gsi/select", false, true},
		{pinterestLoginURL, "about:blank", true, true},
		{pinterestHome, pinterestHome + "connect/google/", false, true},
		{pinterestHome, "https://accounts.google.com.evil.test/", true, false},
		{pinterestHome, "https://accounts.google.com@evil.test/", false, false},
		{"https://evil.test/", "https://accounts.google.com/", true, false},
		{pinterestHome, pinterestHome + "pin/123/", true, false},
		{pinterestHome, pinterestLoginURL, false, false},
	} {
		if got := pinterestLoginNavigation(tc.page, tc.target, tc.popup); got != tc.login {
			t.Errorf("handoff %s: got %t", tc.target, got)
		}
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
