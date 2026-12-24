package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const testDate = "2026-01-01"

func (o *mcpOwner) rest(method, path, token string, body any) *httptest.ResponseRecorder {
	o.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(o.t, err)
	if o.a.bus == nil {
		o.a.bus = eventbus.New() // mountRoutes subscribes to it
	}
	router := chi.NewMux()
	o.a.mountRoutes(router, errchain.New(mid.Errors(log.Logger)), o.a.repos)
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func (o *mcpOwner) valueReport() repo.ValueReport {
	o.t.Helper()
	rec := o.rest(http.MethodGet, "/value", o.token, nil)
	require.Equal(o.t, http.StatusOK, rec.Code, rec.Body.String())
	var out repo.ValueReport
	require.NoError(o.t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return out
}

func TestValueReportAPI(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	o.item("Drill", o.location("Garage", uuid.Nil))

	other, err := o.a.repos.Groups.GroupCreate(ctx, "other", uuid.Nil)
	require.NoError(t, err)
	require.NoError(t, o.a.repos.Value.ImportSnapshot(ctx, other.ID, repo.ValueSnapshot{Date: testDate, Total: 9}))

	got := o.valueReport()
	require.Len(t, got.Items, 1)
	assert.Equal(t, "Drill", got.Items[0].Name)
	assert.Empty(t, got.History, "another collection's history must not show")

	assert.Equal(t, http.StatusUnauthorized, o.rest(http.MethodGet, "/value", "", nil).Code)
}

func TestValueHistoryImportAPI(t *testing.T) {
	o := newMCPOwner(t)
	post := func(body map[string]any) int {
		return o.rest(http.MethodPost, "/value/history", o.token, body).Code
	}
	point := func(date string, total float64) map[string]any {
		return map[string]any{"date": date, "total": total, "itemCount": 1}
	}

	for name, bad := range map[string]map[string]any{
		"date format":    point("01/02/2026", 1),
		"impossible day": point("2026-02-30", 1),
		"no date":        point("", 1),
		"negative total": point(testDate, -1),
		"no total":       {"date": testDate, "itemCount": 1},
		"null total":     {"date": testDate, "total": nil, "itemCount": 1},
		"no item count":  {"date": testDate, "total": 1},
		"future date":    point(time.Now().AddDate(0, 0, 3).Format(time.DateOnly), 1),
	} {
		code := post(bad)
		assert.True(t, code >= 400 && code < 500, "%s: got %d", name, code)
	}

	require.Equal(t, http.StatusNoContent, post(point(testDate, 1)))
	require.Equal(t, http.StatusNoContent, post(point(testDate, 2)))

	history := o.valueReport().History
	require.Len(t, history, 1)
	assert.InDelta(t, 2, history[0].Total, 0.001)
}

func TestValueHistoryDeleteAPI(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	other, err := o.a.repos.Groups.GroupCreate(ctx, "other", uuid.Nil)
	require.NoError(t, err)
	for _, date := range []string{testDate, "2026-02-01"} {
		require.NoError(t, o.a.repos.Value.ImportSnapshot(ctx, other.ID, repo.ValueSnapshot{Date: date, Total: 9}))
	}
	require.Equal(t, http.StatusNoContent, o.rest(http.MethodPost, "/value/history", o.token,
		map[string]any{"date": testDate, "total": 0, "itemCount": 0}).Code, "explicit zeros are values")
	remove := func(date, token string) int {
		return o.rest(http.MethodDelete, "/value/history/"+date, token, nil).Code
	}

	assert.Equal(t, http.StatusUnauthorized, remove(testDate, ""))
	assert.Equal(t, http.StatusNotFound, remove("2026-02-01", o.token), "another collection's point")
	require.Len(t, o.valueReport().History, 1)
	require.Equal(t, http.StatusNoContent, remove(testDate, o.token))
	assert.Empty(t, o.valueReport().History)

	theirs, err := o.a.repos.Value.Report(ctx, other.ID)
	require.NoError(t, err)
	assert.Len(t, theirs.History, 2)
}

func TestValueSnapshotsTask(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	o.item("Drill", o.location("Garage", uuid.Nil))
	id := o.valueReport().Items[0].ID
	o.ok("items_update", map[string]any{"id": id, testKeyEMV: 40})

	empty, err := o.a.repos.Groups.GroupCreate(ctx, "empty", uuid.Nil)
	require.NoError(t, err)

	recordValueSnapshots(ctx, o.a, time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC))

	history := o.valueReport().History
	require.Len(t, history, 1)
	assert.Equal(t, "2026-03-04", history[0].Date)
	assert.InDelta(t, 40, history[0].Total, 0.001)

	none, err := o.a.repos.Value.Report(ctx, empty.ID)
	require.NoError(t, err)
	assert.Empty(t, none.History)
}
