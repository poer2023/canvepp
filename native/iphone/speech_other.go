//go:build !ios || !cgo

package main

import "errors"

func startSpeech(func(string, bool), func(error)) error {
	return errors.New("请在 iPhone 上使用麦克风，或输入文字")
}
func stopSpeech()   {}
func cancelSpeech() {}
