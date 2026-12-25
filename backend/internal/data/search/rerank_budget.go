package search

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	rerankCacheLimit = 256
	rerankCacheTTL   = 5 * time.Minute
	rerankGroupLimit = 1024
	rerankConcurrent = 4
	// At most 6 new requests/min per collection and 30/min per process
	// after the initial burst. Cache hits are free and do not spend tokens.
	rerankLocalRate   = .1
	rerankLocalBurst  = 4
	rerankGlobalRate  = .5
	rerankGlobalBurst = 8
)

var errRerankBusy = errors.New("reranker rate or concurrency limit reached")

type rerankCacheEntry struct {
	ids     []uuid.UUID
	expires time.Time
}

// All state here is process-local and bounded. Group keys protect collection
// identities and prevent replay through an invited member or MCP token from
// bypassing the spend limit. The cache stores hashes and IDs, not raw queries.
type rerankGuard struct {
	mu     sync.Mutex
	cache  map[[32]byte]rerankCacheEntry
	groups map[uuid.UUID]imageTokenBucket
	global imageTokenBucket
	active map[uuid.UUID]bool
}

func rerankCacheKey(gid uuid.UUID, query string, ids []uuid.UUID, docs map[uuid.UUID]experimentalDoc) [32]byte {
	type candidate struct {
		ID   uuid.UUID
		Text string
	}
	input := struct {
		Group      uuid.UUID
		Query      string
		Candidates []candidate
	}{Group: gid, Query: boundedText(query, 2048), Candidates: make([]candidate, 0, len(ids))}
	for _, id := range ids {
		input.Candidates = append(input.Candidates, candidate{id, boundedText(docs[id].rich(), 4096)})
	}
	// These fixed types cannot fail JSON marshaling.
	raw, _ := json.Marshal(input)
	return sha256.Sum256(raw)
}

// begin returns a cache hit or grants at most one concurrent inference per
// group and a bounded number globally. In-flight duplicates fall back to
// first-stage ranking instead of sharing a paid request or waiting.
func (g *rerankGuard) begin(now time.Time, gid uuid.UUID, key [32]byte) (cached []uuid.UUID, hit, allowed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v, ok := g.cache[key]; ok {
		if now.Before(v.expires) {
			return slices.Clone(v.ids), true, false
		}
		delete(g.cache, key)
	}
	if g.active[gid] || len(g.active) >= rerankConcurrent {
		return nil, false, false
	}
	if g.groups == nil {
		g.groups = make(map[uuid.UUID]imageTokenBucket)
		g.active = make(map[uuid.UUID]bool)
	}
	if len(g.groups) >= rerankGroupLimit {
		for id, bucket := range g.groups {
			if !g.active[id] && now.Sub(bucket.last) > time.Minute {
				delete(g.groups, id)
			}
		}
		if _, exists := g.groups[gid]; !exists && len(g.groups) >= rerankGroupLimit {
			return nil, false, false
		}
	}
	global := g.global.refill(now, rerankGlobalRate, rerankGlobalBurst)
	local := g.groups[gid].refill(now, rerankLocalRate, rerankLocalBurst)
	ok := global.tokens >= 1 && local.tokens >= 1
	if ok {
		global.tokens--
		local.tokens--
		g.active[gid] = true
	}
	g.global, g.groups[gid] = global, local
	return nil, false, ok
}

func (g *rerankGuard) finish(now time.Time, gid uuid.UUID, key [32]byte, ids []uuid.UUID, success bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.active, gid)
	if !success {
		return
	}
	if g.cache == nil {
		g.cache = make(map[[32]byte]rerankCacheEntry, rerankCacheLimit)
	}
	if len(g.cache) >= rerankCacheLimit {
		var oldestKey [32]byte
		var oldestTime time.Time
		for k, entry := range g.cache {
			if !now.Before(entry.expires) {
				delete(g.cache, k)
			} else if oldestTime.IsZero() || entry.expires.Before(oldestTime) {
				oldestKey, oldestTime = k, entry.expires
			}
		}
		if len(g.cache) >= rerankCacheLimit {
			delete(g.cache, oldestKey)
		}
	}
	g.cache[key] = rerankCacheEntry{slices.Clone(ids), now.Add(rerankCacheTTL)}
}

func (c *rerankClient) rankForGroup(ctx context.Context, gid uuid.UUID, query string, ids []uuid.UUID, docs map[uuid.UUID]experimentalDoc) ([]uuid.UUID, error) {
	query = boundedText(query, 2048)
	if query == "" || len(ids) == 0 {
		return ids, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n := min(len(ids), rerankWindow)
	key := rerankCacheKey(gid, query, ids[:n], docs)
	ranked, hit, allowed := c.guard.begin(time.Now(), gid, key)
	if !hit {
		if !allowed {
			return nil, errRerankBusy
		}
		var err error
		ranked, err = c.rank(ctx, query, ids[:n], docs)
		c.guard.finish(time.Now(), gid, key, ranked, err == nil)
		if err != nil {
			return nil, err
		}
	}
	if c.minScore == 0 {
		ranked = append(ranked, ids[n:]...)
	}
	return ranked, nil
}
