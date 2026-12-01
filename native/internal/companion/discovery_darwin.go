//go:build darwin && cgo

package companion

/*
#include <stdlib.h>
typedef struct CVBrowse CVBrowse;
CVBrowse *cvBrowseStart(int *err);
int cvBrowsePoll(CVBrowse *, int milliseconds);
int cvBrowseCount(CVBrowse *);
const char *cvBrowseHost(CVBrowse *, int);
int cvBrowsePort(CVBrowse *, int);
void cvBrowseClose(CVBrowse *);
*/
import "C"

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Use Apple's system DNS-SD browser so iOS can apply its Bonjour service declaration.
func Discover(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var code C.int
	b := C.cvBrowseStart(&code)
	if b == nil {
		return nil, fmt.Errorf("Bonjour 发现失败 (%d)", code)
	}
	defer C.cvBrowseClose(b)
	until := time.Now().Add(2 * time.Second)
	for time.Now().Before(until) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if code := C.cvBrowsePoll(b, 100); code != 0 {
			return nil, fmt.Errorf("Bonjour 连接失败 (%d)", code)
		}
	}
	var addresses []string
	for i, n := C.int(0), C.cvBrowseCount(b); i < n; i++ {
		host := strings.TrimSuffix(C.GoString(C.cvBrowseHost(b, i)), ".")
		if host != "" {
			addresses = append(addresses, "https://"+net.JoinHostPort(host, strconv.Itoa(int(C.cvBrowsePort(b, i)))))
		}
	}
	slices.Sort(addresses)
	return slices.Compact(addresses), nil
}
