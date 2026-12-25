package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestOutboundClientRejectsNonPublicDNSAnswers(t *testing.T) {
	for name, addresses := range map[string][]netip.Addr{
		"public IPv4":    {netip.MustParseAddr("1.1.1.1")},
		"public IPv6":    {netip.MustParseAddr("2606:4700:4700::1111")},
		"private":        {netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.1")},
		"loopback":       {netip.MustParseAddr("127.0.0.1")},
		"link local":     {netip.MustParseAddr("169.254.169.254")},
		"shared address": {netip.MustParseAddr("100.64.0.1")},
		"IPv6 ULA":       {netip.MustParseAddr("fd00::1")},
	} {
		t.Run(name, func(t *testing.T) {
			err := validatePublicAddresses(addresses)
			if name == "public IPv4" || name == "public IPv6" {
				if err != nil {
					t.Fatalf("rejected public address: %v", err)
				}
			} else if err == nil {
				t.Fatal("accepted non-public DNS answer")
			}
		})
	}
}

func TestOutboundClientChecksDNSOnEveryConnection(t *testing.T) {
	resolver := &rebindingResolver{}
	dialed := []string{}
	dial := publicDialContext(resolver, func(_ context.Context, _, address string) (net.Conn, error) {
		dialed = append(dialed, address)
		return nil, io.ErrClosedPipe
	})
	if _, err := dial(context.Background(), "tcp", "site.example.org:443"); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("first dial error=%v", err)
	}
	if _, err := dial(context.Background(), "tcp", "site.example.org:443"); err == nil {
		t.Fatal("accepted a private address after DNS changed")
	}
	if resolver.calls != 2 || len(dialed) != 1 || dialed[0] != "1.1.1.1:443" {
		t.Fatalf("DNS calls=%d dialed=%v", resolver.calls, dialed)
	}
}

type rebindingResolver struct{ calls int }

func (r *rebindingResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	r.calls++
	if r.calls == 1 {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}
func TestOutboundClientDoesNotFollowRedirects(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := buildOutboundClient(nil)
	client.Transport = server.Client().Transport
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusTemporaryRedirect || requests != 1 {
		t.Fatalf("status=%d requests=%d, want the redirect itself after one request", response.StatusCode, requests)
	}
}
