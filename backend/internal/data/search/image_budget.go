package search

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

type imageFlight struct {
	done       chan struct{}
	changed    chan struct{}
	background bool
	waiting    error
	vectors    [][]float32
	err        error
}

// fillImageCache coalesces work for identical scoped document keys. Waiting
// requests may cancel independently; only complete vectors enter the cache.
func (e *EmbeddingEngine) fillImageCache(ctx context.Context, key string, build func(context.Context) ([][]float32, error)) ([][]float32, error) {
	for ctx.Err() == nil {
		e.imageCacheMu.Lock()
		if v, ok := e.imageCache[key]; ok {
			e.imageCacheMu.Unlock()
			return v, nil
		}
		flight, existing := e.imageFlights[key]
		if !existing {
			flight = &imageFlight{done: make(chan struct{}), changed: make(chan struct{}), background: embed.BackgroundInference(ctx)}
			e.imageFlights[key] = flight
		}
		e.imageCacheMu.Unlock()
		if !existing {
			return e.buildImageFlight(ctx, key, flight, build)
		}
		v, err := e.awaitImageFlight(ctx, flight)
		if err == nil || !embed.BackgroundInference(ctx) || flight.background {
			return v, err
		}
		// A foreground producer may have a shorter deadline or use fallback.
		// A background waiter can start its own attempt with its own budget.
	}
	return nil, ctx.Err()
}

func (e *EmbeddingEngine) buildImageFlight(ctx context.Context, key string, flight *imageFlight, build func(context.Context) ([][]float32, error)) ([][]float32, error) {
	if flight.background {
		ctx = embed.OnInferenceWait(ctx, func(err error) {
			e.imageCacheMu.Lock()
			flight.waiting = err
			close(flight.changed)
			flight.changed = make(chan struct{})
			e.imageCacheMu.Unlock()
		})
	}
	v, err := build(ctx)
	if err == nil {
		e.cacheImageVectors(key, v)
	}
	e.imageCacheMu.Lock()
	flight.vectors, flight.err = v, err
	delete(e.imageFlights, key)
	close(flight.done)
	e.imageCacheMu.Unlock()
	return v, err
}

func (e *EmbeddingEngine) awaitImageFlight(ctx context.Context, flight *imageFlight) ([][]float32, error) {
	background := embed.BackgroundInference(ctx)
	defer embed.SignalInferenceWait(ctx, nil)
	for {
		e.imageCacheMu.Lock()
		waiting, changed := flight.waiting, flight.changed
		e.imageCacheMu.Unlock()
		if !background && waiting != nil {
			return nil, waiting
		}
		embed.SignalInferenceWait(ctx, waiting)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-flight.done:
			return flight.vectors, flight.err
		case <-changed:
		}
	}
}

type imageTokenBucket struct {
	tokens float64
	last   time.Time
}

func (b imageTokenBucket) refill(now time.Time, rate, burst float64) imageTokenBucket {
	if b.last.IsZero() {
		b.tokens = burst
	} else {
		b.tokens = min(burst, b.tokens+max(0, now.Sub(b.last).Seconds())*rate)
	}
	b.last = now
	return b
}

// TryBeginImageSearch bounds foreground visual inference process-wide and per
// collection. Ordinary text search can safely skip the visual stage when busy.
func (e *EmbeddingEngine) TryBeginImageSearch(gid uuid.UUID) (func(), bool) {
	if !e.ImageSearchEnabled() {
		return nil, false
	}
	select {
	case e.imageSlots <- struct{}{}:
	default:
		return nil, false
	}
	release := func() { <-e.imageSlots }
	e.imageRateMu.Lock()
	defer e.imageRateMu.Unlock()
	now := time.Now()
	if len(e.imageGroupRates) >= 1024 {
		for id, b := range e.imageGroupRates {
			if now.Sub(b.last) > time.Minute {
				delete(e.imageGroupRates, id)
			}
		}
		if _, exists := e.imageGroupRates[gid]; !exists && len(e.imageGroupRates) >= 1024 {
			release()
			return nil, false
		}
	}
	global := e.imageGlobalRate.refill(now, 4, 12)
	local := e.imageGroupRates[gid].refill(now, 2, 8)
	if global.tokens < 1 || local.tokens < 1 {
		e.imageGlobalRate = global
		e.imageGroupRates[gid] = local
		release()
		return nil, false
	}
	global.tokens--
	local.tokens--
	e.imageGlobalRate = global
	e.imageGroupRates[gid] = local
	return release, true
}
