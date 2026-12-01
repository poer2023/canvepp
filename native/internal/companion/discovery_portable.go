//go:build !darwin || !cgo

package companion

import (
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"
)

func Discover(ctx context.Context) ([]string, error) {
	browse, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	resolver, err := zeroconf.NewResolver()
	if err != nil {
		return nil, err
	}
	entries := make(chan *zeroconf.ServiceEntry)
	if err := resolver.Browse(browse, bonjourService, "local.", entries); err != nil {
		return nil, err
	}
	var addresses []string
	for entry := range entries {
		host := strings.TrimSuffix(entry.HostName, ".")
		if host != "" && entry.Port > 0 && entry.Port <= 65535 {
			addresses = append(addresses, "https://"+net.JoinHostPort(host, strconv.Itoa(entry.Port)))
		}
	}
	slices.Sort(addresses)
	return slices.Compact(addresses), ctx.Err()
}
