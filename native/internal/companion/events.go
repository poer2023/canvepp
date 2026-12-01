package companion

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

const (
	eventHeartbeat    = 12 * time.Second
	eventReadTimeout  = 3 * eventHeartbeat
	eventWriteTimeout = 3 * time.Second
	maxEventFrame     = 32 << 10
)

type eventSocketKey struct{}

func rememberEventSocket(ctx context.Context, conn net.Conn) context.Context {
	return context.WithValue(ctx, eventSocketKey{}, conn)
}

type eventStream struct {
	token  [sha256.Size]byte
	socket net.Conn
	queue  chan Event
	done   chan struct{}
}

// Broadcast queues a state invalidation. Slow consumers reconnect and refetch
// instead of holding up the desktop or silently missing a change.
func (h *Host) Broadcast(event Event) {
	if event.Type == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for stream := range h.streams {
		select {
		case stream.queue <- event:
		default:
			h.closeStreamLocked(stream)
		}
	}
}

func (h *Host) closeStreamLocked(stream *eventStream) {
	if _, exists := h.streams[stream]; exists {
		delete(h.streams, stream)
		close(stream.done)
		// Closing the underlying TCP socket unblocks even an in-flight TLS write.
		_ = stream.socket.Close()
	}
}

func (h *Host) serveEvents(run *hostRun, token [sha256.Size]byte, w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		writeProblem(w, http.StatusBadRequest, "companion events require a WebSocket upgrade")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !strings.EqualFold(origin, "https://"+r.Host) {
		writeProblem(w, http.StatusForbidden, "invalid companion event origin")
		return
	}
	conn, ok := r.Context().Value(eventSocketKey{}).(*tls.Conn)
	if !ok {
		writeProblem(w, http.StatusInternalServerError, "companion event connection unavailable")
		return
	}
	stream := &eventStream{token: token, socket: conn.NetConn(), queue: make(chan Event, 64), done: make(chan struct{})}
	h.mu.Lock()
	_, granted := h.devices[token]
	if h.run != run || !granted {
		h.mu.Unlock()
		unauthorized(w)
		return
	}
	// Reconcile the client's initial HTTP snapshot with changes made before it subscribed.
	stream.queue <- Event{Type: "projects"}
	h.streams[stream] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.closeStreamLocked(stream)
		h.mu.Unlock()
	}()
	server := websocket.Server{Handler: func(ws *websocket.Conn) { stream.send(ws) }}
	server.ServeHTTP(w, r)
}

func (s *eventStream) send(ws *websocket.Conn) {
	peerDone := make(chan struct{})
	go func() {
		defer close(peerDone)
		// The stream is read-only. Read handles control frames and returns if the
		// client disconnects or attempts to send application data.
		var unexpected [1]byte
		_, _ = ws.Read(unexpected[:])
	}()
	heartbeat := time.NewTicker(eventHeartbeat)
	defer heartbeat.Stop()
	for {
		var event Event
		select {
		case <-s.done:
			return
		case <-peerDone:
			return
		case event = <-s.queue:
		case <-heartbeat.C:
			// A blank event is an on-wire keepalive and is not delivered to callers.
		}
		_ = ws.SetWriteDeadline(time.Now().Add(eventWriteTimeout))
		if err := websocket.JSON.Send(ws, event); err != nil {
			return
		}
	}
}

// Events connects to an available host address and delivers invalidations in
// order. On disconnect it returns, so the caller can reconnect and refetch.
func (c *Client) Events(ctx context.Context, fn func(Event)) error {
	if fn == nil {
		return errors.New("companion events require a callback")
	}
	start := int(c.preferred.Load())
	var failures []error
	for offset := range len(c.addresses) {
		if err := ctx.Err(); err != nil {
			return err
		}
		index := (start + offset) % len(c.addresses)
		origin := c.addresses[index]
		conn, err := dialPinned(ctx, origin.Host, c.fingerprint)
		if err == nil {
			var ws *websocket.Conn
			ws, err = c.upgradeEvents(ctx, conn, origin)
			if err == nil {
				c.preferred.Store(int32(index))
				return receiveEvents(ctx, conn, ws, fn)
			}
			_ = conn.NetConn().Close()
			if errors.Is(err, websocket.ErrBadStatus) {
				return fmt.Errorf("companion host refused the event stream: %w", err)
			}
		}
		failures = append(failures, fmt.Errorf("%s: %w", origin.Host, err))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("could not connect to companion events: %w", errors.Join(failures...))
}

func (c *Client) upgradeEvents(ctx context.Context, conn *tls.Conn, origin url.URL) (*websocket.Conn, error) {
	endpoint := origin
	endpoint.Scheme, endpoint.Path = "wss", eventsPath
	if ip, err := netip.ParseAddr(origin.Hostname()); err == nil && ip.Zone() != "" {
		origin.Host = net.JoinHostPort(ip.WithZone("").String(), origin.Port())
	}
	config, err := websocket.NewConfig(endpoint.String(), origin.String())
	if err != nil {
		return nil, err
	}
	config.Header.Set("Authorization", "Bearer "+c.token)
	_ = conn.SetDeadline(time.Now().Add(connectTimeout))
	stop := context.AfterFunc(ctx, func() { _ = conn.NetConn().Close() })
	defer stop()
	ws, err := websocket.NewClient(config, conn)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ws, nil
}

func receiveEvents(ctx context.Context, conn *tls.Conn, ws *websocket.Conn, fn func(Event)) error {
	defer conn.NetConn().Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.NetConn().Close() })
	defer stop()
	ws.MaxPayloadBytes = maxEventFrame
	for ctx.Err() == nil {
		_ = ws.SetReadDeadline(time.Now().Add(eventReadTimeout))
		var event Event
		if err := websocket.JSON.Receive(ws, &event); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("companion event stream disconnected: %w", err)
		}
		if event.Type != "" && ctx.Err() == nil {
			fn(event)
		}
	}
	return ctx.Err()
}
