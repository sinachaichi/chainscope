package chain

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func eq(t *testing.T, want string, got decimal.Decimal) {
	t.Helper()
	assert.True(t, dec(want).Equal(got), "want %s, got %s", want, got)
}

func TestSubsidyAndSupply(t *testing.T) {
	cases := []struct {
		height  int
		subsidy Sats
		supply  string
	}{
		{0, 50e8, "50"},
		{209999, 50e8, "10500000"},
		{210000, 25e8, "10500025"},
		{419999, 25e8, "15750000"},
		{630000, 625e6, "18375006.25"},
	}
	for _, c := range cases {
		assert.Equal(t, c.subsidy, Subsidy(c.height))
		eq(t, c.supply, Supply(c.height).BTC())
	}
	assert.Zero(t, Subsidy(210000*64))
	assert.True(t, Supply(10000000) < 21000000*satsPerBTC)
}
