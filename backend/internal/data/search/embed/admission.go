package embed

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxInlineWait = time.Minute

// InferenceLimits shares admission state across the embedding engine's clients.
type InferenceLimits struct {
	mu       sync.Mutex
	capacity int
	domains  map[inferenceDomain]*inferenceState
	quota    map[string]time.Time
}

type inferenceDomain struct {
	origin, model, account string
	credential             [32]byte
}

type inferenceState struct {
	active, limit, successes int
	epoch                    uint64
	until                    time.Time
	rateLimited              bool
	hardUntil                time.Time
	backoff                  time.Duration
	changed                  chan struct{}
}

func NewInferenceLimits(capacity int) *InferenceLimits {
	return &InferenceLimits{capacity: capacity, domains: make(map[inferenceDomain]*inferenceState), quota: make(map[string]time.Time)}
}

type inferenceContextKey struct{}
type inferenceContext struct {
	limits     *InferenceLimits
	background bool
	wait       func(error)
}

func (l *InferenceLimits) Context(ctx context.Context, background bool) context.Context {
	return context.WithValue(ctx, inferenceContextKey{}, inferenceContext{limits: l, background: background})
}

func inferenceFrom(ctx context.Context) inferenceContext {
	value, _ := ctx.Value(inferenceContextKey{}).(inferenceContext)
	return value
}

func (l *InferenceLimits) ForegroundContext(ctx context.Context) context.Context {
	if inferenceFrom(ctx).limits == l {
		return ctx
	}
	return l.Context(ctx, false)
}

func BackgroundInference(ctx context.Context) bool {
	return inferenceFrom(ctx).background
}

// OnInferenceWait lets cache fills expose a background wait to foreground
// callers that would otherwise wait on the same result.
func SignalInferenceWait(ctx context.Context, err error) {
	if notify := inferenceFrom(ctx).wait; notify != nil {
		notify(err)
	}
}

func OnInferenceWait(ctx context.Context, notify func(error)) context.Context {
	value := inferenceFrom(ctx)
	previous := value.wait
	value.wait = func(err error) {
		notify(err)
		if previous != nil {
			previous(err)
		}
	}
	return context.WithValue(ctx, inferenceContextKey{}, value)
}

type inferenceDelay struct {
	cause      error
	at         time.Time
	rateLimit  bool
	dailyQuota bool
	hard       bool
	suppressed bool
}

func (e *inferenceDelay) Error() string { return e.cause.Error() }
func (e *inferenceDelay) Unwrap() error { return e.cause }

func RetryAt(err error) time.Time {
	var delay *inferenceDelay
	if errors.As(err, &delay) {
		return delay.at
	}
	return time.Time{}
}

func IsRateLimited(err error) bool {
	var delay *inferenceDelay
	return errors.As(err, &delay) && delay.rateLimit
}

func InferenceSuppressed(err error) bool {
	var delay *inferenceDelay
	return errors.As(err, &delay) && delay.suppressed
}

func retryAfter(value string, now time.Time) time.Time {
	value = strings.TrimSpace(value)
	const maxDelay = 24 * time.Hour
	if value != "" && strings.Trim(value, "0123456789") == "" {
		seconds, err := strconv.ParseUint(value, 10, 64)
		if err != nil || seconds > uint64(maxDelay/time.Second) {
			return now.Add(maxDelay)
		}
		if seconds != 0 {
			return now.Add(time.Duration(seconds) * time.Second)
		}
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		if at.Sub(now) > maxDelay {
			return now.Add(maxDelay)
		}
		return at
	}
	return time.Time{}
}

func dailyQuotaReached(body []byte) bool {
	var envelope struct {
		Errors []struct {
			Code int `json:"code"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(body, &envelope)
	for _, entry := range envelope.Errors {
		if entry.Code == 3036 {
			return true
		}
	}
	return false
}

func inferenceHTTPError(resp *http.Response, cause error, daily, hard bool) error {
	now := time.Now()
	at := retryAfter(resp.Header.Get("Retry-After"), now)
	if resp.StatusCode != http.StatusTooManyRequests && (resp.StatusCode != http.StatusServiceUnavailable || at.IsZero()) {
		return cause
	}
	if daily {
		at = now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	}
	return &inferenceDelay{cause: cause, at: at, rateLimit: true, dailyQuota: daily, hard: daily || hard}
}

// Keep URLs, headers and input out of logs while retaining timeout identity.
func inferenceTransportError(cause, err error) error {
	var transportErr net.Error
	if errors.As(err, &transportErr) && transportErr.Timeout() {
		return fmt.Errorf("%w: %w", cause, context.DeadlineExceeded)
	}
	return cause
}

func runInference[T any](ctx context.Context, endpoint, key, model string, cause error, attempt func() (T, error)) (T, error) {
	settings := inferenceFrom(ctx)
	if settings.limits == nil {
		return attempt()
	}
	domain := inferenceKey(endpoint, key, model)
	var zero T
	for tries := 0; ; tries++ {
		epoch, err := settings.limits.admit(ctx, settings, domain, cause)
		if err != nil {
			return zero, err
		}
		value, err := attempt()
		err = settings.limits.finish(settings.background, domain, epoch, ctx, err)
		var delay *inferenceDelay
		if !settings.background || tries >= 2 || !errors.As(err, &delay) || delay.hard || delay.at.IsZero() {
			return value, err
		}
	}
}

func inferenceKey(endpoint, key, model string) inferenceDomain {
	u, _ := url.Parse(endpoint)
	domain := inferenceDomain{model: model, credential: sha256.Sum256([]byte(key))}
	if u == nil {
		return domain
	}
	domain.origin = strings.ToLower(u.Scheme + "://" + u.Host)
	if domain.origin == "https://api.cloudflare.com" {
		prefix, found := strings.CutPrefix(u.Path, "/client/v4/accounts/")
		account, route, hasRoute := strings.Cut(prefix, "/")
		if found && hasRoute && strings.HasPrefix(route, "ai/") {
			domain.account = strings.ToLower(account)
		}
	}
	return domain
}

func (l *InferenceLimits) admit(ctx context.Context, settings inferenceContext, domain inferenceDomain, cause error) (uint64, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		l.mu.Lock()
		state := l.domains[domain]
		if state == nil {
			state = &inferenceState{limit: l.capacity, changed: make(chan struct{})}
			l.domains[domain] = state
		}
		now := time.Now()
		var blocked *inferenceDelay
		var waiting *inferenceDelay
		switch {
		case now.Before(l.quota[domain.account]):
			blocked = &inferenceDelay{cause: cause, at: l.quota[domain.account], rateLimit: true, hard: true, suppressed: true}
		case !settings.background:
			epoch := state.epoch
			if epoch > 0 && now.Before(state.until) {
				epoch--
			}
			l.mu.Unlock()
			return epoch, nil
		case now.Before(state.hardUntil):
			blocked = &inferenceDelay{cause: cause, at: state.hardUntil, rateLimit: true, hard: true, suppressed: true}
		case now.Before(state.until):
			blocked = &inferenceDelay{cause: cause, at: state.until, rateLimit: state.rateLimited, suppressed: true}
		case state.active < state.limit:
			state.active++
			epoch := state.epoch
			l.mu.Unlock()
			return epoch, nil
		case state.backoff > 0:
			waiting = &inferenceDelay{cause: cause, rateLimit: state.rateLimited, suppressed: true}
		}
		changed := state.changed
		l.mu.Unlock()

		var delay time.Duration
		if blocked != nil {
			waiting = blocked
			delay = time.Until(blocked.at)
			if delay <= 0 {
				continue
			}
			deadline, bounded := ctx.Deadline()
			if blocked.hard || delay > maxInlineWait || (bounded && !blocked.at.Before(deadline)) {
				return 0, blocked
			}
		}
		if err := waitForInference(ctx, settings.wait, changed, delay, waiting); err != nil {
			return 0, err
		}
	}
}

func waitForInference(ctx context.Context, notify func(error), changed <-chan struct{}, delay time.Duration, blocked *inferenceDelay) error {
	var elapsed <-chan time.Time
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		elapsed = timer.C
	}
	if blocked != nil && notify != nil {
		notify(blocked)
		defer notify(nil)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-elapsed:
		return nil
	case <-changed:
		return nil
	}
}

func (l *InferenceLimits) finish(background bool, domain inferenceDomain, epoch uint64, ctx context.Context, err error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.domains[domain]
	if background {
		state.active--
	}
	defer func() {
		close(state.changed)
		state.changed = make(chan struct{})
	}()

	var delay *inferenceDelay
	if !errors.As(err, &delay) {
		if background && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			delay = &inferenceDelay{cause: err}
		} else {
			if background && err == nil && epoch == state.epoch && !time.Now().Before(state.until) {
				state.recover(l.capacity)
			}
			return err
		}
	}
	if delay.hard {
		if !delay.dailyQuota {
			result := *delay
			if result.at.IsZero() {
				result.at = time.Now().Add(30 * time.Second)
			}
			if result.at.After(state.hardUntil) {
				state.hardUntil = result.at
			}
			return &result
		}
		if delay.dailyQuota && domain.account != "" && delay.at.After(l.quota[domain.account]) {
			l.quota[domain.account] = delay.at
			for other, peer := range l.domains {
				if other != domain && other.account == domain.account {
					close(peer.changed)
					peer.changed = make(chan struct{})
				}
			}
		}
		return err
	}
	return state.throttle(epoch, delay, time.Now())
}

func (s *inferenceState) recover(capacity int) {
	if s.limit == capacity {
		s.backoff = 0
		return
	}
	s.successes++
	if s.successes >= s.limit {
		s.limit++
		s.successes = 0
	}
}

func (s *inferenceState) throttle(epoch uint64, delay *inferenceDelay, now time.Time) error {
	if epoch == s.epoch {
		s.epoch++
		s.limit = 1
		s.successes = 0
		s.rateLimited = delay.rateLimit
		s.backoff = min(max(time.Second, 2*s.backoff), 30*time.Second)
		if delay.at.IsZero() {
			s.until = now.Add(s.backoff + rand.N(s.backoff/4))
		}
	}
	if epoch+1 == s.epoch {
		s.rateLimited = s.rateLimited || delay.rateLimit
		if delay.at.After(s.until) {
			s.until = delay.at
		}
	}
	result := *delay
	result.at = s.until
	return &result
}

func copyInferenceRequest(req *http.Request) *http.Request {
	retry := req.Clone(req.Context())
	// Inference requests are constructed from bytes.Reader, whose GetBody
	// always returns a fresh reader and a nil error.
	retry.Body, _ = req.GetBody()
	return retry
}
