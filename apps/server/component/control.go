package component

import (
	"context"
	"io"
	"sync"
	"time"

	"webridge/apps/server/common/types"
)

type controlStream struct {
	io.ReadWriteCloser
	close func() error
}

func (s *controlStream) Close() error { return s.close() }

func (c *instanceComponentImpl) OpenControl(ctx context.Context, id, preview, token string) (io.ReadWriteCloser, error) {
	if c.workerClients == nil {
		return nil, types.ErrPreviewDisabled
	}
	lifetime, release, err := c.previews.Reserve(ctx, id, preview, token)
	if err != nil {
		return nil, err
	}
	bounded, cancel := context.WithTimeout(lifetime, 7*time.Second)
	defer cancel()
	stream, err := c.connectControl(bounded, id, preview, token)
	if err != nil {
		release()
		return nil, err
	}
	closeStream := sync.OnceValue(func() error {
		err := stream.Close()
		release()
		return err
	})
	context.AfterFunc(lifetime, func() { closeStream() })
	return &controlStream{stream, closeStream}, nil
}

func (c *instanceComponentImpl) connectControl(ctx context.Context, id, preview, token string) (io.ReadWriteCloser, error) {
	p, err := c.previews.Lookup(id, preview, token)
	if err != nil {
		return nil, err
	}
	item, err := c.previewInstance(ctx, p)
	if err != nil {
		return nil, err
	}
	port, err := c.workerPort(ctx, item)
	if err != nil {
		return nil, workerFailure(ctx, err)
	}
	stream, err := c.workerClients.ForPort(port).Control(ctx)
	if err != nil {
		if err == types.ErrBusy {
			return nil, err
		}
		return nil, workerFailure(ctx, err)
	}
	if err := c.verifyPreview(ctx, p, item, port); err != nil {
		stream.Close()
		return nil, err
	}
	return stream, nil
}
