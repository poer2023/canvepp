//go:build ios && cgo

package main

/*
#cgo LDFLAGS: -framework Foundation -framework AVFoundation -framework Speech -framework UIKit
#include <stdint.h>
void cvSpeechBegin(uint64_t id);
void cvSpeechFinish(uint64_t id);
void cvSpeechCancel(uint64_t id);
*/
import "C"

import (
	"errors"
	"sync"
)

var speechSession struct {
	sync.Mutex
	sequence uint64
	active   uint64
	text     func(string, bool)
	failed   func(error)
}

func startSpeech(onText func(string, bool), onError func(error)) error {
	speechSession.Lock()
	defer speechSession.Unlock()
	if speechSession.active != 0 {
		return errors.New("正在识别上一段语音")
	}
	speechSession.sequence++
	speechSession.active = speechSession.sequence
	speechSession.text, speechSession.failed = onText, onError
	C.cvSpeechBegin(C.uint64_t(speechSession.active))
	return nil
}

func stopSpeech() {
	speechSession.Lock()
	defer speechSession.Unlock()
	if speechSession.active != 0 {
		C.cvSpeechFinish(C.uint64_t(speechSession.active))
	}
}

func cancelSpeech() {
	speechSession.Lock()
	defer speechSession.Unlock()
	if speechSession.active != 0 {
		C.cvSpeechCancel(C.uint64_t(speechSession.active))
	}
	speechSession.active, speechSession.text, speechSession.failed = 0, nil, nil
}

//export cvSpeechResult
func cvSpeechResult(id C.uint64_t, raw *C.char, final C.int, failure *C.char) {
	speechSession.Lock()
	if speechSession.active != uint64(id) {
		speechSession.Unlock()
		return
	}
	onText, onError := speechSession.text, speechSession.failed
	if final != 0 || failure != nil {
		speechSession.active, speechSession.text, speechSession.failed = 0, nil, nil
	}
	speechSession.Unlock()
	if failure != nil {
		if onError != nil {
			onError(errors.New(C.GoString(failure)))
		}
		return
	}
	if onText != nil {
		onText(C.GoString(raw), final != 0)
	}
}
