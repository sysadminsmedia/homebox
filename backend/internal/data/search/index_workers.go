package search

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"

	sqlitedriver "modernc.org/sqlite"
	sqlite "modernc.org/sqlite/lib"
)

// RunIndexJobs runs a bounded number of jobs while consuming their results
// serially. A consumer that returns false stops new work and drains started
// jobs. The caller's context controls cancellation of work already in flight.
func RunIndexJobs[T any](ctx context.Context, concurrency, count int, work func(int) T, consume func(T) bool) {
	if count == 0 {
		return
	}
	if concurrency <= 1 || count == 1 {
		for i := 0; i < count && ctx.Err() == nil; i++ {
			if !consume(work(i)) {
				return
			}
		}
		return
	}
	jobs := make(chan int)
	results := make(chan T)
	dispatch, stop := context.WithCancel(ctx)
	defer stop()
	var workers sync.WaitGroup
	for range min(count, concurrency) {
		workers.Go(func() {
			for i := range jobs {
				if dispatch.Err() != nil {
					return
				}
				results <- work(i)
			}
		})
	}
	go func() {
		for i := range count {
			select {
			case jobs <- i:
			case <-dispatch.Done():
				close(jobs)
				workers.Wait()
				close(results)
				return
			}
		}
		close(jobs)
		workers.Wait()
		close(results)
	}()
	for result := range results {
		if !consume(result) {
			stop()
		}
	}
}

func (e *EmbeddingEngine) PhotoIndexConcurrency(local bool) int {
	if local {
		return min(e.indexConcurrency, 4, runtime.GOMAXPROCS(0))
	}
	return e.indexConcurrency
}

func (e *EmbeddingEngine) writeIndex(ctx context.Context, write func() error) error {
	select {
	case e.indexWrites <- struct{}{}:
		defer func() { <-e.indexWrites }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for _, wait := range []time.Duration{20 * time.Millisecond, 40 * time.Millisecond} {
		err := write()
		var dbErr *sqlitedriver.Error
		if !errors.As(err, &dbErr) || (dbErr.Code()&255 != sqlite.SQLITE_BUSY && dbErr.Code()&255 != sqlite.SQLITE_LOCKED) {
			return err
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return write()
}
