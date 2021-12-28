package metric

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseAsset(t *testing.T) {
	a, err := ParseAsset("")
	assert.NoError(t, err)
	assert.Equal(t, Bitcoin, a)
	_, err = ParseAsset("doge")
	assert.Error(t, err)
}

func TestCanonicalAddress(t *testing.T) {
	assert.Equal(t, "0xabc", CanonicalAddress("0xAbC"))
	assert.Equal(t, "1AbC", CanonicalAddress("1AbC"))
}
