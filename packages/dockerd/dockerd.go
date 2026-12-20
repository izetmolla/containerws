package dockerd

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/izetmolla/containerws/packages/dockerclient"
)

const (
	helperPath      = "/usr/local/lib/containerws/ensure-dockerd.sh"
	servicePath     = "/usr/local/lib/containerws/docker-service.sh"
	defaultHoldPath = "/var/run/containerws/docker.hold"
	watchInterval   = 5 * time.Second
)

var watchOnce sync.Once

// HoldPath is the desired-down marker used in direct mode so an explicit
// Stop is not undone by the watchdog. /var/run clears it on container restart.
func HoldPath() string {
	if v := strings.TrimSpace(os.Getenv("CONTAINERWS_DOCKER_HOLD")); v != "" {
		return v
	}
	return defaultHoldPath
}

func SetHold() error {
	p := HoldPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte("stopped\n"), 0o644)
}

func ClearHold() error {
	err := os.Remove(HoldPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func HoldActive() bool {
	_, err := os.Stat(HoldPath())
	return err == nil
}

func Installed() bool {
	for _, p := range []string{"/usr/local/bin/dockerd", "/usr/bin/dockerd"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true
		}
	}
	_, err := exec.LookPath("dockerd")
	return err == nil
}

// SystemdUsable reports whether systemd is actually PID 1 / managing units.
func SystemdUsable() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	if st, err := os.Stat("/run/systemd/system"); err == nil && st.IsDir() {
		return true
	}
	out, err := exec.Command("systemctl", "is-system-running").CombinedOutput()
	state := strings.TrimSpace(string(out))
	if err == nil {
		switch state {
		case "running", "degraded", "maintenance", "initializing", "starting":
			return true
		}
	}
	return false
}

func Reachable() bool {
	sock := dockerclient.SockPath()
	if _, err := os.Stat(sock); err != nil {
		return false
	}
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
		Timeout: 800 * time.Millisecond,
	}
	resp, err := client.Get("http://docker/_ping")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// Ensure starts dockerd when the API is down. Direct-mode hold is respected.
func Ensure(ctx context.Context) error {
	if Reachable() {
		return nil
	}
	if HoldActive() {
		return fmt.Errorf("docker held stopped")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if _, err := os.Stat(helperPath); err == nil {
		cmd := exec.CommandContext(ctx, helperPath)
		out, runErr := cmd.CombinedOutput()
		dockerclient.Reset()
		if runErr == nil && Reachable() {
			return nil
		}
		if runErr != nil && len(out) > 0 {
			log.Printf("dockerd: ensure helper: %s", strings.TrimSpace(string(out)))
		}
	}

	if !Installed() {
		return fmt.Errorf("dockerd not installed")
	}
	if liveDockerd() {
		_ = exec.Command("pkill", "-x", "dockerd").Run()
		_ = exec.Command("pkill", "-x", "containerd").Run()
		time.Sleep(time.Second)
	}
	clearStaleRuntime()
	_ = os.MkdirAll("/var/run", 0o755)
	_ = os.MkdirAll("/var/log", 0o755)
	_ = os.MkdirAll("/sys/fs/cgroup/docker", 0o755)
	_ = preferNoIptables()

	cmd := exec.Command(
		dockerdBin(),
		"--host=unix://"+dockerclient.SockPath(),
		"--pidfile=/var/run/docker-fresh.pid",
	)
	logf, err := os.OpenFile("/var/log/dockerd.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		cmd.Stdout = logf
		cmd.Stderr = logf
	}
	if err := cmd.Start(); err != nil {
		if logf != nil {
			_ = logf.Close()
		}
		return fmt.Errorf("start dockerd: %w", err)
	}
	go func() {
		_ = cmd.Wait()
		if logf != nil {
			_ = logf.Close()
		}
	}()
	dockerclient.Reset()
	return waitReady(ctx, 45*time.Second)
}

// Start clears an explicit hold and brings the engine up.
func Start(ctx context.Context) error {
	if err := ClearHold(); err != nil {
		return err
	}
	if SystemdUsable() {
		if out, err := exec.Command("systemctl", "start", "docker.service").CombinedOutput(); err == nil {
			if waitReady(ctx, 20*time.Second) == nil {
				return nil
			}
		} else if len(out) > 0 {
			log.Printf("dockerd: systemctl start: %s", strings.TrimSpace(string(out)))
		}
	}
	return Ensure(ctx)
}

// Stop records an explicit hold in direct mode and stops dockerd.
func Stop() error {
	if !SystemdUsable() {
		if err := SetHold(); err != nil {
			return err
		}
	} else {
		_ = exec.Command("systemctl", "stop", "docker.service").Run()
	}
	_ = exec.Command("pkill", "-x", "dockerd").Run()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !liveDockerd() && !Reachable() {
			_ = os.Remove(dockerclient.SockPath())
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	_ = exec.Command("pkill", "-9", "-x", "dockerd").Run()
	_ = os.Remove(dockerclient.SockPath())
	return nil
}

func Restart(ctx context.Context) error {
	_ = Stop()
	return Start(ctx)
}

// StartWatch keeps dockerd running in direct mode (cws as PID 1). systemd
// Restart= does not apply there, so a SIGTERM would otherwise leave the
// socket missing until someone starts the engine by hand.
func StartWatch() {
	watchOnce.Do(func() {
		go watchLoop()
	})
}

func watchLoop() {
	if SystemdUsable() {
		return
	}
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	watchOnceTick()
	for range ticker.C {
		watchOnceTick()
	}
}

func watchOnceTick() {
	if SystemdUsable() || !Installed() || HoldActive() || Reachable() {
		return
	}
	log.Printf("dockerd: engine is down in direct mode — restarting")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	if err := Ensure(ctx); err != nil {
		log.Printf("dockerd: restart failed: %v", err)
	}
}

func waitReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		dockerclient.Reset()
		if Reachable() {
			return nil
		}
		last = fmt.Errorf("docker API not ready")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
	if last == nil {
		last = fmt.Errorf("timeout")
	}
	return last
}

func dockerdBin() string {
	for _, p := range []string{"/usr/local/bin/dockerd", "/usr/bin/dockerd"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("dockerd"); err == nil {
		return p
	}
	return "dockerd"
}

func liveDockerd() bool {
	out, err := exec.Command("ps", "-eo", "stat,comm").Output()
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == "dockerd" && !strings.Contains(fields[0], "Z") {
			return true
		}
	}
	return false
}

func pidAlive(pid string) bool {
	if pid == "" {
		return false
	}
	b, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return false
	}
	s := string(b)
	_, rest, ok := strings.CutLast(s, ") ")
	if !ok || rest == "" {
		return false
	}
	return rest[0] != 'Z'
}

func clearStaleRuntime() {
	for _, path := range []string{
		"/var/run/docker.pid",
		"/run/docker.pid",
		"/var/run/docker-direct.pid",
		"/var/run/docker-fresh.pid",
		"/run/docker/containerd/containerd.pid",
		"/var/run/docker/containerd/containerd.pid",
	} {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if pidAlive(strings.TrimSpace(string(b))) {
			continue
		}
		_ = os.Remove(path)
	}
	if liveDockerd() {
		return
	}
	for _, sock := range []string{
		"/var/run/docker.sock",
		"/run/docker.sock",
		"/run/docker/containerd/containerd.sock",
		"/run/docker/containerd/containerd.sock.ttrpc",
		"/run/docker/containerd/containerd-debug.sock",
		"/var/run/docker/containerd/containerd.sock",
		"/var/run/docker/containerd/containerd.sock.ttrpc",
		"/var/run/docker/containerd/containerd-debug.sock",
	} {
		_ = os.Remove(sock)
	}
}

func preferNoIptables() error {
	path := "/etc/docker/daemon.json"
	_ = os.MkdirAll("/etc/docker", 0o755)
	cfg := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	cfg["iptables"] = false
	cfg["ip-forward"] = true
	if _, ok := cfg["storage-driver"]; !ok {
		cfg["storage-driver"] = "overlay2"
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// HelperPath and ServicePath are install locations written by Docker Engine.
func HelperPath() string  { return helperPath }
func ServicePath() string { return servicePath }
