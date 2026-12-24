package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestCoverageAPI(t *testing.T) {
	o := newMCPOwner(t)
	o.item("Drill", o.location("Garage", uuid.Nil))

	rec := o.rest(http.MethodGet, "/coverage", o.token, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out repo.CoverageReport
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	require.Len(t, out.Items, 1)
	assert.Equal(t, "Drill", out.Items[0].Name)

	assert.Equal(t, http.StatusUnauthorized, o.rest(http.MethodGet, "/coverage", "", nil).Code)
}
