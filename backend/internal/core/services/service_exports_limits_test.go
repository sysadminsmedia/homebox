package services

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func importLimitTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for name, contents := range entries {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = io.WriteString(w, contents)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return out.Bytes()
}

func importLimitTestReader(t *testing.T, entries map[string]string) (*zip.Reader, []byte) {
	t.Helper()
	raw := importLimitTestZip(t, entries)
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	return zr, raw
}

func TestImportEntryLimitPrecedesZipReader(t *testing.T) {
	raw := importLimitTestZip(t, map[string]string{
		"manifest.json": `{}`,
		"entities.json": `[]`,
	})

	require.NoError(t, enforceZipEntryLimit(bytes.NewReader(raw), int64(len(raw)), 2))
	err := enforceZipEntryLimit(bytes.NewReader(raw), int64(len(raw)), 1)
	require.ErrorContains(t, err, "zip declares 2 entries, exceeds limit 1")
}

func TestImportDeclaredExpansionHasAbsoluteLimit(t *testing.T) {
	zr := &zip.Reader{File: []*zip.File{
		{FileHeader: zip.FileHeader{Name: "first", UncompressedSize64: maxImportEntryBytes}},
		{FileHeader: zip.FileHeader{Name: "second", UncompressedSize64: maxImportEntryBytes}},
		{FileHeader: zip.FileHeader{Name: "third", UncompressedSize64: 1}},
	}}

	err := enforceZipUncompressedLimit(zr, 1<<30)
	require.ErrorContains(t, err, "cumulative uncompressed size exceeds limit")
}

func TestImportTableStreamsScalarRows(t *testing.T) {
	zr, _ := importLimitTestReader(t, map[string]string{
		"entities.json": `[{"id":"old-id","name":"Desk","active":true,"metadata":"{\"nested\":\"text\"}"}]`,
	})
	budget := newImportReadBudget(maxImportUncompressedBytes)
	var rows []map[string]any

	count, err := forEachTableJSON(zr, budget, "entities.json", func(row map[string]any) error {
		rows = append(rows, row)
		return nil
	})

	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.Len(t, rows, 1)
	assert.Equal(t, "Desk", rows[0]["name"])
	metadata, ok := rows[0]["metadata"].(string)
	require.True(t, ok, "metadata should remain a string")
	assert.JSONEq(t, `{"nested":"text"}`, metadata)
}

func TestImportTableRejectsNestedValues(t *testing.T) {
	zr, _ := importLimitTestReader(t, map[string]string{
		"entities.json": `[{"name":{"nested":"value"}}]`,
	})

	_, err := forEachTableJSON(zr, newImportReadBudget(maxImportUncompressedBytes), "entities.json", func(map[string]any) error {
		return nil
	})
	require.ErrorContains(t, err, "contains nested JSON")
}

func TestImportCountsActualDecompressedBytes(t *testing.T) {
	zr, _ := importLimitTestReader(t, map[string]string{
		"entities.json": `[{"name":"Desk"}]`,
	})

	_, err := forEachTableJSON(zr, newImportReadBudget(1), "entities.json", func(map[string]any) error {
		return nil
	})
	require.ErrorContains(t, err, "actual cumulative uncompressed size exceeds limit")
}
