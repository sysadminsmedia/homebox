package embed

import (
	"context"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestInferenceRetryAfter(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		header string
		want   time.Time
	}{
		{"2", now.Add(2 * time.Second)},
		{now.Add(time.Minute).Format(http.TimeFormat), now.Add(time.Minute)},
		{"0", time.Time{}},
		{"invalid", time.Time{}},
		{now.Add(-time.Second).Format(http.TimeFormat), time.Time{}},
		{"999999999999999999999999999", now.Add(24 * time.Hour)},
		{now.Add(48 * time.Hour).Format(http.TimeFormat), now.Add(24 * time.Hour)},
	} {
		require.Equal(t, test.want, retryAfter(test.header, now), test.header)
	}
}

func TestInference429EpochAndRecovery(t *testing.T) {
	now := time.Now()
	state := inferenceState{limit: 4}
	first := state.throttle(0, &inferenceDelay{cause: ErrImageProvider, rateLimit: true}, now)
	require.True(t, IsRateLimited(first))
	require.Equal(t, 1, state.limit)
	require.Equal(t, time.Second, state.backoff)
	later := state.throttle(0, &inferenceDelay{cause: ErrImageProvider, at: now.Add(5 * time.Second), rateLimit: true}, now)
	require.Equal(t, now.Add(5*time.Second), RetryAt(later))
	require.Equal(t, time.Second, state.backoff, "overlapping 429s share a backoff epoch")

	limits := NewInferenceLimits(4)
	domain := inferenceKey("http://localhost/image", "", "fixture")
	state.until = now.Add(-time.Second)
	state.changed = make(chan struct{})
	limits.domains[domain] = &state
	ctx := limits.Context(t.Context(), true)
	_, err := limits.admit(ctx, inferenceFrom(ctx), domain, ErrImageProvider)
	require.NoError(t, err)
	require.Equal(t, 1, state.active)
	require.NoError(t, limits.finish(false, domain, 0, ctx, nil))
	require.Equal(t, 1, state.limit, "the probe retains the single slot")

	// A canceled probe releases admission without increasing parallelism.
	_ = limits.finish(true, domain, 1, ctx, context.Canceled)
	epoch, err := limits.admit(ctx, inferenceFrom(ctx), domain, ErrImageProvider)
	require.NoError(t, err)
	require.Equal(t, 1, state.limit)
	require.NoError(t, limits.finish(true, domain, epoch, ctx, nil))
	require.Equal(t, 2, state.limit)
}

func TestInferenceForegroundAndModelIsolation(t *testing.T) {
	limits := NewInferenceLimits(4)
	foreground := limits.Context(t.Context(), false)
	const endpoint = "https://example.invalid/embed"
	_, err := runInference(foreground, endpoint, "", "text", ErrImageProvider, func() (int, error) {
		return 0, &inferenceDelay{cause: errors.New("429"), rateLimit: true, at: time.Now().Add(2 * time.Minute)}
	})
	require.True(t, IsRateLimited(err))

	background := limits.Context(t.Context(), true)
	success := func() (int, error) { return 1, nil }
	_, err = runInference(background, endpoint, "", "text", ErrImageProvider, func() (int, error) {
		t.Error("submitted a request while rate limited")
		return 0, nil
	})
	require.ErrorIs(t, err, ErrImageProvider)
	require.True(t, InferenceSuppressed(err))
	require.False(t, RetryAt(err).IsZero())

	got, err := runInference(foreground, endpoint, "", "text", ErrImageProvider, success)
	require.NoError(t, err)
	require.Equal(t, 1, got, "foreground keeps its ordinary single attempt")
	got, err = runInference(background, endpoint, "", "photo", ErrImageProvider, success)
	require.NoError(t, err)
	require.Equal(t, 1, got, "another model remains available")
}

func TestWorkersAIShortRateLimitRetriesWithinBackgroundPass(t *testing.T) {
	cfg := config.EmbeddingConf{WorkersAIAccountID: "0123456789abcdef0123456789abcdef", WorkersAIAPIKey: "test-token"}
	client, err := NewWorkersAIClient(cfg, config.WorkersAIImageModel, time.Second)
	require.NoError(t, err)
	var calls atomic.Int32
	client.client.Transport = geminiRoundTrip(func(*http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if calls.Add(1) == 1 {
			rec.Header().Set("Retry-After", "1")
			rec.WriteHeader(http.StatusTooManyRequests)
			_, _ = rec.WriteString(`{"success":false,"errors":[{"code":3040}]}`)
		} else {
			_, _ = rec.WriteString(`{"success":true,"result":{"ok":true}}`)
		}
		return rec.Result(), nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ctx = NewInferenceLimits(4).Context(ctx, true)
	var result map[string]bool
	require.NoError(t, client.Call(ctx, struct{}{}, &result))
	require.True(t, result["ok"])
	require.EqualValues(t, 2, calls.Load())
}

func TestWorkersAITextQuotaSharesAccount(t *testing.T) {
	cfg := config.EmbeddingConf{Provider: ProviderCloudflare, AccountID: "0123456789abcdef0123456789abcdef", APIKey: "text-token", WorkersAIAccountID: "0123456789abcdef0123456789abcdef", WorkersAIAPIKey: "image-token"}
	provider, err := NewProvider(cfg)
	require.NoError(t, err)
	provider.(*openAICompatProvider).indexClient.Transport = geminiRoundTrip(func(*http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusTooManyRequests)
		_, _ = rec.WriteString(`{"success":false,"errors":[{"code":3036}]}`)
		return rec.Result(), nil
	})
	imageClient, err := NewWorkersAIClient(cfg, config.WorkersAIImageModel, time.Second)
	require.NoError(t, err)
	imageClient.client.Transport = geminiRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("a request was sent after its account reached daily quota")
		return nil, errors.New("unexpected request")
	})
	ctx := NewInferenceLimits(4).Context(t.Context(), true)
	_, err = provider.EmbedDocuments(ctx, []string{"a document"})
	require.True(t, IsRateLimited(err))
	require.Equal(t, time.Now().UTC().Truncate(24*time.Hour).Add(24*time.Hour), RetryAt(err))
	var result any
	require.ErrorIs(t, imageClient.Call(ctx, struct{}{}, &result), errWorkersAICooldown)
}

func TestCustomGroundingOnlyLeavesRateLimitedPhotosPending(t *testing.T) {
	limited := &inferenceDelay{cause: errors.New("429"), rateLimit: true}
	for _, test := range []struct {
		name    string
		err     error
		pending bool
	}{
		{"rate limit", limited, true},
		{"attempt timeout", &inferenceDelay{cause: context.DeadlineExceeded}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := GroundedRegionImages(t.Context(), fixtureImage(t, color.White), 1, failedRegionDetector{test.err})
			if test.pending {
				require.ErrorIs(t, err, test.err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

type failedRegionDetector struct{ err error }

func (p failedRegionDetector) Regions(context.Context, []byte) ([]Region, error) {
	return nil, p.err
}
