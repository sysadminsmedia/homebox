package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPasskeysConfig_EnvParsing(t *testing.T) {
	t.Run("defaults enabled and unconfigured", func(t *testing.T) {
		cfg, err := New("test", "test")
		require.NoError(t, err)
		assert.True(t, cfg.Auth.Passkeys.Enabled)
		assert.Equal(t, "Homebox", cfg.Auth.Passkeys.RPDisplayName)

		_, _, _, ok := cfg.Auth.Passkeys.ResolveRP(cfg.Options)
		assert.False(t, ok)
	})

	t.Run("RP_ID env var alone derives https origin", func(t *testing.T) {
		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ID", "home.example.com")
		cfg, err := New("test", "test")
		require.NoError(t, err)

		id, display, origins, ok := cfg.Auth.Passkeys.ResolveRP(cfg.Options)
		assert.True(t, ok)
		assert.Equal(t, "home.example.com", id)
		assert.Equal(t, "Homebox", display)
		assert.Equal(t, []string{"https://home.example.com"}, origins)
	})

	t.Run("hostname alone derives id and origin", func(t *testing.T) {
		t.Setenv("HBOX_OPTIONS_HOSTNAME", "https://inv.example.com/")
		cfg, err := New("test", "test")
		require.NoError(t, err)

		id, _, origins, ok := cfg.Auth.Passkeys.ResolveRP(cfg.Options)
		assert.True(t, ok)
		assert.Equal(t, "inv.example.com", id)
		assert.Equal(t, []string{"https://inv.example.com"}, origins)
	})

	t.Run("scheme-less hostname defaults to https", func(t *testing.T) {
		t.Setenv("HBOX_OPTIONS_HOSTNAME", "inv.example.com")
		cfg, err := New("test", "test")
		require.NoError(t, err)

		id, _, origins, ok := cfg.Auth.Passkeys.ResolveRP(cfg.Options)
		assert.True(t, ok)
		assert.Equal(t, "inv.example.com", id)
		assert.Equal(t, []string{"https://inv.example.com"}, origins)
	})

	t.Run("explicit localhost http origins allowed", func(t *testing.T) {
		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ID", "localhost")
		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ORIGINS", "http://localhost:7745")
		cfg, err := New("test", "test")
		require.NoError(t, err)

		id, _, origins, ok := cfg.Auth.Passkeys.ResolveRP(cfg.Options)
		assert.True(t, ok)
		assert.Equal(t, "localhost", id)
		assert.Equal(t, []string{"http://localhost:7745"}, origins)
	})

	t.Run("kill switch disables passkeys", func(t *testing.T) {
		t.Setenv("HBOX_AUTH_PASSKEYS_ENABLED", "false")
		cfg, err := New("test", "test")
		require.NoError(t, err)
		assert.False(t, cfg.Auth.Passkeys.Enabled)
	})

	t.Run("rejects insecure non-localhost explicit origin", func(t *testing.T) {
		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ID", "home.example.com")
		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ORIGINS", "http://home.example.com")
		_, err := New("test", "test")
		require.Error(t, err)
	})

	t.Run("rejects RP_ID with scheme or port", func(t *testing.T) {
		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ID", "https://home.example.com")
		_, err := New("test", "test")
		require.Error(t, err)

		t.Setenv("HBOX_AUTH_PASSKEYS_RP_ID", "home.example.com:7745")
		_, err = New("test", "test")
		require.Error(t, err)
	})

	t.Run("hostname with insecure http non-localhost resolves false", func(t *testing.T) {
		t.Setenv("HBOX_OPTIONS_HOSTNAME", "http://home.example.com")
		cfg, err := New("test", "test")
		require.NoError(t, err)
		_, _, _, ok := cfg.Auth.Passkeys.ResolveRP(cfg.Options)
		assert.False(t, ok)
	})
}
