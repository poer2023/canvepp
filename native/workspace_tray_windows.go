package main

import (
	_ "embed"

	"canvepp/native/internal/nsdesk"
)

//go:embed assets/canvepp-icon.png
var workspaceTrayIcon []byte

func newWorkspaceTray(_, title string, open, quit func()) (*nsdesk.Tray, error) {
	return nsdesk.NewWorkspaceTray(title, workspaceTrayIcon, open, quit), nil
}
