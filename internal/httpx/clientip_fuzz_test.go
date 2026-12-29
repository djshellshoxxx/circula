package httpx

import (
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

// ARC-010 (TB1): FuzzClientIP fuzzes Edge.ClientIP and Edge.RateKey across
// arbitrary RemoteAddr, X-Forwarded-For, X-Real-IP, IPv4, IPv6 /64, malformed
// CIDRs, and trusted vs untrusted proxy configurations. It asserts zero panics,
// valid normalized output (or safe fallback), and that an untrusted peer NEVER
// trusts spoofed forwarding headers.
func FuzzClientIP(f *testing.F) {
	seeds := []struct {
		remote, xff1, xff2, xReal, cidr string
		trust                           bool
	}{
		{"198.51.100.7:44321", "203.0.113.9", "", "203.0.113.8", "10.0.0.0/8", false},
		{"10.0.0.1:12345", "198.51.100.1, 203.0.113.5", "", "192.0.2.1", "10.0.0.0/8", true},
		{"10.0.0.2:12345", "203.0.113.1, 10.0.0.3", "10.0.0.4", "192.0.2.9", "10.0.0.0/8", true},
		{"[::1]:8080", "2001:db8:abcd:1234::99", "", "2001:db8::1", "::1/128", true},
		{"[::ffff:10.0.0.5]:9000", "::ffff:203.0.113.7", "", "", "10.0.0.0/8", true},
		{"10.0.0.1:80", "not-an-ip, 203.0.113.2", "garbage", "", "10.0.0.0/8", true},
		{"10.0.0.1:80", "", "", "203.0.113.44", "10.0.0.0/8", true},
		{"bad-remote", "203.0.113.5", "", "203.0.113.6", "not-a-cidr", true},
		{"", "", "", "", "", false},
		{"[2001:db8::1%eth0]:443", "2001:db8:1:2:3:4:5:6", "", "", "2001:db8::/32", true},
		{"127.0.0.1:1000", " , , ", "", "1.2.3.4", "127.0.0.0/8", true},
	}
	for _, s := range seeds {
		f.Add(s.remote, s.xff1, s.xff2, s.xReal, s.cidr, s.trust)
	}

	f.Fuzz(func(t *testing.T, remote, xff1, xff2, xReal, cidr string, trust bool) {
		r := &http.Request{
			RemoteAddr: remote,
			Header:     make(http.Header),
		}
		if xff1 != "" {
			r.Header.Add("X-Forwarded-For", xff1)
		}
		if xff2 != "" {
			r.Header.Add("X-Forwarded-For", xff2)
		}
		if xReal != "" {
			r.Header.Set("X-Real-IP", xReal)
		}

		// Parse optional CIDR; malformed CIDRs are ignored safely (empty proxy list).
		var proxies []netip.Prefix
		if trust {
			for _, tok := range strings.Split(cidr, ",") {
				if p, err := netip.ParsePrefix(strings.TrimSpace(tok)); err == nil {
					proxies = append(proxies, p)
				}
			}
		}

		// 1. Untrusted edge (no TrustedProxies): MUST ignore X-Forwarded-For and X-Real-IP.
		untrusted := Edge{}
		gotUntrusted := untrusted.ClientIP(r)
		peer := remoteAddr(r)
		if peer.IsValid() {
			if gotUntrusted != peer.String() {
				t.Fatalf("untrusted edge trusted headers: remote=%q xff=(%q,%q) xreal=%q got=%q want=%q",
					remote, xff1, xff2, xReal, gotUntrusted, peer.String())
			}
		} else if gotUntrusted != remote {
			t.Fatalf("untrusted edge invalid-peer fallback: remote=%q got=%q", remote, gotUntrusted)
		}

		// 2. Configured edge (possibly trusting peer via parsed CIDRs).
		edge := Edge{TrustedProxies: proxies}
		got := edge.ClientIP(r)
		rk := edge.RateKey(r)

		if !peer.IsValid() {
			if got != remote {
				t.Fatalf("invalid peer fallback changed: remote=%q got=%q", remote, got)
			}
			return
		}
		if got == "" {
			t.Fatalf("empty ClientIP for valid peer %q", peer)
		}
		parsedGot, err := netip.ParseAddr(got)
		if err != nil {
			t.Fatalf("ClientIP returned non-IP %q for valid peer %q: %v", got, peer, err)
		}
		if parsedGot.Is4In6() {
			t.Fatalf("ClientIP did not unmap IPv4-mapped IPv6 %q", got)
		}
		// If peer is NOT trusted, result MUST equal peer (spoofed headers ignored).
		if !edge.trusted(peer) && got != peer.String() {
			t.Fatalf("untrusted peer %q yielded %q instead of peer (xff=%q,%q xreal=%q)", peer, got, xff1, xff2, xReal)
		}
		// If peer IS trusted and result differs from peer, result must not itself be a trusted proxy.
		if edge.trusted(peer) && got != peer.String() && edge.trusted(parsedGot) {
			t.Fatalf("ClientIP returned trusted proxy address %q instead of client", got)
		}
		// RateKey must normalize IPv6 to /64 and IPv4 to canonical address.
		if rk == "" {
			t.Fatalf("empty RateKey for valid ClientIP %q", got)
		}
		if parsedGot.WithZone("").Is6() {
			pfx, err := netip.ParsePrefix(rk)
			if err != nil || pfx.Bits() != 64 {
				t.Fatalf("IPv6 RateKey(%q) = %q, want /64 prefix (err=%v)", got, rk, err)
			}
		} else {
			if rk != parsedGot.WithZone("").String() {
				t.Fatalf("IPv4 RateKey(%q) = %q, want %q", got, rk, parsedGot.WithZone("").String())
			}
		}
	})
}
