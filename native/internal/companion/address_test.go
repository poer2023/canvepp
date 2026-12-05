package companion

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestPrivateDNSFiltering(t *testing.T) {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go answerTestDNS(server)
			return client, nil
		},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ips, err := privateAddresses(ctx, resolver, "mixed.example.")
	slices.SortFunc(ips, netip.Addr.Compare)
	want := []netip.Addr{netip.MustParseAddr("192.168.1.8"), netip.MustParseAddr("fd7a:115c:a1e0::8")}
	if err != nil || !slices.Equal(ips, want) {
		t.Fatalf("mixed DNS response: %v, %v", ips, err)
	}
	if ips, err := privateAddresses(ctx, resolver, "public.example."); err == nil || len(ips) != 0 {
		t.Fatalf("public DNS response: %v, %v", ips, err)
	}
}

func answerTestDNS(conn net.Conn) {
	defer conn.Close()
	var prefix [2]byte
	if _, err := io.ReadFull(conn, prefix[:]); err != nil {
		return
	}
	packet := make([]byte, binary.BigEndian.Uint16(prefix[:]))
	if _, err := io.ReadFull(conn, packet); err != nil {
		return
	}
	var message dnsmessage.Message
	if message.Unpack(packet) != nil || len(message.Questions) != 1 {
		return
	}
	question := message.Questions[0]
	answer := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: message.ID, Response: true, RecursionAvailable: true},
		Questions: message.Questions,
	}
	add := func(address dnsmessage.ResourceBody) {
		answer.Answers = append(answer.Answers, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET, TTL: 30},
			Body:   address,
		})
	}
	mixed := question.Name.String() == "mixed.example."
	switch question.Type {
	case dnsmessage.TypeA:
		add(&dnsmessage.AResource{A: netip.MustParseAddr("8.8.8.8").As4()})
		if mixed {
			add(&dnsmessage.AResource{A: netip.MustParseAddr("192.168.1.8").As4()})
		}
	case dnsmessage.TypeAAAA:
		add(&dnsmessage.AAAAResource{AAAA: netip.MustParseAddr("2606:4700::8").As16()})
		if mixed {
			add(&dnsmessage.AAAAResource{AAAA: netip.MustParseAddr("fd7a:115c:a1e0::8").As16()})
		}
	}
	data, err := answer.Pack()
	if err == nil {
		_, _ = conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(data))), data...))
	}
}

func TestRankAdvertisedAddresses(t *testing.T) {
	candidate := func(iface, address string) advertisedCandidate {
		return advertisedCandidate{iface, netip.MustParseAddr(address)}
	}
	addresses := rankAdvertisedAddresses([]advertisedCandidate{
		candidate("Bluetooth", "169.254.4.30"),
		candidate("Ethernet", "fe80::22"),
		candidate("vEthernet (Default Switch)", "192.168.48.1"),
		candidate("bridge", "192.168.31.22"),
		candidate("Ethernet", "fd00::1"),
		candidate("utun3", "fd7a:115c:a1e0::22"),
		candidate("Ethernet", "192.168.31.22"),
		candidate("Wi-Fi", "192.168.31.133"),
		candidate("Tailscale", "100.119.0.22"),
	})
	want := []netip.Addr{
		netip.MustParseAddr("192.168.31.22"), netip.MustParseAddr("192.168.31.133"),
		netip.MustParseAddr("100.119.0.22"), netip.MustParseAddr("192.168.48.1"),
		netip.MustParseAddr("fd7a:115c:a1e0::22"), netip.MustParseAddr("fd00::1"),
	}
	if !slices.Equal(addresses, want) {
		t.Fatalf("address order = %v, want %v", addresses, want)
	}
	if _, err := parseOrigin("https://169.254.4.30:48371", 0); err != nil {
		t.Fatalf("a manually entered link-local address must still parse: %v", err)
	}
}
