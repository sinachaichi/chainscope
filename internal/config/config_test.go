package config

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func set(t *testing.T, kv map[string]string) func() {
	t.Helper()
	for k, v := range kv {
		require.NoError(t, os.Setenv(k, v))
	}
	return func() {
		for k := range kv {
			_ = os.Unsetenv(k)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	defer set(t, map[string]string{"DATABASE_URL": "postgres://x"})()
	c, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":7070", c.HTTPAddr)
	assert.Equal(t, 10*time.Second, c.PollInterval)
	assert.True(t, c.EthTrace)
	assert.Empty(t, c.EthBlockbookURL)
	assert.Equal(t, []string{"*"}, c.AllowedOrigins)
}

func TestLoadReportsEveryError(t *testing.T) {
	defer set(t, map[string]string{"DATABASE_URL": "", "POLL_INTERVAL": "soon", "CONFIRMATIONS": "x", "ETH_TRACE": "maybe"})()
	_, err := Load()
	require.Error(t, err)
	for _, key := range []string{"DATABASE_URL", "POLL_INTERVAL", "CONFIRMATIONS", "ETH_TRACE"} {
		assert.Contains(t, err.Error(), key)
	}
}
