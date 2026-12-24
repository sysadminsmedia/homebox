package apps

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRegistryAndCSPMeta(t *testing.T) {
	reg := Registry()
	require.NotEmpty(t, reg)

	seen := map[string]bool{}
	for _, r := range reg {
		require.NotEmpty(t, r.URI)
		require.False(t, seen[r.URI], "duplicate URI %s", r.URI)
		seen[r.URI] = true
		require.NotEmpty(t, r.Name)
		require.NotEmpty(t, r.File)
		require.Contains(t, r.URI, "ui://homebox/")

		meta := DefaultCSPMeta(r.PrefersBorder)
		ui, ok := meta["ui"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, r.PrefersBorder, ui["prefersBorder"])
		csp, ok := ui["csp"].(map[string]any)
		require.True(t, ok)
		require.Empty(t, csp["connectDomains"])
		require.Empty(t, csp["resourceDomains"])
		require.Empty(t, csp["frameDomains"])
	}
}

func TestReadHTMLRejectsPathTraversal(t *testing.T) {
	_, err := ReadHTML("../apps.go")
	require.Error(t, err)
	_, err = ReadHTML("sub/index.html")
	require.Error(t, err)
	_, err = ReadHTML(".")
	require.Error(t, err)
}
