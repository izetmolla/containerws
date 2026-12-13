package cfzerotrust

import (
	"encoding/json"
	"os"
	"strings"
	"time"
)

const warpConfPath = "/var/lib/cloudflare-warp/conf.json"

// IncludeSubnet is one CIDR or host the Zero Trust profile sends through WARP.
type IncludeSubnet struct {
	Address     string `json:"address"`
	Description string `json:"description,omitempty"`
}

// IncludedSubnets reads the live Cloudflare include list.
func IncludedSubnets() []IncludeSubnet {
	if lookWarpCLI() != "" {
		if out, err := warpCLITimeout(8*time.Second, "tunnel", "ip", "list"); err == nil {
			if got := ParseIncludedRoutes(out); len(got) > 0 {
				return got
			}
		}
		if out, err := warpCLITimeout(8*time.Second, "settings"); err == nil {
			if got := ParseIncludedRoutes(out); len(got) > 0 {
				return got
			}
		}
	}
	return includedFromConf(warpConfPath)
}

// ParseIncludedRoutes extracts include-mode CIDRs from warp-cli output.
func ParseIncludedRoutes(text string) []IncludeSubnet {
	lines := strings.Split(text, "\n")
	start := -1
	for i, line := range lines {
		low := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(low, "included routes:") ||
			strings.Contains(low, "include mode, with hosts/ips:") {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return []IncludeSubnet{}
	}

	out := make([]IncludeSubnet, 0)
	seen := map[string]struct{}{}
	for _, line := range lines[start:] {
		trim := strings.TrimSpace(line)
		if trim == "" {
			if len(out) > 0 {
				break
			}
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && len(out) > 0 {
			break
		}
		item, ok := parseIncludeLine(trim)
		if !ok {
			if len(out) > 0 {
				break
			}
			continue
		}
		key := strings.ToLower(item.Address)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

func parseIncludeLine(line string) (IncludeSubnet, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return IncludeSubnet{}, false
	}
	addr := line
	desc := ""
	if i := strings.LastIndex(line, " ("); i > 0 && strings.HasSuffix(line, ")") {
		addr = strings.TrimSpace(line[:i])
		desc = strings.TrimSpace(line[i+2 : len(line)-1])
	}
	if addr == "" || strings.ContainsAny(addr, " \t") {
		return IncludeSubnet{}, false
	}
	if !looksLikeIncludeAddress(addr) {
		return IncludeSubnet{}, false
	}
	return IncludeSubnet{Address: addr, Description: desc}, true
}

func looksLikeIncludeAddress(addr string) bool {
	if strings.Contains(addr, "/") {
		return strings.ContainsAny(addr, ".:")
	}
	return strings.ContainsAny(addr, ".:")
}

func includedFromConf(path string) []IncludeSubnet {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []IncludeSubnet{}
	}
	var conf struct {
		Policy struct {
			Include []IncludeSubnet `json:"include"`
		} `json:"policy"`
	}
	if json.Unmarshal(raw, &conf) != nil {
		return []IncludeSubnet{}
	}
	out := make([]IncludeSubnet, 0, len(conf.Policy.Include))
	seen := map[string]struct{}{}
	for _, item := range conf.Policy.Include {
		addr := strings.TrimSpace(item.Address)
		if addr == "" {
			continue
		}
		key := strings.ToLower(addr)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, IncludeSubnet{
			Address:     addr,
			Description: strings.TrimSpace(item.Description),
		})
	}
	return out
}
