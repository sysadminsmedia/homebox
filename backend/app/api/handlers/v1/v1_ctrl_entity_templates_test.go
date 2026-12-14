package v1

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const fixtureMatrixRunout = "Matrix / Runout"

func TestMergeTemplateAndImportedFields(t *testing.T) {
	const countryField = "Country"
	templateFields := []repo.EntityFieldData{
		{Type: "text", Name: "Template Field", TextValue: "Template Value"},
		{Type: "text", Name: countryField, TextValue: "Template Country"},
	}
	importedFields := []repo.EntityFieldData{
		{Type: "text", Name: "Discogs Release ID", TextValue: "28577464"},
		{Type: "text", Name: countryField, TextValue: "Europe"},
		{Type: "text", Name: countryField, TextValue: "France"},
		{Type: "text", Name: fixtureMatrixRunout, TextValue: "Side A"},
		{Type: "text", Name: fixtureMatrixRunout, TextValue: "Side B"},
	}

	fields := mergeTemplateAndImportedFields(templateFields, importedFields)

	assert.Equal(t, []repo.EntityFieldData{
		{Type: "text", Name: "Template Field", TextValue: "Template Value"},
		{Type: "text", Name: countryField, TextValue: "Europe"},
		{Type: "text", Name: "Discogs Release ID", TextValue: "28577464"},
		{Type: "text", Name: countryField, TextValue: "France"},
		{Type: "text", Name: fixtureMatrixRunout, TextValue: "Side A"},
		{Type: "text", Name: fixtureMatrixRunout, TextValue: "Side B"},
	}, fields)
	assert.Equal(t, "Template Country", templateFields[1].TextValue, "merge must not mutate the template slice")
}

func TestEntityRequestsRejectUnknownCustomFieldType(t *testing.T) {
	const id = "b08d1ef2-ed9d-4c33-9ef7-64b7e7fc046a"
	const body = `{"name":"Record","parentId":"` + id + `","fields":[{"type":"unknown","name":"Identifier"}]}`
	controller := &V1Controller{}
	for _, test := range []struct {
		name    string
		method  string
		pattern string
		path    string
		handler errchain.HandlerFunc
	}{
		{"create", http.MethodPost, "/entities", "/entities", controller.HandleEntitiesCreate()},
		{"update", http.MethodPut, "/entities/{id}", "/entities/" + id, controller.HandleEntityUpdate()},
		{"from template", http.MethodPost, "/templates/{id}/create-item", "/templates/" + id + "/create-item", controller.HandleEntityTemplatesCreateItem()},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := chi.NewRouter()
			router.Method(test.method, test.pattern, mid.Errors(zerolog.Nop())(test.handler))
			request := httptest.NewRequest(test.method, test.path, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
			assert.Contains(t, response.Body.String(), "Fields[0].Type")
		})
	}
}
