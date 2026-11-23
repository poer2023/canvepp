//go:build !windows && (!darwin || !cgo)

package nsdesk

import "errors"

func writeCards(item CardClipboard, previous uint64) (uint64, error) {
	if previous != 0 {
		return 0, errors.New("系统剪贴板不支持附加格式")
	}
	if workspace != nil {
		Clipboard.WriteText(item.Text)
		return 0, nil
	}
	return 0, errors.New("剪贴板尚未就绪")
}

func readCards() []byte { return nil }
