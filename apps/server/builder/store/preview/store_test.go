package preview

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/common/types"
)

func TestPreviewExpiry(t *testing.T) {
	for _, idle := range []bool{true, false} {
		var s storeImpl
		p, err := s.Open(types.Instance{ID: "a"}, "page", "key")
		require.NoError(t, err)
		grant := s.grants[p.ID]
		if idle {
			grant.last = time.Now().Add(-idleTimeout)
		} else {
			grant.ExpiresAt = time.Now()
		}
		s.grants[p.ID] = grant
		_, err = s.Lookup("a", p.ID, "page")
		require.ErrorIs(t, err, types.ErrNotFound)
		s.Purge("")
		require.Empty(t, s.grants)
	}
}
