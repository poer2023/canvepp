//go:build canvepp_desktop

package nsdesk

import "github.com/nsgo-dev/nsgo"

func OpenLinkSchemes(schemes ...string) []nsgo.Option {
	return []nsgo.Option{nsgo.OpenLinkSchemes(schemes...)}
}
