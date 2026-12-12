package cfzerotrust

import (
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/izetmolla/containerws/models"
	"gorm.io/gorm"
)

// ProbeResult is one reachability check against an allowed subnet target.
type ProbeResult struct {
	Target     ProbeTarget `json:"target"`
	Address    string      `json:"address,omitempty"`
	Reachable  bool        `json:"reachable"`
	ViaWARP    bool        `json:"via_warp"`
	Route      string      `json:"route,omitempty"`
	Error      string      `json:"error,omitempty"`
	DurationMS int64       `json:"duration_ms"`
}

func LoadTargets(db *gorm.DB) []ProbeTarget {
	raw, ok, err := models.GetOption(db, models.OptionCfZeroTrustTargets)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return []ProbeTarget{}
	}
	var targets []ProbeTarget
	if json.Unmarshal([]byte(raw), &targets) != nil {
		return []ProbeTarget{}
	}
	out, err := NormalizeTargets(targets)
	if err != nil {
		return []ProbeTarget{}
	}
	return out
}

func SaveTargets(db *gorm.DB, targets []ProbeTarget) error {
	b, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	return models.SetOption(db, models.OptionCfZeroTrustTargets, string(b))
}

func ProbeTargets(targets []ProbeTarget) []ProbeResult {
	out := make([]ProbeResult, 0, len(targets))
	for _, t := range targets {
		out = append(out, probeOne(t))
	}
	return out
}

func probeOne(t ProbeTarget) ProbeResult {
	start := time.Now()
	res := ProbeResult{Target: t}
	addr, err := ProbeAddress(t)
	if err != nil {
		res.Error = err.Error()
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	res.Address = addr
	host, _, _ := net.SplitHostPort(addr)
	res.Route, res.ViaWARP = routeFor(host)
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		res.Error = err.Error()
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	_ = conn.Close()
	res.Reachable = true
	res.DurationMS = time.Since(start).Milliseconds()
	return res
}

func routeFor(host string) (string, bool) {
	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return "", false
		}
		ip = ips[0]
	}
	out, err := exec.Command("ip", "route", "get", ip.String()).Output()
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(out))
	low := strings.ToLower(line)
	via := strings.Contains(low, "cloudflare") || strings.Contains(low, "warp")
	return line, via
}

func FormatProbeError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%v", err)
}
