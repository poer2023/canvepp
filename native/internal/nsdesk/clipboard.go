package nsdesk

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

type clipboardService struct{}

var Clipboard clipboardService

func (clipboardService) WriteText(text string) {
	workspace.scope.SetClipboard(text)
}
func (clipboardService) ReadText(done func(string)) { workspace.scope.ReadClipboard(done) }
func (clipboardService) ReadImage(done func([]byte, error)) {
	workspace.scope.ReadClipboardImage(func(image core.ClipboardImage, _ bool, err error) {
		done(image.PNG, err)
	})
}
func (clipboardService) ReadFiles(done func([]string)) {
	workspace.scope.ReadClipboardFiles(func(uris []string) {
		paths := make([]string, 0, len(uris))
		for _, raw := range uris {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "file" {
				continue
			}
			p := u.Path
			if runtime.GOOS == "windows" {
				if u.Host != "" {
					p = "//" + u.Host + p
				} else {
					p = strings.TrimPrefix(p, "/")
				}
			}
			if filepath.IsAbs(p) {
				paths = append(paths, filepath.FromSlash(p))
			}
		}
		done(paths)
	})
}
