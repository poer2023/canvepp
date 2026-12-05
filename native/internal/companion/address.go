package companion

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	connectTimeout   = 2 * time.Second
	maxInviteOrigins = 16
)

var errFingerprintMismatch = errors.New("companion host certificate fingerprint does not match")

var tailscaleIPv4 = netip.MustParsePrefix("100.64.0.0/10")
var tailscaleIPv6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

func privateIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || tailscaleIPv4.Contains(ip)
}

func httpsOrigin(host string, port int) url.URL {
	return url.URL{Scheme: "https", Host: net.JoinHostPort(host, strconv.Itoa(port))}
}

// A nonzero default port lets the host accept explicitly advertised bare addresses.
// Invites and stored credentials must contain HTTPS origins.
func parseOrigins(addresses []string, defaultPort int) ([]string, error) {
	if len(addresses) == 0 {
		return nil, errors.New("companion requires at least one address")
	}
	var origins []string
	for _, address := range addresses {
		origin, err := parseOrigin(address, defaultPort)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	if defaultPort != 0 && len(origins) > maxInviteOrigins {
		return nil, fmt.Errorf("companion invitations support up to %d addresses", maxInviteOrigins)
	}
	return origins, nil
}

func parseOrigin(address string, defaultPort int) (string, error) {
	invalid := errors.New("invalid companion HTTPS origin")
	address = strings.TrimSpace(address)
	if defaultPort != 0 && !strings.Contains(address, "://") {
		if ip, err := netip.ParseAddr(address); err == nil {
			origin := httpsOrigin(ip.String(), defaultPort)
			address = origin.String()
		} else {
			address = "https://" + address
		}
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Opaque != "" ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery ||
		strings.Contains(address, "#") || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if !privateIP(ip) || (ip.Zone() != "" && !ip.IsLinkLocalUnicast()) ||
			(ip.Is6() && ip.IsLinkLocalUnicast() && ip.Zone() == "") {
			return "", errors.New("companion address must be local or private")
		}
		host = ip.String()
	} else {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if strings.HasPrefix(u.Host, "[") || !validHostname(host) {
			return "", invalid
		}
	}
	port := defaultPort
	if port == 0 {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return "", invalid
		}
	}
	origin := httpsOrigin(host, port)
	return origin.String(), nil
}

func validHostname(host string) bool {
	if len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
				return false
			}
		}
	}
	return true
}

func advertisedOrigins(bound netip.AddrPort) ([]string, error) {
	ip := bound.Addr().Unmap()
	if !ip.IsUnspecified() {
		origin := httpsOrigin(ip.String(), int(bound.Port()))
		return []string{origin.String()}, nil
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list companion network interfaces: %w", err)
	}
	var candidates []advertisedCandidate
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		assigned, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range assigned {
			prefix, err := netip.ParsePrefix(addr.String())
			if err != nil {
				continue
			}
			address := prefix.Addr().Unmap()
			if ip.Is4() && address.Is6() {
				continue
			}
			candidates = append(candidates, advertisedCandidate{iface.Name, address})
		}
	}
	addresses := rankAdvertisedAddresses(candidates)
	if len(addresses) == 0 {
		addresses = append(addresses, netip.IPv6Loopback())
		if ip.Is4() {
			addresses[0] = netip.MustParseAddr("127.0.0.1")
		}
	}
	if len(addresses) > maxInviteOrigins {
		// Retain a tailnet route when virtual interfaces fill the invitation.
		i := slices.IndexFunc(addresses, func(ip netip.Addr) bool { return tailscaleIPv4.Contains(ip) || tailscaleIPv6.Contains(ip) })
		if i >= maxInviteOrigins {
			addresses[maxInviteOrigins-1] = addresses[i]
		}
		addresses = addresses[:maxInviteOrigins]
	}
	origins := make([]string, 0, len(addresses))
	for _, address := range addresses {
		origin := httpsOrigin(address.String(), int(bound.Port()))
		origins = append(origins, origin.String())
	}
	return origins, nil
}

type advertisedCandidate struct {
	ifaceName string
	addr      netip.Addr
}

func rankAdvertisedAddresses(candidates []advertisedCandidate) []netip.Addr {
	ranks := make(map[netip.Addr]int)
	for _, candidate := range candidates {
		ip := candidate.addr.Unmap()
		if !privateIP(ip) || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		rank := advertisedRank(ip, candidate.ifaceName)
		if previous, ok := ranks[ip]; !ok || rank < previous {
			ranks[ip] = rank
		}
	}
	addresses := make([]netip.Addr, 0, len(ranks))
	for ip := range ranks {
		addresses = append(addresses, ip)
	}
	slices.SortFunc(addresses, func(a, b netip.Addr) int {
		if order := ranks[a] - ranks[b]; order != 0 {
			return order
		}
		return a.Compare(b)
	})
	return addresses
}

func advertisedRank(ip netip.Addr, iface string) int {
	switch {
	case tailscaleIPv4.Contains(ip):
		return 1
	case tailscaleIPv6.Contains(ip):
		return 3
	case ip.Is6():
		return 4
	}
	iface = strings.ToLower(iface)
	for _, virtual := range []string{"vethernet", "hyper-v", "wsl", "docker", "podman",
		"vmware", "vmnet", "virtualbox", "vbox", "virbr", "br-", "bridge", "cni",
		"flannel", "awdl", "llw", "anpi", "utun"} {
		if strings.Contains(iface, virtual) {
			return 2
		}
	}
	return 0
}

type privateListener struct{ net.Listener }

func (l privateListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		local := conn.LocalAddr().(*net.TCPAddr).AddrPort().Addr()
		peer := conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr()
		if privateIP(local) && privateIP(peer) {
			return conn, nil
		}
		diagf("rejected non-private connection local=%s peer=%s", conn.LocalAddr(), conn.RemoteAddr())
		_ = conn.Close()
	}
}

func privateAddresses(ctx context.Context, resolver *net.Resolver, host string) ([]netip.Addr, error) {
	ips := make([]netip.Addr, 0, 1)
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = append(ips, ip)
	} else {
		var err error
		ips, err = resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	var allowed []netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap()
		if privateIP(ip) && !(ip.Is6() && ip.IsLinkLocalUnicast() && ip.Zone() == "") && !slices.Contains(allowed, ip) {
			allowed = append(allowed, ip)
		}
	}
	if len(allowed) == 0 {
		return nil, errors.New("companion address has no local or private IP")
	}
	return allowed, nil
}

func dialPinned(ctx context.Context, address string, fingerprint [sha256.Size]byte) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := privateAddresses(ctx, net.DefaultResolver, host)
	if err != nil {
		return nil, err
	}
	dialer := tls.Dialer{Config: &tls.Config{
		MinVersion: tls.VersionTLS13,
		ServerName: host,
		NextProtos: []string{"http/1.1"},
		// The QR code identifies the self-signed leaf independently of the host's address.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("companion host did not provide a certificate")
			}
			cert := state.PeerCertificates[0]
			digest := sha256.Sum256(cert.Raw)
			if subtle.ConstantTimeCompare(digest[:], fingerprint[:]) != 1 {
				return errFingerprintMismatch
			}
			if now := time.Now(); now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
				return errors.New("companion host certificate is outside its validity period")
			}
			return nil
		},
	}}
	var failures []error
	deadline, _ := ctx.Deadline()
	for i, ip := range ips {
		budget := time.Until(deadline) / time.Duration(len(ips)-i)
		attempt, finish := context.WithTimeout(ctx, budget)
		// Dial the checked literal. Resolving the hostname again would allow DNS rebinding.
		conn, err := dialer.DialContext(attempt, "tcp", net.JoinHostPort(ip.String(), port))
		finish()
		if err == nil {
			return conn.(*tls.Conn), nil
		}
		failures = append(failures, err)
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.Join(failures...)
}
