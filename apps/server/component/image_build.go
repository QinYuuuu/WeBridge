package component

import (
	"context"
	"io"
	"sync"
	"time"

	"webridge/apps/server/builder/container"
)

type BuildStatus struct {
	State string `json:"state"`
	Log   string `json:"log"`
}

// ImageBuild manages the shared build and log for the local Worker image.
type ImageBuild interface {
	Start(key string) BuildStatus
	Status() BuildStatus
	Close()
}

type imageBuildImpl struct {
	mu     sync.Mutex
	run    func(context.Context, io.Writer) error
	key    string
	state  string
	log    []byte
	cancel context.CancelFunc
	done   chan struct{}
}

func NewImageBuild() ImageBuild {
	return newImageBuild(container.BuildWorkerImage)
}

func NewDockerImageBuild() ImageBuild {
	return newImageBuild(container.BuildDockerWorkerImage)
}

func newImageBuild(run func(context.Context, io.Writer) error) ImageBuild {
	return &imageBuildImpl{run: run, state: "IDLE"}
}

func (b *imageBuildImpl) Status() BuildStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	return BuildStatus{State: b.state, Log: string(b.log)}
}

func (b *imageBuildImpl) Start(key string) BuildStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state != "RUNNING" && key != b.key {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		b.cancel, b.done = cancel, make(chan struct{})
		b.state, b.key, b.log = "RUNNING", key, nil
		go b.build(ctx)
	}
	return BuildStatus{State: b.state, Log: string(b.log)}
}

func (b *imageBuildImpl) build(ctx context.Context) {
	err := b.run(ctx, b)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		io.WriteString(b, "\n"+err.Error()+"\n")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cancel()
	b.state = "SUCCEEDED"
	if err != nil {
		b.state = "FAILED"
	}
	close(b.done)
}

func (b *imageBuildImpl) Write(p []byte) (int, error) {
	const limit = 16 << 10
	b.mu.Lock()
	defer b.mu.Unlock()
	b.log = append(b.log, p...)
	if len(b.log) > limit {
		b.log = b.log[len(b.log)-limit:]
	}
	return len(p), nil
}

func (b *imageBuildImpl) Close() {
	b.mu.Lock()
	cancel, done := b.cancel, b.done
	b.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}
