package metric

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/chain"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func value(t *testing.T, name string, w Window) string {
	t.Helper()
	m, ok := Find(name)
	require.True(t, ok, name)
	v, ok := m.Value(w)
	if !ok {
		return "none"
	}
	return v.String()
}

func sample() []chain.Block {
	return []chain.Block{
		{Price: dec("100"), Interval: 600, TxCount: 10, TxVolume: 4e8, Fees: 1e7, Reward: 635e6, Issued: 625e6,
			Supply: 100e8, RealizedCap: dec("5000"), Difficulty: dec("1"),
			Senders: []string{"a", "b"}, Receivers: []string{"c"}, SenderCount: 2, ReceiverCount: 1, ActiveCount: 3},
		{Price: dec("200"), Interval: 1200, TxCount: 30, TxVolume: 6e8, Fees: 3e7, Reward: 655e6, Issued: 625e6,
			Supply: 100e8, RealizedCap: dec("8000"), Difficulty: dec("1"),
			Senders: []string{"c"}, Receivers: []string{"a"}, SenderCount: 1, ReceiverCount: 1, ActiveCount: 2},
	}
}

func TestHourWindow(t *testing.T) {
	w := NewWindow(time.Hour, chain.Block{}, sample())
	for name, want := range map[string]string{
		"price": "200", "price_avg": "150", "market_cap": "20000", "mvrv": "2.5",
		"nvt": "12.5", "tx_count": "40", "tx_value_sum": "10", "tx_value_avg": "0.25",
		"fees_sum": "0.4", "fee_per_tx": "0.01", "miner_revenue": "12.9", "block_reward": "6.55",
		"interval_avg": "900", "nupl": "0.6", "minded_coin_count": "100",
		"vin_address_count": "3", "vout_address_count": "2", "active_address_count": "3",
		"active_address_count_avg": "2.5", "sopr": "none", Puell: "none",
	} {
		assert.Equal(t, want, value(t, name, w), name)
	}
}

func TestEmptyWindowKeepsState(t *testing.T) {
	w := NewWindow(time.Hour, sample()[1], nil)
	assert.Equal(t, "200", value(t, "price", w))
	assert.Equal(t, "0", value(t, "tx_count", w))
	assert.Equal(t, "none", value(t, "price_avg", w))
}

func TestSingleBlockUsesCounts(t *testing.T) {
	b := sample()[0]
	b.Senders, b.Receivers = nil, nil
	w := NewWindow(0, chain.Block{}, []chain.Block{b})
	assert.Equal(t, "3", value(t, "active_address_count", w))
	assert.Equal(t, "7158278.8266666666666667", value(t, "hash_rate", w))
}

func TestStockToFlow(t *testing.T) {
	w := Window{Length: 24 * time.Hour, Issued: 1e8, Last: chain.Block{Supply: 730e8}}
	assert.Equal(t, "2", value(t, "stock_to_flow", w))
}

func TestCatalogNamesAreUnique(t *testing.T) {
	assert.Len(t, byName, len(catalog))
	for _, m := range All() {
		assert.NotEmpty(t, m.Unit, m.Name)
		assert.NotEmpty(t, m.Description, m.Name)
	}
}

func TestFrame(t *testing.T) {
	f, err := ParseFrame("")
	require.NoError(t, err)
	assert.Equal(t, FrameDay, f)
	_, err = ParseFrame("week")
	assert.Error(t, err)
	at := time.Date(2021, 10, 18, 13, 5, 0, 0, time.UTC)
	assert.Equal(t, 12, FrameFourHour.Start(at).Hour())
	assert.Equal(t, 0, FrameDay.Start(at).Hour())
}
