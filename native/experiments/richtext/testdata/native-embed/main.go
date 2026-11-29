// This compile probe shows why nsview.Native cannot take the SDK editor view.
package main

import (
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/ui/richeditor"
)

func embed(c *ui.Context) {
	ui.Native(c, richeditor.View{}).Absolute()
}

func main() {}
