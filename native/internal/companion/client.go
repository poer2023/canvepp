package companion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const (
	responseTimeout = 15 * time.Second
	maxRequestTime  = 45 * time.Second
	maxResponseBody = 32 << 20
)

// Credentials are the phone's persisted pairing. Token is a bearer secret.
// Addresses can be replaced with newly discovered endpoints for the same fingerprint.
type Credentials struct {
	Fingerprint string   `json:"fingerprint"`
	Token       string   `json:"token"`
	Addresses   []string `json:"addresses"`
}

// Client accesses the authenticated companion API over pinned TLS.
type Client struct {
	fingerprint [sha256.Size]byte
	token       string
	addresses   []url.URL
	preferred   atomic.Int32
	transport   *http.Transport
	writes      *http.Transport
}

var _ Backend = (*Client)(nil)

// Pair redeems an invite with the pinned host and returns a reusable device credential.
func Pair(ctx context.Context, invite string, name string) (_ Credentials, err error) {
	defer func() {
		if err != nil {
			diagf("pair failed err=%s", ErrorReason(err))
		}
	}()
	link := strings.TrimSpace(invite)
	payload, ok := strings.CutPrefix(link, invitePrefix)
	if !ok || len(link) > maxInvite {
		return Credentials{}, invalidInvite()
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(payload)
	var info pairingInvite
	if err != nil || json.Unmarshal(data, &info) != nil {
		return Credentials{}, invalidInvite()
	}
	if info.Version != Version {
		return Credentials{}, &Problem{Status: http.StatusBadRequest, Message: "unsupported Canvepp companion invitation version"}
	}
	if _, ok := secretHash(info.Code); !ok {
		return Credentials{}, invalidInvite()
	}
	client, err := newClient(Credentials{Fingerprint: info.Fingerprint, Addresses: info.Addresses})
	if err != nil {
		return Credentials{}, &Problem{Status: http.StatusBadRequest, Message: err.Error()}
	}
	diagf("pair start addresses=%v", client.OrderedAddresses())
	defer client.transport.CloseIdleConnections()
	result, err := fetchJSON[pairResponse](ctx, client, http.MethodPost, pairPath, nil, pairRequest{Code: info.Code, Name: name})
	if err != nil {
		var uncertain *uncertainRequestError
		if errors.As(err, &uncertain) {
			return Credentials{}, fmt.Errorf("pairing response was lost. Create a new invitation to try again: %w", err)
		}
		return Credentials{}, err
	}
	if _, ok := secretHash(result.Token); !ok {
		return Credentials{}, errors.New("companion host returned an invalid device credential")
	}
	addresses := client.OrderedAddresses()
	diagf("pair ok winner=%s", addresses[0])
	return Credentials{Fingerprint: hex.EncodeToString(client.fingerprint[:]), Token: result.Token, Addresses: addresses}, nil
}

// OrderedAddresses puts the last responding endpoint first. The remaining
// endpoints retain their original order and were deduplicated by parseOrigins.
func (c *Client) OrderedAddresses() []string {
	preferred := int(c.preferred.Load())
	addresses := make([]string, 0, len(c.addresses))
	addresses = append(addresses, c.addresses[preferred].String())
	for i := range c.addresses {
		if i != preferred {
			addresses = append(addresses, c.addresses[i].String())
		}
	}
	return addresses
}

func invalidInvite() *Problem {
	return &Problem{Status: http.StatusBadRequest, Message: "invalid Canvepp companion invitation"}
}

// NewClient validates stored credentials before any network access.
func NewClient(credentials Credentials) (*Client, error) {
	if _, ok := secretHash(credentials.Token); !ok {
		return nil, errors.New("invalid companion device credential")
	}
	return newClient(credentials)
}

func newClient(credentials Credentials) (*Client, error) {
	fingerprint, err := parseDigest(credentials.Fingerprint)
	if err != nil {
		return nil, err
	}
	origins, err := parseOrigins(credentials.Addresses, 0)
	if err != nil {
		return nil, err
	}
	addresses := make([]url.URL, 0, len(origins))
	for _, origin := range origins {
		endpoint, err := url.Parse(origin)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, *endpoint)
	}
	transport := &http.Transport{
		// No environment proxy or redirect handler gets access to this credential.
		DialTLSContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			conn, err := dialPinned(ctx, address, fingerprint)
			if err != nil {
				return nil, &connectError{err}
			}
			return conn, nil
		},
		Protocols:              http1(),
		IdleConnTimeout:        30 * time.Second,
		MaxIdleConns:           8,
		MaxIdleConnsPerHost:    4,
		MaxResponseHeaderBytes: 16 << 10,
		ResponseHeaderTimeout:  responseTimeout,
	}
	// A fresh socket for writes makes a stale keep-alive after a network switch
	// distinguishable from a command whose response was lost after delivery.
	writes := transport.Clone()
	writes.DisableKeepAlives = true
	return &Client{
		fingerprint: fingerprint, token: credentials.Token, addresses: addresses,
		transport: transport, writes: writes,
	}, nil
}

func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	return fetchJSON[[]Project](ctx, c, http.MethodGet, projectsPath, nil, nil)
}

func (c *Client) Board(ctx context.Context, projectID string) (Board, error) {
	return fetchJSON[Board](ctx, c, http.MethodGet, boardPath, url.Values{"projectId": {projectID}}, nil)
}

func (c *Client) Thumbnail(ctx context.Context, projectID, assetVersionID string) ([]byte, string, error) {
	return c.request(ctx, http.MethodGet, thumbnailPath, url.Values{"projectId": {projectID}, "assetVersionId": {assetVersionID}}, nil)
}

func (c *Client) Select(ctx context.Context, selection Selection) (Selection, error) {
	return fetchJSON[Selection](ctx, c, http.MethodPost, selectionPath, nil, selection)
}

func (c *Client) Execute(ctx context.Context, command Command) (Receipt, error) {
	result, err := fetchJSON[Receipt](ctx, c, http.MethodPost, commandPath, nil, command)
	var uncertain *uncertainRequestError
	if errors.As(err, &uncertain) {
		return Receipt{}, fmt.Errorf("command outcome is unknown. Query the receipt using the same command ID: %w", err)
	}
	return result, err
}

func (c *Client) Receipt(ctx context.Context, commandID string) (Receipt, error) {
	return fetchJSON[Receipt](ctx, c, http.MethodGet, receiptPath, url.Values{"commandId": {commandID}}, nil)
}

// This error is produced exclusively before a pinned TLS connection is available
// to HTTP. The request cannot have been sent on that connection.
type connectError struct{ cause error }

func (e *connectError) Error() string { return e.cause.Error() }
func (e *connectError) Unwrap() error { return e.cause }

type uncertainRequestError struct{ cause error }

func (e *uncertainRequestError) Error() string { return e.cause.Error() }
func (e *uncertainRequestError) Unwrap() error { return e.cause }

func fetchJSON[T any](ctx context.Context, c *Client, method, path string, query url.Values, input any) (T, error) {
	var result T
	data, _, err := c.request(ctx, method, path, query, input)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(data, &result); err != nil {
		err = fmt.Errorf("invalid companion response: %w", err)
		if method == http.MethodPost {
			err = &uncertainRequestError{err}
		}
		var zero T
		return zero, err
	}
	return result, nil
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, input any) ([]byte, string, error) {
	var payload []byte
	if input != nil {
		var err error
		payload, err = json.Marshal(input)
		if err != nil {
			return nil, "", err
		}
		if len(payload) > maxJSONBody {
			return nil, "", &Problem{Status: http.StatusRequestEntityTooLarge, Message: "companion request is too large"}
		}
	}
	timeout := min(maxRequestTime, responseTimeout+time.Duration(len(c.addresses))*connectTimeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	transport := c.transport
	if method == http.MethodPost {
		transport = c.writes
	}
	start := int(c.preferred.Load())
	var failures []error
	for offset := range len(c.addresses) {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		index := (start + offset) % len(c.addresses)
		endpoint := c.addresses[index]
		endpoint.Path, endpoint.RawQuery = path, query.Encode()
		req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(payload))
		if err != nil {
			return nil, "", err
		}
		if input != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		// RoundTrip makes one request without following redirects or forwarding credentials.
		resp, err := transport.RoundTrip(req)
		if err == nil {
			data, err := readResponse(resp)
			if err != nil {
				diagf("http attempt host=%s method=%s path=%s err=%s", endpoint.Host, method, path, ErrorReason(err))
			}
			var problem *Problem
			if err == nil || errors.As(err, &problem) {
				if previous := c.preferred.Swap(int32(index)); err == nil && previous != int32(index) {
					diagf("http endpoint selected host=%s method=%s path=%s", endpoint.Host, method, path)
				}
				return data, resp.Header.Get("Content-Type"), err
			}
			if method == http.MethodPost {
				return nil, "", &uncertainRequestError{err}
			}
			failures = append(failures, fmt.Errorf("%s: %w", endpoint.Host, err))
			continue
		}
		diagf("http attempt host=%s method=%s path=%s err=%s", endpoint.Host, method, path, ErrorReason(err))
		var connect *connectError
		if method == http.MethodPost && !errors.As(err, &connect) {
			// The backend may already have accepted the command or consumed the invite.
			return nil, "", &uncertainRequestError{err}
		}
		failures = append(failures, fmt.Errorf("%s: %w", endpoint.Host, err))
	}
	return nil, "", fmt.Errorf("could not reach companion host: %w", errors.Join(failures...))
}

func readResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, &Problem{Status: resp.StatusCode, Message: "companion host returned a redirect"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem Problem
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		if json.Unmarshal(data, &problem) != nil || problem.Message == "" {
			problem.Message = http.StatusText(resp.StatusCode)
			if problem.Message == "" {
				problem.Message = "companion host refused the request"
			}
		}
		problem.Status = resp.StatusCode
		return nil, &problem
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody+1))
	if len(data) > maxResponseBody {
		return nil, errors.New("companion response is too large")
	}
	return data, err
}
