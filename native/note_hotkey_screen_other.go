//go:build !darwin && !windows

package main

import "canvepp/native/internal/nsdesk"

func quickNoteWorkArea() nsdesk.Rectangle { return nsdesk.Screen.PrimaryDisplay().WorkArea }
