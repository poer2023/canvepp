//go:build (!darwin || !cgo) && (!windows || !amd64)

package noteview

import ui "canvepp/native/internal/nsview"

func taskInkBounds(string, ui.Font) (float32, float32, bool) {
	return 0, 0, false
}
