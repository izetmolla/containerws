package cfzerotrust

import (
	"os"
	"os/exec"
	"strings"

	"github.com/izetmolla/containerws/models"
	"gorm.io/gorm"
)

// Status is the Zero Trust client snapshot shown in the frontend.
type Status struct {
	ModuleEnabled bool              `json:"module_enabled"`
	Installed     bool              `json:"installed"`
	WarpCLI       string            `json:"warp_cli,omitempty"`
	DaemonActive  bool              `json:"daemon_active"`
	TunAvailable  bool              `json:"tun_available"`
	MDMPresent    bool              `json:"mdm_present"`
	Organization  string            `json:"organization,omitempty"`
	Registered    bool              `json:"registered"`
	Connected     bool              `json:"connected"`
	Registration  string            `json:"registration,omitempty"`
	ClientStatus  string            `json:"client_status,omitempty"`
	Package       string            `json:"package,omitempty"`
	Install       map[string]any    `json:"install"`
	Enroll        map[string]any    `json:"enroll"`
	Targets        []ProbeTarget     `json:"targets"`
	IncludeSubnets []IncludeSubnet   `json:"include_subnets"`
	Routes         []string          `json:"routes"`
	Notes          map[string]string `json:"notes"`
}

func CollectStatus(db *gorm.DB) Status {
	cli := lookWarpCLI()
	reg := ""
	st := ""
	if cli != "" {
		reg = RegistrationShow()
		st = ClientStatus()
	}
	org, _, _ := models.GetOption(db, models.OptionCfZeroTrustOrganization)
	return Status{
		ModuleEnabled: models.ModuleEnabled(db, models.OptionCfZeroTrustModuleEnabled),
		Installed:     cli != "",
		WarpCLI:       cli,
		DaemonActive:  daemonActive(),
		TunAvailable:  tunAvailable(),
		MDMPresent:    MDMPresent(),
		Organization:  org,
		Registered:    registeredFrom(reg),
		Connected:     connectedFrom(st),
		Registration:  reg,
		ClientStatus:  st,
		Package:       installedPackage(),
		Install:       InstallStatus(),
		Enroll:        EnrollStatus(),
		Targets:        LoadTargets(db),
		IncludeSubnets: IncludedSubnets(),
		Routes:         warpRoutes(),
		Notes: map[string]string{
			"login":   "Identity enrollment uses Cloudflare Access. Open the login URL, sign in, then paste the com.cloudflare.warp:// token if the CLI does not pick it up automatically.",
			"subnets": "Allowed private CIDRs come from Zero Trust tunnel routes and the device profile Split Tunnels list. Add those CIDRs here to probe them after the client connects.",
			"tun":     "The client needs /dev/net/tun. Containers must run with NET_ADMIN and the TUN device.",
			"lan":     "While connected, the local LAN IP stays reachable so the app can still be opened from outside on that address.",
		},
	}
}

func daemonActive() bool {
	if exec.Command("systemctl", "is-active", "--quiet", "warp-svc").Run() == nil {
		return true
	}
	return exec.Command("pgrep", "-x", "warp-svc").Run() == nil
}

func tunAvailable() bool {
	_, err := os.Stat("/dev/net/tun")
	return err == nil
}

func installedPackage() string {
	for _, name := range []string{"cloudflare-mesh", "cloudflare-warp"} {
		if commandExists("dpkg-query") {
			if exec.Command("dpkg-query", "-W", "-f=${Status}", name).Run() == nil {
				out, err := exec.Command("dpkg-query", "-W", "-f=${Status}", name).Output()
				if err == nil && strings.Contains(string(out), "install ok installed") {
					return name
				}
			}
		}
		if commandExists("rpm") {
			if exec.Command("rpm", "-q", name).Run() == nil {
				return name
			}
		}
	}
	return ""
}

func warpRoutes() []string {
	out, err := exec.Command("ip", "route").Output()
	if err != nil {
		return nil
	}
	var routes []string
	for line := range strings.SplitSeq(string(out), "\n") {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		low := strings.ToLower(l)
		if strings.Contains(low, "cloudflare") || strings.Contains(low, "warp") || strings.Contains(low, "cf-") {
			routes = append(routes, l)
		}
	}
	return routes
}
