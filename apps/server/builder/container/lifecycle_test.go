package container

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDockerLifecycle(t *testing.T) {
	if os.Getenv("WEBRIDGE_DOCKER_TEST") != "1" {
		t.Skip("requires Docker and test image")
	}
	testLifecycle(t, Docker{}, dockerCLI)
}

func TestWSLCLifecycle(t *testing.T) {
	if os.Getenv("WEBRIDGE_WSLC_TEST") != "1" {
		t.Skip("requires WSLC and test image")
	}
	testLifecycle(t, WSLC{}, wslcCLI)
}

func testLifecycle(t *testing.T, d Runtime, cmd cli) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	start := func(s Spec) State {
		t.Helper()
		if err := d.Start(ctx, s); err != nil {
			t.Fatal(err)
		}
		for {
			state, err := d.Inspect(ctx, s)
			if err != nil || !state.Running || (!state.Ready && !state.Starting) {
				t.Fatalf("inspect: %+v %v", state, err)
			}
			if state.Ready {
				return state
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	allocate := func() Spec {
		s := Spec{InstanceID: "inst_" + uuid.NewString(), Profile: "webridge-" + uuid.NewString()}
		t.Cleanup(func() {
			clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			if err := d.Stop(clean, s); err != nil {
				t.Error(err)
			}
			if _, err := cmd.run(clean, "volume", "rm", s.Profile); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	a := allocate()
	first := start(a)
	if _, err := cmd.run(ctx, "exec", "webridge-"+a.InstanceID, "touch", "/profile/persist"); err != nil {
		t.Fatal(err)
	}
	if err := d.Start(ctx, Spec{InstanceID: "other-" + a.InstanceID, Profile: a.Profile}); !errors.Is(err, ErrProfileInUse) {
		t.Fatalf("profile conflict: %v", err)
	}
	b := allocate()
	second := start(b)
	if _, err := cmd.run(ctx, "exec", "webridge-"+b.InstanceID, "test", "!", "-f", "/profile/persist"); err != nil {
		t.Fatal(err)
	}
	if err := d.Stop(ctx, Spec{InstanceID: a.InstanceID, Profile: b.Profile}); !errors.Is(err, ErrMismatch) {
		t.Fatalf("mismatch: %v", err)
	}
	if err := d.Stop(ctx, a); err != nil {
		t.Fatal(err)
	}
	if next := start(a); next.BootID == first.BootID {
		t.Fatal("stale boot ID")
	}
	if _, err := cmd.run(ctx, "exec", "webridge-"+a.InstanceID, "test", "-f", "/profile/persist"); err != nil {
		t.Fatal("profile lost")
	}
	if state, err := d.Inspect(ctx, b); err != nil || state.BootID != second.BootID || !state.Ready {
		t.Fatal("B interrupted")
	}
}
