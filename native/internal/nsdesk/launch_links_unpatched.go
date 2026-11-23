//go:build !canvepp_desktop

package nsdesk

import "github.com/nsgo-dev/nsgo"

// The upstream SDK supports application links on macOS.
func OpenLinkSchemes(...string) []nsgo.Option { return nil }
