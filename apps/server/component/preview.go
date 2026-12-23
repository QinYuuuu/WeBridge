package component

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

const previewIdle = 90 * time.Second

// A grant contains only binding metadata, never credentials for the Worker or images.
type previewGrant struct {
	types.Preview
	instance, boot, token, key string
	last                       time.Time
	control                    context.CancelFunc
}

func (p previewGrant) valid(now time.Time) bool {
	return now.Before(p.ExpiresAt) && (p.control != nil || now.Before(p.last.Add(previewIdle)))
}

func (p previewGrant) matches(i types.Instance) bool {
	return workerReady(i) && p.instance == i.ID && p.boot == i.Boot && p.Generation == i.Generation
}

type previewStore struct {
	mu     sync.Mutex
	grants map[string]previewGrant
}

func (s *previewStore) revoke(id string) {
	if stop := s.grants[id].control; stop != nil {
		stop()
	}
	delete(s.grants, id)
}

func (s *previewStore) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.grants {
		s.revoke(id)
	}
}

func (s *previewStore) purge(instance string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, p := range s.grants {
		if p.instance == instance || !p.valid(now) {
			s.revoke(id)
		}
	}
}

func (c *instanceComponentImpl) OpenPreview(ctx context.Context, id, token, key string) (types.Preview, error) {
	if c.workerClients == nil {
		return types.Preview{}, types.ErrPreviewDisabled
	}
	row, err := c.instances.FindByPublicID(ctx, id)
	if err != nil {
		return types.Preview{}, err
	}
	item := instanceDTO(*row)
	if !workerReady(item) {
		return types.Preview{}, types.ErrNotRunning
	}
	s := &c.previews
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, p := range s.grants {
		if p.instance == id && p.token == token && p.key == key && p.valid(now) {
			if !p.matches(item) {
				return types.Preview{}, types.ErrConflict
			}
			return p.Preview, nil
		}
	}
	if len(s.grants) >= 128 {
		return types.Preview{}, types.ErrBusy
	}
	if s.grants == nil {
		s.grants = make(map[string]previewGrant)
	}
	p := types.Preview{ID: "pv_" + uuid.NewString(), Generation: item.Generation, ExpiresAt: now.Add(10 * time.Minute)}
	s.grants[p.ID] = previewGrant{Preview: p, instance: id, boot: item.Boot, token: token, key: key, last: now}
	return p, nil
}

func (s *previewStore) lookup(id, preview, token string) (previewGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.grants[preview]
	now := time.Now()
	if !ok || p.instance != id || p.token != token || !p.valid(now) {
		return previewGrant{}, types.ErrNotFound
	}
	p.last = now
	s.grants[preview] = p
	return p, nil
}

func (c *instanceComponentImpl) ClosePreview(id, preview, token string) error {
	s := &c.previews
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.grants[preview]
	if !ok || p.instance != id || p.token != token {
		return types.ErrNotFound
	}
	s.revoke(preview)
	return nil
}

func (c *instanceComponentImpl) previewInstance(ctx context.Context, p previewGrant) (types.Instance, error) {
	row, err := c.instances.FindByPublicID(ctx, p.instance)
	if err != nil {
		return types.Instance{}, err
	}
	item := instanceDTO(*row)
	if !p.matches(item) {
		c.ClosePreview(p.instance, p.ID, p.token)
		return types.Instance{}, types.ErrNotFound
	}
	return item, nil
}

func (c *instanceComponentImpl) PreviewFrame(ctx context.Context, id, preview, token string) (*types.PreviewFrame, error) {
	if c.workerClients == nil {
		return nil, types.ErrPreviewDisabled
	}
	p, err := c.previews.lookup(id, preview, token)
	if err != nil {
		return nil, err
	}
	item, err := c.previewInstance(ctx, p)
	if err != nil {
		return nil, err
	}
	bounded, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	port, err := c.workerPort(bounded, item)
	if err != nil {
		return nil, workerFailure(bounded, err)
	}
	frame, err := c.workerClients.ForPort(port).Frame(bounded)
	if err != nil {
		return nil, workerFailure(bounded, err)
	}

	if err := c.verifyPreview(bounded, p, item, port); err != nil {
		return nil, err
	}
	return frame, nil
}

func (c *instanceComponentImpl) verifyPreview(ctx context.Context, p previewGrant, item types.Instance, port uint16) error {
	// Re-check the binding after capture or connection setup, before sending data.
	current, err := c.workerPort(ctx, item)
	if err != nil || current != port {
		return workerFailure(ctx, worker.ErrUnavailable)
	}
	if _, err := c.previewInstance(ctx, p); err != nil {
		return err
	}
	_, err = c.previews.lookup(item.ID, p.ID, p.token)
	return err
}
