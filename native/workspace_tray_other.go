//go:build !windows

package main

import "canvepp/native/internal/nsdesk"

func newWorkspaceTray(string, string, func(), func()) (*nsdesk.Tray, error) {
	return nil, nil
}
