package cfzerotrust

import "testing"

func TestParseIncludedRoutesFromTunnelList(t *testing.T) {
	got := ParseIncludedRoutes(`Included routes:
  192.168.80.0/24 (UET VLAN 80)
  10.10.26.0/24 (UET-INOLAB)
  2606:4700:cf1::/48 (Cloudflare One CIDR)
`)
	if len(got) != 3 {
		t.Fatalf("len=%d", len(got))
	}
	if got[0].Address != "192.168.80.0/24" || got[0].Description != "UET VLAN 80" {
		t.Fatalf("first=%+v", got[0])
	}
	if got[2].Address != "2606:4700:cf1::/48" {
		t.Fatalf("ipv6=%+v", got[2])
	}
}

func TestParseIncludedRoutesFromSettings(t *testing.T) {
	got := ParseIncludedRoutes(`(network policy)	Mode: WarpWithDnsOverHttps
(network policy)	Include mode, with hosts/ips:
  192.168.200.0/24 (HOMELAB SUBNET)
  10.100.0.0/16 (edge-de1 k8s)
(network policy)	Fallback domains:
  home.arpa
`)
	if len(got) != 2 {
		t.Fatalf("len=%d got=%+v", len(got), got)
	}
	if got[1].Address != "10.100.0.0/16" || got[1].Description != "edge-de1 k8s" {
		t.Fatalf("second=%+v", got[1])
	}
}

func TestParseIncludedRoutesIgnoresExcludeDump(t *testing.T) {
	got := ParseIncludedRoutes(`Excluded:
  64.0.0.0/2
  32.0.0.0/3
`)
	if len(got) != 0 {
		t.Fatalf("expected no includes, got %+v", got)
	}
}
