package cfzerotrust

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func lookWarpCLI() string {
	if p, err := exec.LookPath("warp-cli"); err == nil {
		return p
	}
	for _, p := range []string{"/usr/bin/warp-cli", "/usr/local/bin/warp-cli"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func warpCLI(ctx context.Context, args ...string) (string, error) {
	bin := lookWarpCLI()
	if bin == "" {
		return "", fmt.Errorf("warp-cli is not installed")
	}
	full := append([]string{"--accept-tos"}, args...)
	cmd := exec.CommandContext(ctx, bin, full...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := strings.TrimSpace(buf.String())
	if err != nil {
		if out == "" {
			return "", err
		}
		return out, fmt.Errorf("%s: %w", out, err)
	}
	return out, nil
}

func warpCLITimeout(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return warpCLI(ctx, args...)
}

func privileged(name string, args ...string) *exec.Cmd {
	if os.Geteuid() == 0 {
		return exec.Command(name, args...)
	}
	sudoArgs := append([]string{"-n", name}, args...)
	return exec.Command("sudo", sudoArgs...)
}

func RestartDaemon() error {
	cmd := privileged("systemctl", "restart", "warp-svc")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if startErr := startWarpDaemon(); startErr == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return err
	}
	return fmt.Errorf("%s: %w", msg, err)
}

func startWarpDaemon() error {
	if exec.Command("pgrep", "-x", "warp-svc").Run() == nil {
		return nil
	}
	_ = os.MkdirAll("/var/lib/cloudflare-warp", 0o755)
	_ = os.MkdirAll("/run/cloudflare-warp", 0o755)
	_ = os.MkdirAll("/var/log/cloudflare-warp", 0o755)
	logFile, err := os.OpenFile("/var/log/cloudflare-warp/warp-svc.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	cmd := privileged("/usr/bin/warp-svc")
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	go func() {
		_ = cmd.Wait()
		_ = logFile.Close()
	}()
	time.Sleep(time.Second)
	if exec.Command("pgrep", "-x", "warp-svc").Run() != nil {
		return fmt.Errorf("warp-svc failed to start")
	}
	return nil
}

func Connect() error {
	_, err := warpCLITimeout(20*time.Second, "connect")
	if err != nil {
		return err
	}
	return EnsureLANAccess()
}

func Disconnect() error {
	_, err := warpCLITimeout(20*time.Second, "disconnect")
	return err
}

func RegistrationShow() string {
	out, err := warpCLITimeout(8*time.Second, "registration", "show")
	if err != nil && out == "" {
		return err.Error()
	}
	return out
}

func ClientStatus() string {
	out, err := warpCLITimeout(8*time.Second, "status")
	if err != nil && out == "" {
		return err.Error()
	}
	return out
}

func registeredFrom(text string) bool {
	s := strings.ToLower(text)
	if s == "" {
		return false
	}
	if strings.Contains(s, "missing") || strings.Contains(s, "unable") || strings.Contains(s, "not registered") {
		return false
	}
	return strings.Contains(s, "account") || strings.Contains(s, "organization") || strings.Contains(s, "device") || strings.Contains(s, "registered")
}

func connectedFrom(text string) bool {
	s := strings.ToLower(text)
	if strings.Contains(s, "disconnected") {
		return false
	}
	return strings.Contains(s, "connected")
}
