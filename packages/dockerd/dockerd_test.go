package dockerd

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestHoldRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONTAINERWS_DOCKER_HOLD", filepath.Join(dir, "docker.hold"))
	if HoldActive() {
		t.Fatal("hold should start clear")
	}
	if err := SetHold(); err != nil {
		t.Fatal(err)
	}
	if !HoldActive() {
		t.Fatal("expected hold")
	}
	if err := ClearHold(); err != nil {
		t.Fatal(err)
	}
	if HoldActive() {
		t.Fatal("hold should be cleared")
	}
}

func TestEnsureRespectsHold(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONTAINERWS_DOCKER_HOLD", filepath.Join(dir, "docker.hold"))
	t.Setenv("DOCKER_HOST", "unix://"+filepath.Join(dir, "missing.sock"))
	if err := SetHold(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := Ensure(ctx)
	if err == nil {
		t.Fatal("expected held-stopped error")
	}
}
