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
	b := NewImageBuild()
	t.Cleanup(b.Close)
	release := make(chan struct{})
	b.run = func(ctx context.Context, w io.Writer, port uint16) error {
		if port != 23100 {
			return errors.New("unexpected port")
		}
		io.WriteString(w, strings.Repeat("x", 20000)+"step 1")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
	require.Equal(t, "RUNNING", b.Start("first", 23100).State)
	require.Eventually(t, func() bool {
		return strings.HasSuffix(b.Status().Log, "step 1")
	}, time.Second, time.Millisecond)
	s := b.Status()
	require.Len(t, s.Log, 16<<10)
	require.Equal(t, s, b.Start("other tab", 9999))
	close(release)
	require.Eventually(t, func() bool { return b.Status().State == "SUCCEEDED" }, time.Second, time.Millisecond)
	require.Equal(t, "SUCCEEDED", b.Start("first", 23100).State)

	b.run = func(context.Context, io.Writer, uint16) error { return errors.New("build failed") }
	require.Equal(t, BuildStatus{State: "RUNNING", Port: 9090}, b.Start("second", 9090))
	require.Eventually(t, func() bool { return b.Status().State == "FAILED" }, time.Second, time.Millisecond)
	require.Equal(t, "\nbuild failed\n", b.Status().Log)
}

func TestImageBuildClose(t *testing.T) {
	b := NewImageBuild()
	b.run = func(ctx context.Context, _ io.Writer, _ uint16) error {
		<-ctx.Done()
		return ctx.Err()
	}
	b.Start("key", 8080)
	b.Close()
	require.Equal(t, "FAILED", b.Status().State)
	require.Contains(t, b.Status().Log, "canceled")
}
