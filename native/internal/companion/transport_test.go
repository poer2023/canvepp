package companion

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

var testProject = Project{ID: "画布/a?b&c", Name: "Test board"}

type testBackend struct {
	mu       sync.Mutex
	commands []Command
}

func (*testBackend) Projects(context.Context) ([]Project, error) { return []Project{testProject}, nil }

func (*testBackend) Board(_ context.Context, id string) (Board, error) {
	if id != testProject.ID {
		return Board{}, &Problem{Status: http.StatusConflict, Message: "board changed"}
	}
	return Board{Project: testProject, Revision: 7}, nil
}

func (*testBackend) Thumbnail(_ context.Context, project, node string) ([]byte, string, error) {
	return []byte(project + node), "image/png", nil
}

func (*testBackend) Select(_ context.Context, selection Selection) (Selection, error) {
	return selection, nil
}

func (b *testBackend) Execute(_ context.Context, command Command) (Receipt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.commands = append(b.commands, command)
	return accepted(command.ID), nil
}

func (b *testBackend) Receipt(_ context.Context, id string) (Receipt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, cmd := range b.commands {
		if cmd.ID == id {
			return accepted(id), nil
		}
	}
	return Receipt{}, &Problem{Status: http.StatusNotFound, Message: "unknown command"}
}

func accepted(id string) Receipt {
	return Receipt{CommandID: id, Status: "accepted", RunIDs: []string{"run"}}
}

func startTestHost(t *testing.T, dir string, backend Backend) *Host {
	t.Helper()
	host, err := NewHost(dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Close(); err != nil {
			t.Error(err)
		}
	})
	return host
}

func testInvite(t *testing.T, host *Host, addresses []string) string {
	t.Helper()
	link, err := host.Invite(addresses)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func pairTestDevice(t *testing.T, host *Host, name string) Credentials {
	t.Helper()
	keys, err := Pair(t.Context(), testInvite(t, host, nil), name)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func openTestClient(t *testing.T, keys Credentials) *Client {
	t.Helper()
	client, err := NewClient(keys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.transport.CloseIdleConnections)
	return client
}

func waitForStream(t *testing.T, host *Host) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		host.mu.Lock()
		ready := len(host.streams) > 0
		host.mu.Unlock()
		if ready {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("event stream did not register")
		}
	}
}

func TestPinnedTransportAndRevocation(t *testing.T) {
	dir := t.TempDir()
	backend := new(testBackend)
	host := startTestHost(t, dir, backend)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	link := testInvite(t, host, nil)
	keys, err := Pair(ctx, "\n"+link+"\n", " 验收 iPhone ")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://" + host.run.listener.Addr().String(); !reflect.DeepEqual(keys.Addresses, []string{want}) {
		t.Fatalf("address from bound listener: %v, want %s", keys.Addresses, want)
	}
	devices := host.Devices()
	if len(devices) != 1 || devices[0].ID == "" || devices[0].Name != "验收 iPhone" {
		t.Fatalf("paired devices: %#v", devices)
	}
	if _, err := Pair(ctx, link, "Replay"); Status(err) != http.StatusUnauthorized {
		t.Fatalf("reused invitation: %v", err)
	}
	secondKeys := pairTestDevice(t, host, "Spare iPhone")
	saved, err := os.ReadFile(filepath.Join(dir, devicesFile))
	if err != nil || bytes.Contains(saved, []byte(keys.Token)) || bytes.Contains(saved, []byte(secondKeys.Token)) {
		t.Fatalf("unable to confirm grants are stored without bearer secrets: %v", err)
	}
	if runtime.GOOS != "windows" {
		for _, file := range []string{identityFile, devicesFile} {
			info, err := os.Stat(filepath.Join(dir, file))
			if err != nil || info.Mode().Perm()&0077 != 0 {
				t.Fatalf("state file permissions for %s: %v %v", file, info, err)
			}
		}
	}
	client := openTestClient(t, keys)
	if projects, err := client.Projects(ctx); err != nil || !reflect.DeepEqual(projects, []Project{testProject}) {
		t.Fatalf("projects: %v, %v", projects, err)
	}
	if board, err := client.Board(ctx, testProject.ID); err != nil || board.Project != testProject || board.Revision != 7 {
		t.Fatalf("board: %+v, %v", board, err)
	}
	if _, err := client.Board(ctx, "missing"); Status(err) != http.StatusConflict || err.Error() != "board changed" {
		t.Fatalf("backend problem: %v", err)
	}
	if pixels, kind, err := client.Thumbnail(ctx, testProject.ID, "asset+1"); err != nil || string(pixels) != testProject.ID+"asset+1" || kind != "image/png" {
		t.Fatalf("thumbnail: %q, %s, %v", pixels, kind, err)
	}
	selection := Selection{ProjectID: testProject.ID, References: []Reference{{NodeID: "2", AssetVersionID: "v2"}, {NodeID: "1", AssetVersionID: "v1"}}}
	if got, err := client.Select(ctx, selection); err != nil || !reflect.DeepEqual(got, selection) {
		t.Fatalf("selection: %+v, %v", got, err)
	}
	cmd := Command{ID: "command&1", ProjectID: testProject.ID, Kind: "generate", References: selection.References, Params: Params{Width: 1536, Height: 1024, Count: 2}}
	if got, err := client.Execute(ctx, cmd); err != nil || !reflect.DeepEqual(got, accepted(cmd.ID)) {
		t.Fatalf("execute: %+v, %v", got, err)
	}
	if got, err := client.Receipt(ctx, cmd.ID); err != nil || !reflect.DeepEqual(got, accepted(cmd.ID)) {
		t.Fatalf("receipt: %+v, %v", got, err)
	}
	withoutToken := keys
	withoutToken.Token = ""
	unauthenticated, err := newClient(withoutToken)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unauthenticated.transport.CloseIdleConnections)
	if _, err := unauthenticated.Projects(ctx); Status(err) != http.StatusUnauthorized {
		t.Fatalf("unauthenticated HTTPS: %v", err)
	}
	if err := unauthenticated.Events(ctx, func(Event) {}); !errors.Is(err, websocket.ErrBadStatus) {
		t.Fatalf("unauthenticated WSS: %v", err)
	}
	events := make(chan Event, 1)
	ended := make(chan error, 1)
	go func() { ended <- client.Events(ctx, func(event Event) { events <- event }) }()
	select {
	case got := <-events:
		if got != (Event{Type: "projects"}) {
			t.Fatalf("initial invalidation: %+v", got)
		}
	case err := <-ended:
		t.Fatalf("stream terminated before initial invalidation: %v", err)
	case <-ctx.Done():
		t.Fatal("stream did not deliver the initial invalidation")
	}
	want := Event{Type: "selection", ProjectID: testProject.ID}
	host.Broadcast(want)
	select {
	case got := <-events:
		if got != want {
			t.Fatalf("event: %+v, want %+v", got, want)
		}
	case err := <-ended:
		t.Fatalf("stream terminated before an event: %v", err)
	case <-ctx.Done():
		t.Fatal("stream did not deliver event")
	}
	if err := host.Revoke(devices[0].ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stream termination after revoke: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("revocation did not terminate the open stream")
	}
	if _, err := client.Projects(ctx); Status(err) != http.StatusUnauthorized {
		t.Fatalf("HTTPS after revoke: %v", err)
	}
	if err := client.Events(ctx, func(Event) {}); !errors.Is(err, websocket.ErrBadStatus) {
		t.Fatalf("WSS after revoke: %v", err)
	}
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := startTestHost(t, dir, backend)
	if restarted.fingerprint != keys.Fingerprint || len(restarted.Devices()) != 1 {
		t.Fatal("host identity and revocation must survive restart")
	}
	newAddress := "https://" + restarted.run.listener.Addr().String()
	keys.Addresses, secondKeys.Addresses = []string{newAddress}, []string{newAddress}
	if _, err := openTestClient(t, keys).Projects(ctx); Status(err) != http.StatusUnauthorized {
		t.Fatalf("revoked device after restart: %v", err)
	}
	if _, err := openTestClient(t, secondKeys).Projects(ctx); err != nil {
		t.Fatalf("paired device reconnect with changed address: %v", err)
	}
}

func TestInviteExpiryAndConcurrentRedemption(t *testing.T) {
	host := startTestHost(t, t.TempDir(), new(testBackend))
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	expired := testInvite(t, host, nil)
	body, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(expired, invitePrefix))
	var info pairingInvite
	if err != nil || json.Unmarshal(body, &info) != nil {
		t.Fatal("could not decode test invitation")
	}
	digest, _ := secretHash(info.Code)
	host.mu.Lock()
	host.invites[digest] = time.Now().Add(-time.Second)
	host.mu.Unlock()
	if _, err := Pair(ctx, expired, "Too late"); Status(err) != http.StatusUnauthorized || len(host.Devices()) != 0 {
		t.Fatalf("expired invitation: %v", err)
	}
	// Use a local hostname as the advertised origin to exercise resolved addresses too.
	link := testInvite(t, host, []string{"localhost"})
	const attempts = 10
	results := make(chan error, attempts)
	for range attempts {
		go func() {
			_, err := Pair(ctx, link, "Concurrent iPhone")
			results <- err
		}()
	}
	success := 0
	for range attempts {
		err := <-results
		if err == nil {
			success++
		} else if Status(err) != http.StatusUnauthorized {
			t.Fatalf("redemption: %v", err)
		}
	}
	if success != 1 || len(host.Devices()) != 1 {
		t.Fatalf("one-use invitation produced %d successful replies and %d grants", success, len(host.Devices()))
	}
}

func TestPairRequiresPersistentGrant(t *testing.T) {
	dir := t.TempDir()
	backend := new(testBackend)
	host := startTestHost(t, dir, backend)
	if _, err := NewHost(dir, backend); err == nil {
		t.Fatal("accepted a second writer for the live identity")
	}
	link := testInvite(t, host, nil)
	path := filepath.Join(dir, devicesFile)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(t.Context(), link, "Save failure"); Status(err) != http.StatusInternalServerError || len(host.Devices()) != 0 {
		t.Fatalf("pairing with unwritable grants: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(t.Context(), link, "Save recovered"); err != nil || len(host.Devices()) != 1 {
		t.Fatalf("failed write consumed the invitation: %v", err)
	}
}

func samePinServer(t *testing.T, host *Host, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{host.certificate}, MinVersion: tls.VersionTLS13}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func TestFailoverAndLostCommandReply(t *testing.T) {
	backend := new(testBackend)
	host := startTestHost(t, t.TempDir(), backend)
	var foreignRequests atomic.Int32
	foreign := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		foreignRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	validOrigin := "https://" + host.run.listener.Addr().String()
	if _, err := Pair(ctx, testInvite(t, host, []string{foreign.URL}), "Wrong pin"); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("wrong certificate: %v", err)
	}
	keys, err := Pair(ctx, testInvite(t, host, []string{foreign.URL, validOrigin}), "Failover iPhone")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{validOrigin, foreign.URL}; !reflect.DeepEqual(keys.Addresses, want) {
		t.Fatalf("pairing address order = %v, want %v", keys.Addresses, want)
	}
	// A client with older stored credentials must still fail over.
	keys.Addresses = []string{foreign.URL, validOrigin}
	client := openTestClient(t, keys)
	first := Command{ID: "safe-failover", ProjectID: testProject.ID, Kind: "generate"}
	if _, err := client.Execute(ctx, first); err != nil {
		t.Fatal(err)
	}
	if foreignRequests.Load() != 0 {
		t.Fatal("a wrong-certificate endpoint received an HTTP request")
	}
	if err := openTestClient(t, Credentials{Fingerprint: keys.Fingerprint, Token: keys.Token, Addresses: []string{foreign.URL}}).Events(ctx, func(Event) {}); err == nil || foreignRequests.Load() != 0 {
		t.Fatalf("foreign certificate received WSS upgrade: %v", err)
	}
	lostReply := samePinServer(t, host, func(w http.ResponseWriter, r *http.Request) {
		var command Command
		if r.URL.Path != commandPath || r.Header.Get("Authorization") != "Bearer "+keys.Token || json.NewDecoder(r.Body).Decode(&command) != nil {
			t.Error("wrong command request reached fault endpoint")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = backend.Execute(r.Context(), command)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	})
	keys.Addresses = []string{lostReply.URL, validOrigin}
	client = openTestClient(t, keys)
	second := Command{ID: "lost-reply", ProjectID: testProject.ID, Kind: "generate"}
	if _, err := client.Execute(ctx, second); err == nil || !strings.Contains(err.Error(), "outcome is unknown") {
		t.Fatalf("lost command response: %v", err)
	}
	backend.mu.Lock()
	commands := append([]Command(nil), backend.commands...)
	backend.mu.Unlock()
	if len(commands) != 2 || commands[0].ID != first.ID || commands[1].ID != second.ID {
		t.Fatalf("unexpected command delivery: %+v", commands)
	}
	keys.Addresses = []string{validOrigin}
	if got, err := openTestClient(t, keys).Receipt(ctx, second.ID); err != nil || !reflect.DeepEqual(got, accepted(second.ID)) {
		t.Fatalf("recover command by ID: %+v, %v", got, err)
	}
}

func TestRejectRedirectsAndUnsafeOrigins(t *testing.T) {
	host := startTestHost(t, t.TempDir(), new(testBackend))
	keys := pairTestDevice(t, host, "Redirect test")
	var redirected atomic.Int32
	target := samePinServer(t, host, func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	redirect := samePinServer(t, host, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	})
	keys.Addresses = []string{redirect.URL}
	client := openTestClient(t, keys)
	if _, err := client.Projects(t.Context()); Status(err) != http.StatusTemporaryRedirect {
		t.Fatalf("HTTPS redirect: %v", err)
	}
	if _, err := client.Execute(t.Context(), Command{ID: "redirected-write"}); Status(err) != http.StatusTemporaryRedirect {
		t.Fatalf("command redirect: %v", err)
	}
	if err := client.Events(t.Context(), func(Event) {}); !errors.Is(err, websocket.ErrBadStatus) {
		t.Fatalf("WSS redirect: %v", err)
	}
	if redirected.Load() != 0 {
		t.Fatal("redirect target received a request")
	}
	for _, address := range []string{"http://127.0.0.1", "https://8.8.8.8", "https://[2606:4700::1]", "https://[::ffff:8.8.8.8]", "https://127.0.0.1?credential=a", "https://user@127.0.0.1", "https://127.0.0.1/path", "https://0.0.0.0"} {
		keys.Addresses = []string{address}
		if _, err := NewClient(keys); err == nil {
			t.Errorf("accepted unsafe origin %q", address)
		}
	}
	keys.Addresses = []string{"https://100.101.102.103:48371", "https://[fd7a:115c:a1e0::12]:48371"}
	_ = openTestClient(t, keys)
}

func TestConnectionAndEventCancellation(t *testing.T) {
	host := startTestHost(t, t.TempDir(), new(testBackend))
	keys := pairTestDevice(t, host, "Cancellation test")
	client := openTestClient(t, keys)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- client.Events(ctx, func(Event) {}) }()
	waitForStream(t, host)
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("event cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("event cancellation left a blocked read")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	// The socket accepts a TCP connection but never responds to its TLS handshake.
	keys.Addresses = []string{(&url.URL{Scheme: "https", Host: listener.Addr().String()}).String()}
	client = openTestClient(t, keys)
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if _, err := client.Projects(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("TLS cancellation: %v", err)
	}
}

func TestEventsSurviveHTTPReadTimeout(t *testing.T) {
	host, err := NewHost(t.TempDir(), new(testBackend))
	if err != nil {
		t.Fatal(err)
	}
	host.readTimeout = 150 * time.Millisecond
	if err := host.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	client := openTestClient(t, pairTestDevice(t, host, "iPhone"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	events := make(chan Event, 2)
	done := make(chan error, 1)
	go func() { done <- client.Events(ctx, func(event Event) { events <- event }) }()
	check := func(kind string) {
		t.Helper()
		select {
		case event := <-events:
			if event.Type != kind {
				t.Fatalf("event = %q, want %q", event.Type, kind)
			}
		case err := <-done:
			t.Fatalf("event stream closed: %v", err)
		case <-ctx.Done():
			t.Fatalf("no %s event: %v", kind, ctx.Err())
		}
	}
	check("projects")
	select {
	case err := <-done:
		t.Fatalf("event stream closed during idle period: %v", err)
	case <-time.After(2 * host.readTimeout):
	}
	host.Broadcast(Event{Type: "board"})
	check("board")
}

func TestEventCloseReasonDistinguishesPeerAndHost(t *testing.T) {
	closed := make(chan string, 2)
	SetLogger(func(format string, args ...any) {
		if strings.HasPrefix(format, "events closed ") {
			closed <- fmt.Sprintf(format, args...)
		}
	})
	defer SetLogger(nil)

	host := startTestHost(t, t.TempDir(), new(testBackend))
	client := openTestClient(t, pairTestDevice(t, host, "iPhone"))
	checkClose := func(stopHost bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		ready := make(chan struct{}, 1)
		done := make(chan error, 1)
		go func() { done <- client.Events(ctx, func(Event) { ready <- struct{}{} }) }()
		select {
		case <-ready:
		case err := <-done:
			t.Fatalf("event stream ended before subscribing: %v", err)
		case <-ctx.Done():
			t.Fatal("no initial project event")
		}
		if stopHost {
			if err := host.Close(); err != nil {
				t.Fatal(err)
			}
		} else {
			cancel()
		}
		select {
		case line := <-closed:
			if strings.Contains(line, "reason=host_stopped") != stopHost {
				t.Fatalf("stopHost=%t, unexpected close diagnostic: %s", stopHost, line)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing close diagnostic")
		}
	}
	checkClose(false)
	checkClose(true)
}
