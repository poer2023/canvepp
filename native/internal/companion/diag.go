package companion

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"syscall"

	"golang.org/x/net/websocket"
)

var logger atomic.Pointer[func(string, ...any)]

// SetLogger installs the process-wide companion diagnostic sink.
func SetLogger(fn func(format string, args ...any)) {
	if fn == nil {
		logger.Store(nil)
		return
	}
	logger.Store(&fn)
}

func diagf(format string, args ...any) {
	if fn := logger.Load(); fn != nil {
		(*fn)(format, args...)
	}
}

// IsFingerprintMismatch reports whether a pinned TLS connection rejected the host.
func IsFingerprintMismatch(err error) bool { return errors.Is(err, errFingerprintMismatch) }

// ErrorReason describes a failure without emitting URL, request or response text.
func ErrorReason(err error) string {
	var timeout interface{ Timeout() bool }
	var dns *net.DNSError
	var problem *Problem
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &problem) && problem != nil:
		return fmt.Sprintf("http_status=%d", problem.Status)
	case IsFingerprintMismatch(err):
		return "tls_fingerprint_mismatch"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	case errors.Is(err, io.EOF):
		return "peer_eof"
	case errors.Is(err, net.ErrClosed):
		return "socket_closed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection_reset"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "unreachable"
	case errors.As(err, &dns):
		return "dns_failure"
	case errors.Is(err, websocket.ErrBadStatus):
		return "websocket_upgrade_refused"
	default:
		return fmt.Sprintf("%T", err)
	}
}

// DiagnosticID returns a short, log-safe prefix of a project or version ID.
func DiagnosticID(id string) string {
	id = id[:min(len(id), 8)]
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return "-"
		}
	}
	if id == "" {
		return "-"
	}
	return id
}

// DiagnosticOrigins validates strings read from persisted or discovered state
// before sending them to a diagnostic sink.
func DiagnosticOrigins(addresses []string) []string {
	var safe []string
	for _, address := range addresses {
		if origin, err := parseOrigin(address, 0); err == nil {
			safe = append(safe, origin)
		}
	}
	return safe
}

type diagnosticResponse struct {
	http.ResponseWriter
	request *http.Request
	reason  string
}

func (w *diagnosticResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *diagnosticResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *diagnosticResponse) WriteHeader(status int) {
	if status >= 300 {
		method, path := diagnosticRoute(w.request)
		reason := w.reason
		if reason == "" {
			reason = http.StatusText(status)
		}
		if path == pairPath {
			diagf("pair rejected remote=%s status=%d msg=%q", w.request.RemoteAddr, status, reason)
		} else {
			diagf("request failed method=%s path=%s remote=%s status=%d err=%q",
				method, path, w.request.RemoteAddr, status, reason)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func diagnosticRoute(r *http.Request) (method, path string) {
	switch r.Method {
	case http.MethodGet, http.MethodPost:
		method = r.Method
	default:
		method = "other"
	}
	switch r.URL.Path {
	case pairPath, projectsPath, boardPath, thumbnailPath, selectionPath, commandPath, receiptPath, eventsPath:
		path = r.URL.Path
	default:
		path = "unknown"
	}
	return method, path
}
