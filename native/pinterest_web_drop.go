package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func browserPin(data map[string]string) webPin {
	var pin webPin
	addURL := func(raw string) {
		raw = strings.TrimSpace(raw)
		if validPinPage(raw) && pin.Pin == "" {
			pin.Pin = raw
		}
		if pinImageURL(raw) && pin.Image == "" {
			pin.Image = raw
		}
	}
	for _, format := range []string{"text/uri-list", "text/plain"} {
		b := data[format]
		if len(b) > 8192 {
			continue
		}
		for _, line := range strings.Split(b, "\n") {
			addURL(line)
		}
	}
	if raw := data["text/html"]; raw != "" && len(raw) <= 1<<20 {
		var page *url.URL
		header, _, _ := strings.Cut(raw, "<")
		for _, line := range strings.Split(header, "\n") {
			if value, ok := strings.CutPrefix(line, "SourceURL:"); ok && pinterestURL(strings.TrimSpace(value)) {
				page, _ = url.Parse(strings.TrimSpace(value))
				break
			}
		}
		t := html.NewTokenizer(strings.NewReader(raw))
		fromHTML := false
		for {
			k := t.Next()
			if k == html.ErrorToken {
				break
			}
			if k != html.StartTagToken && k != html.SelfClosingTagToken {
				continue
			}
			tok := t.Token()
			if tok.Data == "img" && !fromHTML {
				image, name := browserPinImage(tok.Attr)
				if image != "" {
					pin.Image, pin.Name, fromHTML = image, name, true
				}
			}
			for _, a := range tok.Attr {
				if tok.Data == "a" && a.Key == "href" {
					if page != nil {
						if target, err := page.Parse(a.Val); err == nil {
							addURL(target.String())
						}
					} else {
						addURL(a.Val)
					}
				}
			}
		}
		if page != nil {
			addURL(page.String())
		}
	}
	return pin
}

func browserPinImage(attrs []html.Attribute) (image, name string) {
	var srcset string
	for _, a := range attrs {
		switch a.Key {
		case "src":
			if pinImageURL(a.Val) {
				image = a.Val
			}
		case "srcset":
			srcset = a.Val
		case "alt":
			name = a.Val
		}
	}
	if large := pinFromSrcset(srcset); large != "" {
		image = large
	}
	return
}

func pinFromSrcset(raw string) string {
	var best string
	var highest float64
	for _, candidate := range strings.Split(raw, ",") {
		fields := strings.Fields(candidate)
		if len(fields) == 0 || !pinImageURL(fields[0]) {
			continue
		}
		size := 1.0
		if len(fields) == 2 {
			size, _ = strconv.ParseFloat(strings.TrimRight(fields[1], "wx"), 64)
		}
		if size > highest {
			best, highest = fields[0], size
		}
	}
	return best
}

func (a *desktop) importBrowserPin(e *Editor, at Point, p webPin) {
	if p.Image == "" && p.Pin == "" {
		return
	}
	a.prepareMaterialBrowser()
	if p.Image != "" && p.Pin != "" {
		a.importPinInto(e, at, p.Image, p.Pin, p.Name)
		return
	}
	source := p.Pin
	if source == "" {
		source = p.Image
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "Pinterest 图片"
	}
	if n := []rune(name); len(n) > 140 {
		name = string(n[:140])
	}
	downloads := &a.materials.pinDownloads
	a.importMaterialInto(e, at, "pinterest", digest([]byte(source)), name, source, func(ctx context.Context) ([]byte, error) {
		raw := p.Image
		if raw == "" {
			var err error
			raw, err = linkedPinImage(ctx, p.Pin)
			if err != nil {
				return nil, err
			}
		}
		return downloads.download(ctx, raw)
	})
}

// Chrome can offer only the Pin link when the user grabs its surrounding
// anchor. Resolve that single public Pin; protected images can be dragged
// directly from the open Pin. No browser credentials are copied to the app.
func linkedPinImage(ctx context.Context, link string) (string, error) {
	if !validPinPage(link) {
		return "", errors.New("无效的 Pin 链接")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", err
	}
	client := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !validPinPage(r.URL.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("无法读取 Pin，请重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		if image := pinPageImage(resp.Body); image != "" {
			return image, nil
		}
	}
	return "", errors.New("请在浏览器中复制这张 Pin 的图片，再粘贴到画布")
}

// Pinterest can emit its Open Graph tags after the body has started.
func pinPageImage(body io.Reader) string {
	t := html.NewTokenizer(io.LimitReader(body, 2<<20))
	for {
		k := t.Next()
		if k == html.ErrorToken {
			return ""
		}
		if k != html.StartTagToken && k != html.SelfClosingTagToken {
			continue
		}
		tok := t.Token()
		if tok.Data != "meta" {
			continue
		}
		var property, content string
		for _, attr := range tok.Attr {
			switch attr.Key {
			case "property":
				property = attr.Val
			case "content":
				content = attr.Val
			}
		}
		if property == "og:image" && pinImageURL(content) {
			return content
		}
	}
}
