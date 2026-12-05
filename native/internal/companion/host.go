package companion

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	invitePrefix = "canvepp://pair#"
	inviteTTL    = 5 * time.Minute
	maxInvite    = 8 << 10
	maxJSONBody  = 1 << 20

	pairPath      = "/v1/pair"
	projectsPath  = "/v1/projects"
	boardPath     = "/v1/board"
	thumbnailPath = "/v1/thumbnail"
	selectionPath = "/v1/selection"
	commandPath   = "/v1/command"
	receiptPath   = "/v1/receipt"
	eventsPath    = "/v1/events"
)

type pairingInvite struct {
	Version     int      `json:"v"`
	Fingerprint string   `json:"fingerprint"`
	Code        string   `json:"code"`
	Addresses   []string `json:"addresses"`
}

type pairRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type pairResponse struct {
	Token string `json:"token"`
}

type hostRun struct {
	listener net.Listener
	server   *http.Server
	lock     *os.File
	ctx      context.Context
	cancel   context.CancelFunc
}

// Host serves the local Canvepp backend and owns its device grants.
type Host struct {
	dir         string
	backend     Backend
	certificate tls.Certificate
	fingerprint string
	readTimeout time.Duration

	mu      sync.Mutex
	run     *hostRun
	invites map[[sha256.Size]byte]time.Time
	devices grants
	streams map[*eventStream]struct{}
}

// NewHost opens or creates a host identity in a private application directory.
func NewHost(dir string, b Backend) (*Host, error) {
	if dir == "" || b == nil {
		return nil, errors.New("companion needs a state directory and a backend")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := openStateLock(dir)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	cert, err := loadIdentity(dir)
	if err != nil {
		return nil, fmt.Errorf("load companion host identity: %w", err)
	}
	devices, err := readGrants(dir)
	if err != nil {
		return nil, fmt.Errorf("load companion device grants: %w", err)
	}
	fingerprint := sha256.Sum256(cert.Certificate[0])
	return &Host{
		dir: dir, backend: b, certificate: cert, fingerprint: hex.EncodeToString(fingerprint[:]),
		readTimeout: 10 * time.Second,
		invites:     make(map[[sha256.Size]byte]time.Time), devices: devices, streams: make(map[*eventStream]struct{}),
	}, nil
}

// Start opens the TLS listener. An empty bind uses DefaultPort on private interfaces.
func (h *Host) Start(bind string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run != nil {
		return errors.New("companion host is already running")
	}
	if bind == "" {
		bind = ":" + strconv.Itoa(DefaultPort)
	}
	lock, err := openStateLock(h.dir)
	if err != nil {
		return err
	}
	devices, err := readGrants(h.dir)
	if err != nil {
		_ = lock.Close()
		return fmt.Errorf("load companion device grants: %w", err)
	}
	listener, err := net.Listen("tcp", bind)
	if err != nil {
		_ = lock.Close()
		return fmt.Errorf("bind companion host: %w", err)
	}
	bound := listener.Addr().(*net.TCPAddr).AddrPort().Addr()
	if !bound.IsUnspecified() && !privateIP(bound) {
		_ = listener.Close()
		_ = lock.Close()
		return errors.New("companion bind address must be local or private")
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &hostRun{listener: listener, lock: lock, ctx: ctx, cancel: cancel}
	run.server = &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.serve(run, w, r) }),
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{h.certificate}, MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
		},
		Protocols:         http1(), // WebSocket upgrades use HTTP/1.1 hijacking.
		BaseContext:       func(net.Listener) context.Context { return run.ctx },
		ConnContext:       rememberEventSocket,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       h.readTimeout,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       45 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	h.devices = devices
	h.run = run
	origins, err := advertisedOrigins(listener.Addr().(*net.TCPAddr).AddrPort())
	diagf("host started bind=%s advertised=%v", listener.Addr(), origins)
	if err != nil {
		diagf("advertised addresses unavailable err=%s", ErrorReason(err))
	}
	go func() {
		_ = run.server.ServeTLS(privateListener{listener}, "", "")
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.run == run {
			_ = h.stopLocked()
		}
	}()
	return nil
}

// Invite creates a single-use link for the current listener. Nil advertises
// its available private network endpoints with the actual bound port.
func (h *Host) Invite(addresses []string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run == nil {
		return "", errors.New("companion host is offline")
	}
	bound := h.run.listener.Addr().(*net.TCPAddr).AddrPort()
	var err error
	if addresses == nil {
		addresses, err = advertisedOrigins(bound)
	} else {
		addresses, err = parseOrigins(addresses, int(bound.Port()))
	}
	if err != nil {
		return "", err
	}
	code, err := newSecret()
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(pairingInvite{Version, h.fingerprint, code, addresses})
	if err != nil {
		return "", err
	}
	link := invitePrefix + base64.RawURLEncoding.EncodeToString(encoded)
	if len(link) > maxInvite {
		return "", errors.New("companion invitation exceeds the maximum length")
	}
	now := time.Now()
	for key, expires := range h.invites {
		if !now.Before(expires) {
			delete(h.invites, key)
		}
	}
	hash, _ := secretHash(code)
	h.invites[hash] = now.Add(inviteTTL)
	diagf("invite created addresses=%v", addresses)
	return link, nil
}

// Devices lists the paired devices without returning their secrets.
func (h *Host) Devices() []Device {
	h.mu.Lock()
	defer h.mu.Unlock()
	devices := make([]Device, 0, len(h.devices))
	for _, device := range h.devices {
		devices = append(devices, device)
	}
	slices.SortFunc(devices, func(a, b Device) int {
		if a.Name == b.Name {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return devices
}

// Revoke persists removal of the grant and disconnects its open event streams.
func (h *Host) Revoke(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run == nil {
		lock, err := openStateLock(h.dir)
		if err != nil {
			return err
		}
		defer lock.Close()
		devices, err := readGrants(h.dir)
		if err != nil {
			return err
		}
		h.devices = devices
	}
	for token, device := range h.devices {
		if device.ID != id {
			continue
		}
		next := maps.Clone(h.devices)
		delete(next, token)
		if err := writeGrants(h.dir, next); err != nil {
			return fmt.Errorf("save companion revocation: %w", err)
		}
		h.devices = next
		for stream := range h.streams {
			if stream.token == token {
				h.closeStreamLocked(stream)
			}
		}
		return nil
	}
	return &Problem{Status: http.StatusNotFound, Message: "paired companion device not found"}
}

// Close shuts down the listener and existing streams. Device grants survive the shutdown.
func (h *Host) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run == nil {
		return nil
	}
	return h.stopLocked()
}

func (h *Host) stopLocked() error {
	run := h.run
	h.run = nil
	clear(h.invites)
	run.cancel()
	for stream := range h.streams {
		h.closeStreamLocked(stream)
	}
	// Close the bound socket even if ServeTLS has yet to register it.
	serverErr := run.server.Close()
	listenerErr := run.listener.Close()
	if errors.Is(listenerErr, net.ErrClosed) {
		listenerErr = nil
	}
	diagf("host stopped")
	return errors.Join(serverErr, listenerErr, run.lock.Close())
}

func (h *Host) serve(run *hostRun, w http.ResponseWriter, r *http.Request) {
	w = &diagnosticResponse{ResponseWriter: w, request: r}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.TLS == nil || r.URL.IsAbs() || r.URL.RawPath != "" {
		writeProblem(w, http.StatusBadRequest, "invalid companion request")
		return
	}
	if r.URL.Path == pairPath {
		if expectMethod(w, r, http.MethodPost) {
			h.servePair(run, w, r)
		}
		return
	}
	token, ok := requestToken(r)
	if !ok || !h.authorized(run, token) {
		unauthorized(w)
		return
	}

	method := http.MethodGet
	if r.URL.Path == selectionPath || r.URL.Path == commandPath {
		method = http.MethodPost
	}
	if !expectMethod(w, r, method) {
		return
	}
	var result any
	var err error
	ctx := r.Context()
	query := r.URL.Query()
	switch r.URL.Path {
	case projectsPath:
		result, err = h.backend.Projects(ctx)
	case boardPath:
		result, err = h.backend.Board(ctx, query.Get("projectId"))
	case thumbnailPath:
		version := query.Get("assetVersionId")
		if version == "" {
			version = query.Get("nodeId")
		}
		data, contentType, err := h.backend.Thumbnail(ctx, query.Get("projectId"), version)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		if contentType == "" {
			contentType = http.DetectContentType(data)
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
		return
	case selectionPath:
		var selection Selection
		if !readJSON(w, r, &selection) {
			return
		}
		if !h.authorized(run, token) {
			unauthorized(w)
			return
		}
		result, err = h.backend.Select(ctx, selection)
	case commandPath:
		var command Command
		if !readJSON(w, r, &command) {
			return
		}
		if !h.authorized(run, token) {
			unauthorized(w)
			return
		}
		result, err = h.backend.Execute(ctx, command)
	case receiptPath:
		result, err = h.backend.Receipt(ctx, query.Get("commandId"))
	case eventsPath:
		h.serveEvents(run, token, w, r)
		return
	default:
		writeProblem(w, http.StatusNotFound, "companion endpoint not found")
		return
	}
	if err != nil {
		writeBackendError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Host) authorized(run *hostRun, token [sha256.Size]byte) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, granted := h.devices[token]
	return h.run == run && granted
}

func (h *Host) servePair(run *hostRun, w http.ResponseWriter, r *http.Request) {
	var request pairRequest
	if !readJSON(w, r, &request) {
		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = "iPhone"
	}
	if len(name) > 128 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		writeProblem(w, http.StatusBadRequest, "invalid companion device name")
		return
	}
	code, ok := secretHash(request.Code)
	if !ok {
		writeProblem(w, http.StatusUnauthorized, "invalid or expired companion invitation")
		return
	}
	token, err := h.redeem(run, code, name)
	if err != nil {
		writeBackendError(w, err)
		return
	}
	// The device name is supplied by the peer and can contain arbitrary text.
	diagf("pair accepted remote=%s", r.RemoteAddr)
	writeJSON(w, http.StatusOK, pairResponse{Token: token})
}

func (h *Host) redeem(run *hostRun, code [sha256.Size]byte, name string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run != run || !time.Now().Before(h.invites[code]) {
		return "", &Problem{Status: http.StatusUnauthorized, Message: "invalid or expired companion invitation"}
	}
	id, err := newSecret()
	if err != nil {
		return "", err
	}
	token, err := newSecret()
	if err != nil {
		return "", err
	}
	key, _ := secretHash(token)
	next := maps.Clone(h.devices)
	next[key] = Device{ID: id, Name: name}
	if err := writeGrants(h.dir, next); err != nil {
		return "", err
	}
	h.devices = next
	delete(h.invites, code)
	return token, nil
}

func requestToken(r *http.Request) ([sha256.Size]byte, bool) {
	values := r.Header.Values("Authorization")
	if len(values) == 1 {
		scheme, token, found := strings.Cut(values[0], " ")
		if found && strings.EqualFold(scheme, "Bearer") {
			return secretHash(token)
		}
	}
	return [sha256.Size]byte{}, false
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeProblem(w, http.StatusUnauthorized, "companion device credential is missing or revoked")
}

func expectMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeProblem(w, http.StatusMethodNotAllowed, "unsupported companion request method")
	return false
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); contentType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "companion request requires JSON")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(dst)
	if err == nil {
		err = decoder.Decode(new(json.RawMessage))
		if err == io.EOF {
			return true
		}
	}
	var sizeErr *http.MaxBytesError
	if errors.As(err, &sizeErr) {
		writeProblem(w, http.StatusRequestEntityTooLarge, "companion request is too large")
	} else {
		writeProblem(w, http.StatusBadRequest, "invalid companion request JSON")
	}
	return false
}

func writeBackendError(w http.ResponseWriter, err error) {
	if writer, ok := w.(*diagnosticResponse); ok {
		writer.reason = ErrorReason(err)
	}
	var problem *Problem
	if errors.As(err, &problem) && problem != nil && problem.Status >= 400 && problem.Status <= 599 {
		writeProblem(w, problem.Status, problem.Message)
		return
	}
	writeProblem(w, http.StatusInternalServerError, "companion host could not complete the request")
}

func writeProblem(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, Problem{Status: status, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "companion host could not encode the response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func http1() *http.Protocols {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return protocols
}
