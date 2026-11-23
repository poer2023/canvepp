package main

import (
	"net/url"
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
