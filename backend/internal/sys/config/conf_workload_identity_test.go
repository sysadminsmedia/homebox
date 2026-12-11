package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkloadIdentityConfValidate(t *testing.T) {
	valid := []string{
		"https://token.actions.githubusercontent.com",
		"https://gitlab.com",
		"http://127.0.0.1:8080",
		"http://10.0.0.5/realms/homelab",
	}
	for _, issuer := range valid {
		c := WorkloadIdentityConf{AllowedIssuers: []string{issuer}, TokenTTL: time.Hour}
		require.NoError(t, c.Validate(), issuer)
		assert.True(t, c.Enabled())
		assert.True(t, c.IsAllowedIssuer(issuer))
	}

	invalid := []string{
		"http://token.actions.githubusercontent.com",
		"http://8.8.8.8",
		"ftp://example.com",
		"token.actions.githubusercontent.com",
		"https://example.com/?x=1",
		"https://example.com/#frag",
	}
	for _, issuer := range invalid {
		c := WorkloadIdentityConf{AllowedIssuers: []string{issuer}, TokenTTL: time.Hour}
		require.Error(t, c.Validate(), issuer)
	}

	t.Run("BlankEntriesIgnored", func(t *testing.T) {
		c := WorkloadIdentityConf{AllowedIssuers: []string{" ", ""}, TokenTTL: time.Hour}
		require.NoError(t, c.Validate())
		assert.False(t, c.Enabled())
	})

	t.Run("IssuersComparedExactly", func(t *testing.T) {
		c := WorkloadIdentityConf{AllowedIssuers: []string{"https://gitlab.com"}, TokenTTL: time.Hour}
		require.NoError(t, c.Validate())
		assert.False(t, c.IsAllowedIssuer("https://gitlab.com/"))
	})

	t.Run("TTLMustBePositive", func(t *testing.T) {
		c := WorkloadIdentityConf{TokenTTL: 0}
		require.Error(t, c.Validate())
	})
}
