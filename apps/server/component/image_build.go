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
	Port  uint16 `json:"port"`
}

// The local image has one tag. All pages share the latest build and log.
type ImageBuild struct {
	mu     sync.Mutex
	run    func(context.Context, io.Writer, uint16) error
	port   uint16
	key    string
	state  string
	log    []byte
	cancel context.CancelFunc
	done   chan struct{}
}

func NewImageBuild() *ImageBuild {
	return &ImageBuild{run: container.BuildWorkerImage, state: "IDLE"}
}

func (b *ImageBuild) Status() BuildStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	return BuildStatus{b.state, string(b.log), b.port}
}

func (b *ImageBuild) Start(key string, port uint16) BuildStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state != "RUNNING" && key != b.key {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		b.cancel, b.done = cancel, make(chan struct{})
		b.state, b.key, b.log, b.port = "RUNNING", key, nil, port
		go b.build(ctx)
	}
	return BuildStatus{b.state, string(b.log), b.port}
}

func (b *ImageBuild) build(ctx context.Context) {
	err := b.run(ctx, b, b.port)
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

func (b *ImageBuild) Write(p []byte) (int, error) {
	const limit = 16 << 10
	b.mu.Lock()
	defer b.mu.Unlock()
	b.log = append(b.log, p...)
	if len(b.log) > limit {
		b.log = b.log[len(b.log)-limit:]
	}
	return len(p), nil
}

func (b *ImageBuild) Close() {
	b.mu.Lock()
	cancel, done := b.cancel, b.done
	b.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}
