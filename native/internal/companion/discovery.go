package companion

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/grandcat/zeroconf"
)

const bonjourService = "_canvepp._tcp"

// Advertise publishes only the service endpoint. Discovery never grants access.
func Advertise(port int) (func(), error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("无效的连接端口 %d", port)
	}
	name, _ := os.Hostname()
	name = strings.TrimSuffix(name, ".local")
	if name == "" {
		name = "Canvepp"
	}
	server, err := zeroconf.Register(name, bonjourService, "local.", port, []string{"v=1"}, nil)
	if err != nil {
		return nil, err
	}
	return sync.OnceFunc(server.Shutdown), nil
}
