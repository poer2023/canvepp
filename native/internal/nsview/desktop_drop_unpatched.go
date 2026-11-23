//go:build !canvepp_desktop

package nsview

import "github.com/nsgo-dev/nsgo/core"

func bindDesktopDrop(*core.View, func() Element, func()) {}
