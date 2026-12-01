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
