package cfzerotrust

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const mdmPath = "/var/lib/cloudflare-warp/mdm.xml"

// MDMConfig is the Linux Cloudflare One Client policy file.
type MDMConfig struct {
	Organization string
	ClientID     string
	ClientSecret string
	AutoConnect  bool
}

func WriteMDM(cfg MDMConfig) error {
	org, err := NormalizeTeamName(cfg.Organization)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(mdmPath), 0o755); err != nil {
		return err
	}
	auto := 0
	if cfg.AutoConnect {
		auto = 1
	}
	var b strings.Builder
	b.WriteString("<dict>\n")
	fmt.Fprintf(&b, "  <key>organization</key>\n  <string>%s</string>\n", xmlEscape(org))
	b.WriteString("  <key>onboarding</key>\n  <false/>\n")
	fmt.Fprintf(&b, "  <key>auto_connect</key>\n  <integer>%d</integer>\n", auto)
	b.WriteString("  <key>service_mode</key>\n  <string>warp</string>\n")
	if id := strings.TrimSpace(cfg.ClientID); id != "" {
		fmt.Fprintf(&b, "  <key>auth_client_id</key>\n  <string>%s</string>\n", xmlEscape(id))
	}
	if secret := strings.TrimSpace(cfg.ClientSecret); secret != "" {
		fmt.Fprintf(&b, "  <key>auth_client_secret</key>\n  <string>%s</string>\n", xmlEscape(secret))
	}
	b.WriteString("</dict>\n")
	return os.WriteFile(mdmPath, []byte(b.String()), 0o600)
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		`&`, "&amp;",
		`<`, "&lt;",
		`>`, "&gt;",
		`"`, "&quot;",
		`'`, "&apos;",
	)
	return r.Replace(s)
}

func MDMPresent() bool {
	_, err := os.Stat(mdmPath)
	return err == nil
}
