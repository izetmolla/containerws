package cfzerotrust

import (
	"fmt"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const lanRulePref = "11080"

var lanKeeperOnce sync.Once

// StartLANAccessKeeper keeps the host LAN reachable while WARP is connected.
// Zero Trust include-mode routes the local subnet into CloudflareWARP and drops
// the same subnet on other interfaces, which blocks http://<lan-ip>:9000.
func StartLANAccessKeeper() {
	lanKeeperOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			for {
				_ = EnsureLANAccess()
				<-ticker.C
			}
		}()
	})
}

// EnsureLANAccess keeps local interface subnets on the main routing table and
// accepts that LAN traffic on non-WARP interfaces.
func EnsureLANAccess() error {
	if lookWarpCLI() == "" {
		return nil
	}
	if !connectedFrom(ClientStatus()) {
		return nil
	}
	cidrs := localLANCIDRs()
	if len(cidrs) == 0 {
		return nil
	}
	var first error
	for _, cidr := range cidrs {
		if err := ensureLANRoute(cidr); err != nil && first == nil {
			first = err
		}
		if err := ensureLANFirewall(cidr); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func localLANCIDRs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for _, iface := range ifaces {
		if skipLANInterface(iface.Name, iface.Flags) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			cidr := lanCIDR(addr)
			if cidr == "" {
				continue
			}
			if _, ok := seen[cidr]; ok {
				continue
			}
			seen[cidr] = struct{}{}
			out = append(out, cidr)
		}
	}
	return out
}

func skipLANInterface(name string, flags net.Flags) bool {
	if flags&net.FlagUp == 0 || flags&net.FlagLoopback != 0 {
		return true
	}
	low := strings.ToLower(name)
	switch {
	case low == "cloudflarewarp" || strings.Contains(low, "warp"):
		return true
	case strings.HasPrefix(low, "docker") || strings.HasPrefix(low, "br-") || strings.HasPrefix(low, "veth"):
		return true
	case strings.HasPrefix(low, "cni") || strings.HasPrefix(low, "flannel") || strings.HasPrefix(low, "virbr"):
		return true
	default:
		return false
	}
}

func lanCIDR(addr net.Addr) string {
	ipnet, ok := addr.(*net.IPNet)
	if !ok || ipnet.IP == nil || ipnet.IP.IsLoopback() {
		return ""
	}
	ip := ipnet.IP.To4()
	if ip == nil || !ip.IsPrivate() {
		return ""
	}
	network := ip.Mask(ipnet.Mask)
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones <= 0 {
		return ""
	}
	return fmt.Sprintf("%s/%d", network.String(), ones)
}

func ensureLANRoute(cidr string) error {
	out, err := exec.Command("ip", "rule", "show").CombinedOutput()
	if err != nil {
		return fmt.Errorf("ip rule show: %w", err)
	}
	want := "to " + cidr + " lookup main"
	if strings.Contains(string(out), want) {
		return nil
	}
	cmd := privileged("ip", "rule", "add", "pref", lanRulePref, "to", cidr, "lookup", "main")
	if b, err := cmd.CombinedOutput(); err != nil {
		if strings.Contains(string(b), "File exists") {
			return nil
		}
		return fmt.Errorf("ip rule add %s: %s", cidr, strings.TrimSpace(string(b)))
	}
	return nil
}

func ensureLANFirewall(cidr string) error {
	if !commandExists("nft") {
		return nil
	}
	if err := exec.Command("nft", "list", "table", "inet", "cloudflare-warp").Run(); err != nil {
		return nil
	}
	if err := insertLANAccept("input", "iifname", cidr, "saddr"); err != nil {
		return err
	}
	return insertLANAccept("output", "oifname", cidr, "daddr")
}

func insertLANAccept(chain, ifKey, cidr, addrKey string) error {
	listed, err := exec.Command("nft", "list", "chain", "inet", "cloudflare-warp", chain).CombinedOutput()
	if err != nil {
		return nil
	}
	needle := fmt.Sprintf(`%s != "CloudflareWARP" ip %s %s accept`, ifKey, addrKey, cidr)
	if strings.Contains(string(listed), needle) {
		return nil
	}
	rule := []string{
		"insert", "rule", "inet", "cloudflare-warp", chain,
		ifKey, "!=", "CloudflareWARP",
		"ip", addrKey, cidr,
		"accept",
	}
	cmd := privileged("nft", rule...)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nft %s %s: %s", chain, cidr, strings.TrimSpace(string(b)))
	}
	return nil
}
