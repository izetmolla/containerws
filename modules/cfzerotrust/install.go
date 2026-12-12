package cfzerotrust

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type installState struct {
	mu        sync.RWMutex
	running   bool
	startedAt time.Time
	finished  bool
	success   bool
	errText   string
	log       string
}

var install = &installState{}

func InstallStatus() map[string]any {
	install.mu.RLock()
	defer install.mu.RUnlock()
	return map[string]any{
		"running":    install.running,
		"finished":   install.finished,
		"success":    install.success,
		"error":      install.errText,
		"log":        truncateLog(install.log, 12000),
		"started_at": formatTime(install.startedAt),
	}
}

func StartInstall() bool {
	install.mu.Lock()
	if install.running {
		install.mu.Unlock()
		return false
	}
	if lookWarpCLI() != "" {
		install.running = false
		install.finished = true
		install.success = true
		install.errText = ""
		install.log = "Cloudflare One Client already installed"
		install.mu.Unlock()
		return false
	}
	install.running = true
	install.finished = false
	install.success = false
	install.errText = ""
	install.log = ""
	install.startedAt = time.Now()
	install.mu.Unlock()

	go runInstall()
	return true
}

func runInstall() {
	appendInstallLog("Starting Cloudflare One Client install\n")
	err := installClient()
	install.mu.Lock()
	defer install.mu.Unlock()
	install.running = false
	install.finished = true
	if err != nil {
		install.success = false
		install.errText = err.Error()
		install.log += "ERROR: " + err.Error() + "\n"
		return
	}
	install.success = true
	install.log += "Install finished\n"
}

func installClient() error {
	switch {
	case commandExists("apt-get"):
		return installAPT()
	case commandExists("dnf"):
		return installDNF()
	default:
		return fmt.Errorf("unsupported package manager: need apt-get or dnf")
	}
}

func installAPT() error {
	codename := osRelease("VERSION_CODENAME")
	if codename == "" {
		codename = "noble"
	}
	script := fmt.Sprintf(`
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
install -d -m 0755 /usr/share/keyrings
curl -fsSL https://pkg.cloudflareclient.com/pubkey.gpg | gpg --yes --dearmor --output /usr/share/keyrings/cloudflare-warp-archive-keyring.gpg
write_list() {
  echo "deb [signed-by=/usr/share/keyrings/cloudflare-warp-archive-keyring.gpg] https://pkg.cloudflareclient.com/ $1 main" > /etc/apt/sources.list.d/cloudflare-client.list
}
ok=0
for c in %q noble jammy bookworm; do
  write_list "$c"
  if apt-get update --assume-yes; then
    ok=1
    break
  fi
done
if [ "$ok" != 1 ]; then
  echo "Cloudflare APT repository update failed"
  exit 1
fi
if apt-cache show cloudflare-mesh >/dev/null 2>&1; then
  apt-get install --assume-yes cloudflare-mesh
else
  apt-get install --assume-yes cloudflare-warp
fi
systemctl enable --now warp-svc || true
`, codename)
	return runLogged("bash", "-lc", script)
}

func installDNF() error {
	script := `
set -euo pipefail
repo_file="$(mktemp)"
curl -fsSL https://pkg.cloudflareclient.com/cloudflare-warp-ascii.repo --output "$repo_file"
install -m 0644 "$repo_file" /etc/yum.repos.d/cloudflare-warp.repo
rm -f "$repo_file"
if dnf -q list --available cloudflare-mesh >/dev/null 2>&1; then
  dnf install -y cloudflare-mesh
else
  dnf install -y cloudflare-warp
fi
systemctl enable --now warp-svc || true
`
	return runLogged("bash", "-lc", script)
}

func runLogged(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	base := privileged(name, args...)
	cmd := exec.CommandContext(ctx, base.Path, base.Args[1:]...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	appendInstallLog(buf.String())
	if ctx.Err() != nil {
		return fmt.Errorf("install timed out")
	}
	return err
}

func appendInstallLog(s string) {
	install.mu.Lock()
	defer install.mu.Unlock()
	install.log += s
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func osRelease(key string) string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	prefix := key + "="
	for line := range strings.SplitSeq(string(b), "\n") {
		if after, ok := strings.CutPrefix(line, prefix); ok {
			return strings.Trim(after, `"'`)
		}
	}
	return ""
}

func truncateLog(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
