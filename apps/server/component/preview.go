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
}

func (p previewGrant) valid(now time.Time) bool {
	return now.Before(p.ExpiresAt) && now.Before(p.last.Add(previewIdle))
}

func (p previewGrant) matches(i types.Instance) bool {
	return workerReady(i) && p.instance == i.ID && p.boot == i.Boot && p.Generation == i.Generation
}

type previewStore struct {
	mu     sync.Mutex
	grants map[string]previewGrant
}

func (s *previewStore) purge(instance string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, p := range s.grants {
		if p.instance == instance || !p.valid(now) {
			delete(s.grants, id)
		}
	}
}

func (c *instanceComponentImpl) OpenPreview(ctx context.Context, id, token, key string) (types.Preview, error) {
	if c.clientForPort == nil {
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
	delete(s.grants, preview)
	return nil
}

func (c *instanceComponentImpl) PreviewFrame(ctx context.Context, id, preview, token string) (*types.PreviewFrame, error) {
	p, err := c.previews.lookup(id, preview, token)
	if err != nil {
		return nil, err
	}
	row, err := c.instances.FindByPublicID(ctx, id)
	if err != nil {
		return nil, err
	}
	item := instanceDTO(*row)
	if !p.matches(item) {
		c.ClosePreview(id, preview, token)
		return nil, types.ErrNotFound
	}
	bounded, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	port, err := c.workerPort(bounded, item)
	if err != nil {
		return nil, workerFailure(bounded, err)
	}
	frame, err := c.clientForPort(port).Frame(bounded)
	if err != nil {
		return nil, workerFailure(bounded, err)
	}

	// A port may be rebound, or the user may stop or close during capture.
	current, err := c.workerPort(bounded, item)
	if err != nil || current != port {
		return nil, workerFailure(bounded, worker.ErrUnavailable)
	}
	row, err = c.instances.FindByPublicID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !p.matches(instanceDTO(*row)) {
		c.ClosePreview(id, preview, token)
		return nil, types.ErrNotFound
	}
	if _, err := c.previews.lookup(id, preview, token); err != nil {
		return nil, err
	}
	return frame, nil
}
