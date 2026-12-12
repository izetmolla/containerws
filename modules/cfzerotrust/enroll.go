package cfzerotrust

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type enrollState struct {
	mu        sync.RWMutex
	running   bool
	startedAt time.Time
	finished  bool
	success   bool
	errText   string
	log       string
	loginURL  string
	cmd       *exec.Cmd
}

var enroll = &enrollState{}

func EnrollStatus() map[string]any {
	enroll.mu.RLock()
	defer enroll.mu.RUnlock()
	return map[string]any{
		"running":    enroll.running,
		"finished":   enroll.finished,
		"success":    enroll.success,
		"error":      enroll.errText,
		"log":        truncateLog(enroll.log, 8000),
		"login_url":  enroll.loginURL,
		"started_at": formatTime(enroll.startedAt),
	}
}

func ValidateTeamReachable(org string) error {
	org, err := NormalizeTeamName(org)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, TeamCertsURL(org), nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("team name check failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return fmt.Errorf("team %q is not reachable (HTTP %d)", org, res.StatusCode)
	}
	return nil
}

func StartIdentityEnroll(org string) (bool, string, error) {
	org, err := NormalizeTeamName(org)
	if err != nil {
		return false, "", err
	}
	if lookWarpCLI() == "" {
		return false, "", fmt.Errorf("install the Cloudflare One Client first")
	}
	if err := WriteMDM(MDMConfig{Organization: org, AutoConnect: true}); err != nil {
		return false, "", err
	}
	_ = RestartDaemon()

	enroll.mu.Lock()
	if enroll.running {
		url := enroll.loginURL
		enroll.mu.Unlock()
		return false, url, nil
	}
	enroll.running = true
	enroll.finished = false
	enroll.success = false
	enroll.errText = ""
	enroll.log = ""
	enroll.loginURL = ""
	enroll.startedAt = time.Now()
	enroll.mu.Unlock()

	go runIdentityEnroll(org)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		st := EnrollStatus()
		if u, _ := st["login_url"].(string); u != "" {
			return true, u, nil
		}
		if finished, _ := st["finished"].(bool); finished {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	st := EnrollStatus()
	url, _ := st["login_url"].(string)
	return true, url, nil
}

func runIdentityEnroll(org string) {
	bin := lookWarpCLI()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--accept-tos", "registration", "new", org)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	enroll.mu.Lock()
	enroll.cmd = cmd
	enroll.mu.Unlock()

	if err := cmd.Start(); err != nil {
		finishEnroll(false, err.Error(), buf.String())
		return
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			out := buf.String()
			if url := ExtractLoginURL(out); url != "" {
				setEnrollURL(url)
			}
			if err != nil {
				if registeredFrom(RegistrationShow()) {
					finishEnroll(true, "", out)
					return
				}
				finishEnroll(false, err.Error(), out)
				return
			}
			finishEnroll(registeredFrom(RegistrationShow()) || strings.Contains(strings.ToLower(out), "success"), "", out)
			return
		case <-ticker.C:
			out := buf.String()
			appendEnrollLog(out)
			if url := ExtractLoginURL(out); url != "" {
				setEnrollURL(url)
			}
			if registeredFrom(RegistrationShow()) {
				_ = cmd.Process.Kill()
				finishEnroll(true, "", out)
				return
			}
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			finishEnroll(false, "enrollment timed out", buf.String())
			return
		}
	}
}

func ApplyRegistrationToken(org, raw string) error {
	tokenURL, err := NormalizeRegistrationToken(org, raw)
	if err != nil {
		return err
	}
	_, err = warpCLITimeout(20*time.Second, "registration", "token", tokenURL)
	return err
}

func EnrollServiceToken(org, clientID, clientSecret string) error {
	clientID = strings.TrimSpace(clientID)
	clientSecret = strings.TrimSpace(clientSecret)
	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("service token client id and secret are required")
	}
	if err := WriteMDM(MDMConfig{
		Organization: org,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AutoConnect:  true,
	}); err != nil {
		return err
	}
	if err := RestartDaemon(); err != nil {
		return err
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if registeredFrom(RegistrationShow()) {
			_ = Connect()
			return nil
		}
		time.Sleep(1 * time.Second)
	}
	return fmt.Errorf("service token enrollment did not complete; check device enrollment permissions")
}

func setEnrollURL(url string) {
	enroll.mu.Lock()
	defer enroll.mu.Unlock()
	enroll.loginURL = url
}

func appendEnrollLog(s string) {
	enroll.mu.Lock()
	defer enroll.mu.Unlock()
	enroll.log = s
}

func finishEnroll(ok bool, errText, log string) {
	enroll.mu.Lock()
	defer enroll.mu.Unlock()
	enroll.running = false
	enroll.finished = true
	enroll.success = ok
	enroll.errText = errText
	if log != "" {
		enroll.log = log
	}
	enroll.cmd = nil
}
