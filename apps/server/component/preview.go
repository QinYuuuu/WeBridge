package component

import (
	"context"
	"net/netip"
	"time"

	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

func (c *instanceComponentImpl) OpenPreview(ctx context.Context, id, token, key string) (types.Preview, error) {
	if c.workerClients == nil {
		return types.Preview{}, types.ErrPreviewDisabled
	}
	row, err := c.instances.FindByPublicID(ctx, id)
	if err != nil {
		return types.Preview{}, err
	}
	item := instanceDTO(*row)
	if !c.workerEnabled(item) {
		return types.Preview{}, types.ErrPreviewDisabled
	}
	if !workerReady(item) {
		return types.Preview{}, types.ErrNotRunning
	}
	return c.previews.Open(item, token, key)
}

func (c *instanceComponentImpl) ClosePreview(id, preview, token string) error {
	return c.previews.Close(id, preview, token)
}

func (c *instanceComponentImpl) previewInstance(ctx context.Context, p types.PreviewGrant) (types.Instance, error) {
	row, err := c.instances.FindByPublicID(ctx, p.InstanceID)
	if err != nil {
		return types.Instance{}, err
	}
	item := instanceDTO(*row)
	if !workerReady(item) || !p.Matches(item) {
		c.ClosePreview(p.InstanceID, p.ID, p.Token)
		return types.Instance{}, types.ErrNotFound
	}
	if !c.workerEnabled(item) {
		return types.Instance{}, types.ErrPreviewDisabled
	}
	return item, nil
}

func (c *instanceComponentImpl) PreviewFrame(ctx context.Context, id, preview, token string) (*types.PreviewFrame, error) {
	if c.workerClients == nil {
		return nil, types.ErrPreviewDisabled
	}
	p, err := c.previews.Lookup(id, preview, token)
	if err != nil {
		return nil, err
	}
	item, err := c.previewInstance(ctx, p)
	if err != nil {
		return nil, err
	}
	bounded, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	client, endpoint, err := c.workerClient(bounded, item)
	if err != nil {
		return nil, workerFailure(bounded, err)
	}
	frame, err := client.Frame(bounded)
	if err != nil {
		return nil, workerFailure(bounded, err)
	}

	if err := c.verifyPreview(bounded, p, item, endpoint); err != nil {
		return nil, err
	}
	return frame, nil
}

func (c *instanceComponentImpl) verifyPreview(ctx context.Context, p types.PreviewGrant, item types.Instance, endpoint netip.AddrPort) error {
	// Re-check the binding after capture or connection setup, before sending data.
	current, err := c.workerEndpoint(ctx, item)
	if err != nil || current != endpoint {
		return workerFailure(ctx, worker.ErrUnavailable)
	}
	if _, err := c.previewInstance(ctx, p); err != nil {
		return err
	}
	_, err = c.previews.Lookup(item.ID, p.ID, p.Token)
	return err
}
