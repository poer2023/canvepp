//go:build !darwin || !cgo

package main

import "canvepp/native/internal/nsdesk"

func prepareAssistantWindow(*nsdesk.Window) {}
