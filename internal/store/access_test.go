package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeysAndTags(t *testing.T) {
	s := open(t)
	defer s.Close()
	key, err := s.CreateKey(ctx, "web")
	require.NoError(t, err)
	ok, err := s.ValidKey(ctx, key)
	require.NoError(t, err)
	assert.True(t, ok)
	_, err = s.RevokeKeys(ctx, "web")
	require.NoError(t, err)
	ok, err = s.ValidKey(ctx, key)
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, s.ReplaceTags(ctx, map[string]string{"x": "Binance"}))
	tags, err := s.Tags(ctx, []string{"x", "y"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"x": "Binance"}, tags)
}
