package v1

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const fixtureMatrixRunout = "Matrix / Runout"

func TestMergeTemplateAndImportedFields(t *testing.T) {
	const countryField = "Country"
	templateFields := []repo.EntityFieldData{
		{Type: "text", Name: "Template Field", TextValue: "Template Value"},
		{Type: "text", Name: countryField, TextValue: "Template Country"},
		{Type: "text", Name: countryField, TextValue: "Another Template Country"},
		{Type: "boolean", Name: countryField, BooleanValue: true},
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
		{Type: "boolean", Name: countryField, BooleanValue: true},
		{Type: "text", Name: "Discogs Release ID", TextValue: "28577464"},
		{Type: "text", Name: countryField, TextValue: "Europe"},
		{Type: "text", Name: countryField, TextValue: "France"},
		{Type: "text", Name: fixtureMatrixRunout, TextValue: "Side A"},
		{Type: "text", Name: fixtureMatrixRunout, TextValue: "Side B"},
	}, fields)
	assert.Equal(t, "Template Country", templateFields[1].TextValue, "merge must not mutate the template slice")
}

func TestMergeTemplateAndImportedFieldsReplacesBoxCodeOfAnyType(t *testing.T) {
	templateFields := []repo.EntityFieldData{
		{Type: "number", Name: "Box Code", NumberValue: 42},
		{Type: "number", Name: "Box Code Raw Value", NumberValue: 7},
	}
	importedFields := []repo.EntityFieldData{
		{Type: "text", Name: "Box Code", TextValue: "B2"},
		{Type: "text", Name: "Box Code Raw Value"},
	}

	assert.Equal(t, importedFields, mergeTemplateAndImportedFields(templateFields, importedFields))
}

func TestEntityRequestsRejectInvalidCustomFields(t *testing.T) {
	const id = "b08d1ef2-ed9d-4c33-9ef7-64b7e7fc046a"
	controller := &V1Controller{}
	for _, route := range []struct {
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
		t.Run(route.name, func(t *testing.T) {
			router := chi.NewRouter()
			router.Method(route.method, route.pattern, mid.Errors(zerolog.Nop())(route.handler))
			for _, test := range []struct {
				name  string
				field repo.EntityFieldData
				key   string
			}{
				{"unknown type", repo.EntityFieldData{Type: "unknown", Name: "Identifier"}, "Type"},
				{"empty name", repo.EntityFieldData{Type: "text"}, "Name"},
				{"name over by one byte", repo.EntityFieldData{Type: "text", Name: strings.Repeat("é", 128)}, "Name"},
				{"text over by one byte", repo.EntityFieldData{Type: "text", Name: "Identifier", TextValue: strings.Repeat("é", 250) + "a"}, "TextValue"},
			} {
				t.Run(test.name, func(t *testing.T) {
					body, err := json.Marshal(map[string]any{
						"name": "Record", "parentId": id, "fields": []repo.EntityFieldData{test.field},
					})
					require.NoError(t, err)
					request := httptest.NewRequest(route.method, route.path, bytes.NewReader(body))
					request.Header.Set("Content-Type", "application/json")
					response := httptest.NewRecorder()
					router.ServeHTTP(response, request)

					assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
					var result mid.ErrorResponse
					require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
					assert.Contains(t, result.Fields[test.key], "Fields[0]."+test.key)
				})
			}
		})
	}
}

func TestEntityCustomFieldByteLimits(t *testing.T) {
	nameAtLimit := "A" + strings.Repeat("é", 127)
	valueAtLimit := strings.Repeat("é", 250)
	body := repo.EntityCreate{Name: "Record", Fields: []repo.EntityFieldData{
		{Type: "text", Name: nameAtLimit, TextValue: valueAtLimit},
		{Type: "text", Name: "Empty value"},
	}}
	require.NoError(t, validate.Check(body))
	body.Fields[0].Name = "AA" + strings.Repeat("é", 127)
	body.Fields[0].TextValue += "a"
	var fields validate.FieldErrors
	require.ErrorAs(t, validate.Check(body), &fields)
	assert.Len(t, fields, 2)
}
