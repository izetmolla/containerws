package cfzerotrust

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

var teamNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,62}$`)

var loginURLRE = regexp.MustCompile(`https://[^\s"'<>]+`)

// NormalizeTeamName accepts a Zero Trust team name or *.cloudflareaccess.com host.
func NormalizeTeamName(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimSuffix(s, "/")
	if host, _, ok := strings.Cut(s, "/"); ok {
		s = host
	}
	s = strings.TrimSuffix(strings.ToLower(s), ".cloudflareaccess.com")
	if s == "" {
		return "", fmt.Errorf("Zero Trust team name is required")
	}
	if !teamNameRE.MatchString(s) {
		return "", fmt.Errorf("invalid Zero Trust team name %q", raw)
	}
	return s, nil
}

func TeamCertsURL(org string) string {
	return "https://" + org + ".cloudflareaccess.com/cdn-cgi/access/certs"
}

func ExtractLoginURL(output string) string {
	for _, match := range loginURLRE.FindAllString(output, -1) {
		u, err := url.Parse(strings.TrimRight(match, ".,);"))
		if err != nil {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if strings.Contains(host, "cloudflareaccess.com") || strings.Contains(host, "cloudflare.com") {
			return u.String()
		}
	}
	return ""
}

func NormalizeRegistrationToken(org, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("registration token is required")
	}
	if strings.HasPrefix(s, "com.cloudflare.warp://") {
		return s, nil
	}
	if strings.HasPrefix(s, "https://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", fmt.Errorf("invalid registration URL")
		}
		token := u.Query().Get("token")
		if token == "" {
			return "", fmt.Errorf("registration URL is missing token")
		}
		host := u.Hostname()
		if host == "" {
			host = org + ".cloudflareaccess.com"
		}
		return "com.cloudflare.warp://" + host + "/auth?token=" + url.QueryEscape(token), nil
	}
	org, err := NormalizeTeamName(org)
	if err != nil {
		return "", err
	}
	return "com.cloudflare.warp://" + org + ".cloudflareaccess.com/auth?token=" + url.QueryEscape(s), nil
}

// ProbeTarget is a private host or CIDR the enrolled device should reach.
type ProbeTarget struct {
	Name string `json:"name,omitempty"`
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

func NormalizeTargets(in []ProbeTarget) ([]ProbeTarget, error) {
	out := make([]ProbeTarget, 0, len(in))
	seen := map[string]struct{}{}
	for _, t := range in {
		host := strings.TrimSpace(t.Host)
		if host == "" {
			continue
		}
		if strings.Contains(host, "/") {
			if _, _, err := net.ParseCIDR(host); err != nil {
				return nil, fmt.Errorf("invalid CIDR %q", host)
			}
		} else if ip := net.ParseIP(host); ip == nil {
			if _, err := NormalizeHostname(host); err != nil {
				return nil, err
			}
		}
		port := t.Port
		if port < 0 || port > 65535 {
			return nil, fmt.Errorf("invalid port %d", port)
		}
		key := strings.ToLower(host) + ":" + fmt.Sprintf("%d", port)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ProbeTarget{
			Name: strings.TrimSpace(t.Name),
			Host: host,
			Port: port,
		})
	}
	return out, nil
}

func NormalizeHostname(host string) (string, error) {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "" || strings.ContainsAny(h, " /\\") {
		return "", fmt.Errorf("invalid host %q", host)
	}
	return h, nil
}

func ProbeAddress(t ProbeTarget) (string, error) {
	host := strings.TrimSpace(t.Host)
	port := t.Port
	if port == 0 {
		port = 443
	}
	if strings.Contains(host, "/") {
		ip, ipnet, err := net.ParseCIDR(host)
		if err != nil {
			return "", err
		}
		probe := firstUsableIP(ip, ipnet)
		return net.JoinHostPort(probe.String(), fmt.Sprintf("%d", port)), nil
	}
	return net.JoinHostPort(host, fmt.Sprintf("%d", port)), nil
}

func firstUsableIP(ip net.IP, ipnet *net.IPNet) net.IP {
	v4 := ip.To4()
	if v4 == nil {
		return ip
	}
	out := append(net.IP(nil), v4...)
	ones, bits := ipnet.Mask.Size()
	if bits-ones >= 2 {
		out[3]++
		if !ipnet.Contains(out) {
			return v4
		}
	}
	return out
}
