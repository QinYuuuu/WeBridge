package preview

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"webridge/apps/server/common/types"
)

const idleTimeout = 90 * time.Second

type entry struct {
	types.PreviewGrant
	key     string
	last    time.Time
	control context.CancelFunc
}

func (p entry) valid(now time.Time) bool {
	return now.Before(p.ExpiresAt) && (p.control != nil || now.Before(p.last.Add(idleTimeout)))
}

// Store manages preview sessions and exclusive control of each instance.
type Store interface {
	Open(item types.Instance, token, key string) (types.Preview, error)
	Lookup(id, preview, token string) (types.PreviewGrant, error)
	Close(id, preview, token string) error
	Reserve(ctx context.Context, id, preview, token string) (context.Context, func(), error)
	Purge(instance string)
	CloseAll()
}

type storeImpl struct {
	mu     sync.Mutex
	grants map[string]entry
}

var defaultStore storeImpl

// GetStore returns the shared preview sessions and control reservations for this process.
func GetStore() Store { return &defaultStore }

func (s *storeImpl) revoke(id string) {
	if stop := s.grants[id].control; stop != nil {
		stop()
	}
	delete(s.grants, id)
}

func (s *storeImpl) CloseAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.grants {
		s.revoke(id)
	}
}

func (s *storeImpl) Purge(instance string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, p := range s.grants {
		if p.InstanceID == instance || !p.valid(now) {
			s.revoke(id)
		}
	}
}

func (s *storeImpl) Open(item types.Instance, token, key string) (types.Preview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, p := range s.grants {
		if p.InstanceID == item.ID && p.Token == token && p.key == key && p.valid(now) {
			if !p.Matches(item) {
				return types.Preview{}, types.ErrConflict
			}
			return p.Preview, nil
		}
	}
	if len(s.grants) >= 128 {
		return types.Preview{}, types.ErrBusy
	}
	if s.grants == nil {
		s.grants = make(map[string]entry)
	}
	p := types.Preview{ID: "pv_" + uuid.NewString(), Generation: item.Generation, ExpiresAt: now.Add(10 * time.Minute)}
	s.grants[p.ID] = entry{
		PreviewGrant: types.PreviewGrant{Preview: p, InstanceID: item.ID, Boot: item.Boot, Token: token},
		key:          key,
		last:         now,
	}
	return p, nil
}

func (s *storeImpl) Lookup(id, preview, token string) (types.PreviewGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.grants[preview]
	now := time.Now()
	if !ok || p.InstanceID != id || p.Token != token || !p.valid(now) {
		return types.PreviewGrant{}, types.ErrNotFound
	}
	p.last = now
	s.grants[preview] = p
	return p.PreviewGrant, nil
}

func (s *storeImpl) Close(id, preview, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.grants[preview]
	if !ok || p.InstanceID != id || p.Token != token {
		return types.ErrNotFound
	}
	s.revoke(preview)
	return nil
}

// Reserve control before dialing. Other pages may still preview the instance.
func (s *storeImpl) Reserve(ctx context.Context, id, preview, token string) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.grants[preview]
	if !ok || p.InstanceID != id || p.Token != token || !p.valid(time.Now()) {
		return nil, nil, types.ErrNotFound
	}
	for _, other := range s.grants {
		if other.InstanceID == id && other.control != nil {
			return nil, nil, types.ErrBusy
		}
	}
	lifetime, cancel := context.WithDeadline(ctx, p.ExpiresAt)
	p.control = cancel
	s.grants[preview] = p
	release := func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		if grant, ok := s.grants[preview]; ok {
			grant.control = nil
			grant.last = time.Now()
			s.grants[preview] = grant
		}
	}
	return lifetime, release, nil
}
