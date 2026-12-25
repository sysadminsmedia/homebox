package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestRobustRerankingReplayGroupIsolationAndMutation(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	group, other := uuid.New(), uuid.New()
	docs := map[uuid.UUID]experimentalDoc{a: {identity: "Camera"}, b: {identity: "Lens"}}
	calls := 0
	c := newRerankClient(config.EmbeddingConf{Provider: "openrouter", APIKey: "test-key", Experimental: true})
	c.client.Transport = rerankRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		var req rerankRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Len(t, req.Documents, 2)
		rec := httptest.NewRecorder()
		_, _ = rec.WriteString(`{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.1}]}`)
		return rec.Result(), nil
	})
	ctx := context.Background()
	rank := func(gid uuid.UUID, q string) ([]uuid.UUID, error) {
		return c.rankForGroup(ctx, gid, q, []uuid.UUID{a, b}, docs)
	}
	for range 100 {
		ids, err := rank(group, "camera lens")
		require.NoError(t, err)
		require.Equal(t, []uuid.UUID{b, a}, ids)
	}
	require.Equal(t, 1, calls, "replayed query must not incur another call")
	_, err := rank(other, "camera lens")
	require.NoError(t, err)
	require.Equal(t, 2, calls, "cache must not cross collections")
	docs[b] = experimentalDoc{identity: "Zoom Lens"}
	_, err = rank(group, "camera lens")
	require.NoError(t, err)
	require.Equal(t, 3, calls, "document changes invalidate cached ranking")
	// Remaining collection tokens are bounded; an invited member cannot
	// bypass the group budget by varying the query or using another API key.
	for i := 0; i < rerankLocalBurst-2; i++ {
		_, err = rank(group, fmt.Sprintf("query %d repeated", i))
		require.NoError(t, err)
	}
	_, err = rank(group, "novel query exceeding budget")
	require.ErrorIs(t, err, errRerankBusy)
	require.Equal(t, rerankLocalBurst+1, calls)
	_, err = rank(group, "camera lens")
	require.NoError(t, err, "cached query remains available when budget exhausted")
}

func TestRobustRerankConcurrencyAndGlobalBudget(t *testing.T) {
	guard := &rerankGuard{}
	now := time.Now()
	groups := make([]uuid.UUID, rerankConcurrent)
	for i := range groups {
		groups[i] = uuid.New()
		_, hit, allowed := guard.begin(now, groups[i], [32]byte{byte(i)})
		require.False(t, hit)
		require.True(t, allowed)
	}
	_, _, allowed := guard.begin(now, groups[0], [32]byte{9})
	require.False(t, allowed, "collection concurrency limited")
	_, _, allowed = guard.begin(now, uuid.New(), [32]byte{9})
	require.False(t, allowed, "process concurrency limited")
	for i, gid := range groups {
		guard.finish(now, gid, [32]byte{byte(i)}, nil, false)
	}
	for i := rerankConcurrent; i < rerankGlobalBurst; i++ {
		gid := uuid.New()
		key := [32]byte{byte(i)}
		_, _, allowed = guard.begin(now, gid, key)
		require.True(t, allowed)
		guard.finish(now, gid, key, nil, false)
	}
	_, _, allowed = guard.begin(now, uuid.New(), [32]byte{9})
	require.False(t, allowed, "global request budget cannot be evaded with new groups")
	_, _, allowed = guard.begin(now.Add(time.Minute), groups[0], [32]byte{9})
	require.True(t, allowed, "budget refills")
}
