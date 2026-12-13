package cfzerotrust

import (
	"net"
	"testing"
)

func TestLANCIDRAndSkipInterface(t *testing.T) {
	_, ipnet, err := net.ParseCIDR("192.168.200.20/24")
	if err != nil {
		t.Fatal(err)
	}
	ipnet.IP = net.ParseIP("192.168.200.20")
	if got := lanCIDR(ipnet); got != "192.168.200.0/24" {
		t.Fatalf("lanCIDR = %q", got)
	}
	if !skipLANInterface("CloudflareWARP", net.FlagUp) {
		t.Fatal("expected WARP interface to be skipped")
	}
	if skipLANInterface("eth0", net.FlagUp) {
		t.Fatal("expected eth0 to be kept")
	}
}

func TestNormalizeTeamName(t *testing.T) {
	got, err := NormalizeTeamName("https://Acme.cloudflareaccess.com/")
	if err != nil {
		t.Fatal(err)
	}
	if got != "acme" {
		t.Fatalf("got %q", got)
	}
	if _, err := NormalizeTeamName("bad name"); err == nil {
		t.Fatal("expected invalid team name")
	}
}

func TestExtractLoginURL(t *testing.T) {
	out := "Open this URL:\nhttps://acme.cloudflareaccess.com/warp?token=abc\n"
	got := ExtractLoginURL(out)
	if got != "https://acme.cloudflareaccess.com/warp?token=abc" {
		t.Fatalf("got %q", got)
	}
}

func TestNormalizeRegistrationToken(t *testing.T) {
	got, err := NormalizeRegistrationToken("acme", "tok123")
	if err != nil {
		t.Fatal(err)
	}
	want := "com.cloudflare.warp://acme.cloudflareaccess.com/auth?token=tok123"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestNormalizeTargets(t *testing.T) {
	got, err := NormalizeTargets([]ProbeTarget{
		{Name: "lab", Host: "10.0.0.0/24", Port: 22},
		{Host: "db.internal"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
	addr, err := ProbeAddress(got[0])
	if err != nil {
		t.Fatal(err)
	}
	if addr != "10.0.0.1:22" {
		t.Fatalf("addr=%q", addr)
	}
}
