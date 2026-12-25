package component

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockcontainer "webridge/apps/server/_mocks/webridge/apps/server/builder/container"
)

func TestImageBuild(t *testing.T) {
	release := make(chan struct{})
	rt := mockcontainer.NewMockRuntime(t)
	rt.EXPECT().BuildImage(mock.Anything, mock.Anything, false).RunAndReturn(func(ctx context.Context, w io.Writer, _ bool) error {
		io.WriteString(w, strings.Repeat("x", 20000)+"step 1")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}).Once()
	rt.EXPECT().BuildImage(mock.Anything, mock.Anything, true).Return(errors.New("build failed")).Once()
	b := newImageBuild(rt)
	t.Cleanup(b.Close)
	require.Equal(t, BuildStatus{State: "IDLE"}, b.Status())
	require.Equal(t, "RUNNING", b.Start("first", false).State)
	require.Eventually(t, func() bool {
		return strings.HasSuffix(b.Status().Log, "step 1")
	}, time.Second, time.Millisecond)
	s := b.Status()
	require.Len(t, s.Log, 16<<10)
	require.Equal(t, s, b.Start("other tab", true))
	close(release)
	require.Eventually(t, func() bool { return b.Status().State == "SUCCEEDED" }, time.Second, time.Millisecond)
	require.Equal(t, "SUCCEEDED", b.Start("first", false).State)

	require.Equal(t, BuildStatus{State: "RUNNING"}, b.Start("second", true))
	require.Eventually(t, func() bool { return b.Status().State == "FAILED" }, time.Second, time.Millisecond)
	require.Equal(t, "\nbuild failed\n", b.Status().Log)
}

func TestImageBuildClose(t *testing.T) {
	rt := mockcontainer.NewMockRuntime(t)
	rt.EXPECT().BuildImage(mock.Anything, mock.Anything, false).RunAndReturn(func(ctx context.Context, _ io.Writer, _ bool) error {
		<-ctx.Done()
		return ctx.Err()
	}).Once()
	b := newImageBuild(rt)
	b.Start("key", false)
	b.Close()
	require.Equal(t, "FAILED", b.Status().State)
	require.Contains(t, b.Status().Log, "canceled")
}
