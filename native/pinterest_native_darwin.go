//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework WebKit -framework AppKit
#include <stdint.h>
#include <stdlib.h>
uintptr_t canveppNewPinterest(uintptr_t, const char *, int);
uintptr_t canveppPinterestView(uintptr_t);
void canveppPinterestCommand(uintptr_t, const char *, const char *);
void canveppClosePinterest(uintptr_t);
*/
import "C"

import (
	"encoding/json"
	"runtime/cgo"
	"unsafe"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const pinterestComponent = "canvepp/pinterest"

func pinterestEmbeddedAvailable() bool { return true }

func pinterestNativeOptions() []nsgo.Option {
	return []nsgo.Option{nsgo.Component(pinterestComponent, newPinterestNative)}
}

type pinterestNative struct {
	context *core.NativeContext
	handle  cgo.Handle
	host    C.uintptr_t
	started bool
}

func newPinterestNative(context *core.NativeContext) core.NativeComponent {
	view := &pinterestNative{context: context}
	view.handle = cgo.NewHandle(view)
	script := C.CString(pinterestImportScript)
	defer C.free(unsafe.Pointer(script))
	var persistent C.int
	if core.App().ID == "app.canvepp.native" {
		persistent = 1
	}
	view.host = C.canveppNewPinterest(C.uintptr_t(view.handle), script, persistent)
	return view
}

func (v *pinterestNative) View() any { return uintptr(C.canveppPinterestView(v.host)) }
func (v *pinterestNative) SetProp(name string, value any) {
	// Subsequent start values are for the next mount. Loading them in the
	// current view would interrupt WebKit's own redirects and form navigation.
	if name == "start" && !v.started {
		v.started = true
		raw, _ := value.(string)
		if !pinterestURL(raw) {
			raw = pinterestHome
		}
		v.Command("load", raw)
	}
}
func (v *pinterestNative) Command(name string, args any) {
	raw, _ := args.(string)
	if name == "load" && !pinterestURL(raw) {
		return
	}
	key, input := C.CString(name), C.CString(raw)
	defer C.free(unsafe.Pointer(key))
	defer C.free(unsafe.Pointer(input))
	C.canveppPinterestCommand(v.host, key, input)
}
func (v *pinterestNative) Close() {
	C.canveppClosePinterest(v.host)
	v.handle.Delete()
}

//export canveppPinterestAllow
func canveppPinterestAllow(handle C.uintptr_t, source, destination *C.char, user, popup C.int) C.int {
	v := cgo.Handle(handle).Value().(*pinterestNative)
	from, to := C.GoString(source), C.GoString(destination)
	click := user != 0
	if pinterestLoginNavigation(from, to, popup != 0) {
		v.context.Emit("login-blocked", nil)
		return 0
	}
	if pinterestURL(to) {
		if popup != 0 && !pinterestPopupInPlace(from, to, click) {
			return 0
		}
		return 1
	}
	if _, ok := pinFromNavigation(from, to, click); ok {
		v.context.Emit("import", pinterestLink{from, to, click})
	} else if click && safeExternalPage(to) && pinterestURL(from) {
		v.context.Emit("external", to)
	}
	return 0
}

//export canveppPinterestEvent
func canveppPinterestEvent(handle C.uintptr_t, event, data *C.char, back, forward C.int) {
	v := cgo.Handle(handle).Value().(*pinterestNative)
	switch C.GoString(event) {
	case "navigation":
		v.context.Emit("navigation", pinterestNavigation{C.GoString(data), back != 0, forward != 0})
	case "pin":
		var pin webPin
		_ = json.Unmarshal([]byte(C.GoString(data)), &pin)
		v.context.Emit("pin", pin)
	case "load-error":
		v.context.Emit("load-error", nil)
	}
}
