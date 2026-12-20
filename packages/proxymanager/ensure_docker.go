package proxymanager

import (
	"context"
	"fmt"

	"github.com/izetmolla/containerws/models"
	"github.com/izetmolla/containerws/packages/dockerd"
)

// ComponentCheck is the result of verifying the active engine's dependencies.
type ComponentCheck struct {
	Engine      string   `json:"engine"`
	Runtime     string   `json:"runtime"`
	Ready       bool     `json:"ready"`
	Missing     []string `json:"missing,omitempty"`
	Details     []string `json:"details,omitempty"`
	DockerReady bool     `json:"docker_ready"`
}

// CheckComponents validates that binaries / Docker needed for settings are present.
func CheckComponents(settings *models.ProxySettings, runtime *RuntimeStatus) ComponentCheck {
	out := ComponentCheck{Ready: true}
	if settings == nil {
		out.Ready = false
		out.Missing = []string{"proxy settings"}
		return out
	}
	out.Engine = settings.ActiveEngine
	switch settings.ActiveEngine {
	case models.ProxyEngineFiber:
		out.Runtime = "in-process"
		out.Details = append(out.Details, "Fiber uses in-process reverse proxy")
		return out

	case models.ProxyEngineNginx:
		out.Runtime = settings.NginxRuntime
		if settings.NginxRuntime == models.ProxyRuntimeHost {
			if runtime == nil || !runtime.NginxInstalled {
				out.Ready = false
				out.Missing = append(out.Missing, "nginx binary")
			} else {
				out.Details = append(out.Details, "nginx binary: "+runtime.NginxBinary)
			}
			return out
		}
		return checkDockerRuntime(out, runtime, "nginx")

	case models.ProxyEngineTraefik:
		out.Runtime = settings.TraefikRuntime
		if settings.TraefikRuntime == models.ProxyRuntimeHost {
			if runtime == nil || !runtime.TraefikInstalled {
				out.Ready = false
				out.Missing = append(out.Missing, "traefik binary")
			} else {
				out.Details = append(out.Details, "traefik binary: "+runtime.TraefikBinary)
			}
			return out
		}
		return checkDockerRuntime(out, runtime, "traefik")

	default:
		out.Ready = false
		out.Missing = append(out.Missing, fmt.Sprintf("unsupported engine %q", settings.ActiveEngine))
		return out
	}
}

func checkDockerRuntime(out ComponentCheck, runtime *RuntimeStatus, label string) ComponentCheck {
	out.Runtime = models.ProxyRuntimeDocker
	if runtime != nil && runtime.DockerAvailable {
		out.DockerReady = true
		out.Details = append(out.Details, label+" docker runtime: docker available")
		return out
	}
	out.Ready = false
	out.DockerReady = false
	msg := "docker engine"
	if runtime != nil && runtime.DockerError != "" {
		msg = "docker engine (" + runtime.DockerError + ")"
	}
	out.Missing = append(out.Missing, msg)
	return out
}

// EnsureDockerRunning pings Docker and, if unavailable, best-effort starts dockerd
// (needed in direct-mode containers without systemd).
func EnsureDockerRunning(ctx context.Context) error {
	return dockerd.Ensure(ctx)
}
