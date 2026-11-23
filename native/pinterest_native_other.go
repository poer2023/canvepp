//go:build !darwin || !cgo

package main

import "github.com/nsgo-dev/nsgo"

const pinterestComponent = "canvepp/pinterest"

func pinterestEmbeddedAvailable() bool      { return false }
func pinterestNativeOptions() []nsgo.Option { return nil }
