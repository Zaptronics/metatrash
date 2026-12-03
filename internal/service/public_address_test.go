package service

import (
	"net/netip"
	"testing"
)

// web_fetch, agent providers and OAuth client metadata share one address
// check; the ranges the old agent check let through stay refused (security
// audit 2026-12-03, F-05).
func TestPublicAddressRanges(t *testing.T) {
	for _, a := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "0.1.2.3",
		"192.0.0.8", "192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "240.0.0.1", "255.255.255.255", "224.0.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd12::1", "ff02::1",
		"64:ff9b::a9fe:a9fe", "64:ff9b::a00:1", "64:ff9b:1::1", "2002:a9fe:a9fe::1", "2001:db8::1", "::ffff:169.254.169.254",
	} {
		if publicAddress(netip.MustParseAddr(a)) {
			t.Errorf("%s counted as public", a)
		}
	}
	for _, a := range []string{"1.1.1.1", "93.184.216.34", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if !publicAddress(netip.MustParseAddr(a)) {
			t.Errorf("%s counted as not public", a)
		}
	}
	if err := agentDialControl("tcp", "[64:ff9b::a9fe:a9fe]:443", nil); err == nil {
		t.Error("agent dial to NAT64 IMDS allowed")
	}
}
