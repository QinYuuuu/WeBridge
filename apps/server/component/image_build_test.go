package component

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestImageBuild(t *testing.T) {
	release := make(chan struct{})
	runs := 0
	b := newImageBuild(func(ctx context.Context, w io.Writer) error {
		runs++
		if runs > 1 {
			return errors.New("build failed")
		}
		io.WriteString(w, strings.Repeat("x", 20000)+"step 1")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	})
	t.Cleanup(b.Close)
	require.Equal(t, BuildStatus{State: "IDLE"}, b.Status())
	require.Equal(t, "RUNNING", b.Start("first").State)
	require.Eventually(t, func() bool {
		return strings.HasSuffix(b.Status().Log, "step 1")
	}, time.Second, time.Millisecond)
	s := b.Status()
	require.Len(t, s.Log, 16<<10)
	require.Equal(t, s, b.Start("other tab"))
	close(release)
	require.Eventually(t, func() bool { return b.Status().State == "SUCCEEDED" }, time.Second, time.Millisecond)
	require.Equal(t, "SUCCEEDED", b.Start("first").State)

	require.Equal(t, BuildStatus{State: "RUNNING"}, b.Start("second"))
	require.Eventually(t, func() bool { return b.Status().State == "FAILED" }, time.Second, time.Millisecond)
	require.Equal(t, "\nbuild failed\n", b.Status().Log)
}

func TestImageBuildClose(t *testing.T) {
	b := newImageBuild(func(ctx context.Context, _ io.Writer) error {
		<-ctx.Done()
		return ctx.Err()
	})
	b.Start("key")
	b.Close()
	require.Equal(t, "FAILED", b.Status().State)
	require.Contains(t, b.Status().Log, "canceled")
}
