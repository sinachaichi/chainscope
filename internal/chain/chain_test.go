package chain

import (
	"testing"
	"time"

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

func TestCohortMove(t *testing.T) {
	var c Cohorts
	c.Move(0, 15e8)
	assert.Equal(t, [CountCohorts]int64{1, 1, 1, 1, 1, 0, 0, 0}, c.Counts)
	assert.Equal(t, Sats(15e8), c.Supply[5])

	c.Move(15e8, 5e6)
	assert.Equal(t, [CountCohorts]int64{1, 1, 0, 0, 0, 0, 0, 0}, c.Counts)
	assert.Zero(t, c.Supply[5])
	assert.Equal(t, Sats(5e6), c.Supply[2])

	c.Move(5e6, 0)
	assert.Equal(t, Cohorts{}, c)
}

func TestCohortEdges(t *testing.T) {
	assert.Equal(t, 0, supplyBand(99999))
	assert.Equal(t, 1, supplyBand(100000))
	assert.Equal(t, 9, supplyBand(1e13))
}

func TestProcess(t *testing.T) {
	now := time.Date(2020, 5, 12, 0, 0, 0, 0, time.UTC)
	prev := Block{Height: 630000, Time: now.Add(-10 * time.Minute), RealizedCap: dec("1000000")}
	prev.Cohorts.Move(0, 20e8)

	raw := RawBlock{Height: 630001, Time: now, Price: dec("10000"), Txs: []Tx{
		{Coinbase: true, Outputs: []Output{{"miner", 626e6}, {"", 0}}},
		{Fees: 1e6, Inputs: []Input{{Output{"alice", 20e8}, now.AddDate(0, 0, -10), dec("8000")}},
			Outputs: []Output{{"bob", 12e8}, {"alice", 799e6}}},
	}}
	deltas := raw.Deltas()
	for i := range deltas {
		if deltas[i].Address == "alice" {
			deltas[i].Before = 20e8
		} else {
			deltas[i].New = true
		}
	}
	b := Process(prev, raw, deltas)

	assert.Equal(t, int64(600), b.Interval)
	assert.Equal(t, 2, b.TxCount)
	assert.Equal(t, Sats(626e6), b.Reward)
	assert.Equal(t, Sats(625e6), b.Issued)
	assert.Equal(t, []string{"alice"}, b.Senders)
	assert.Equal(t, []string{"alice", "bob", "miner"}, b.Receivers)
	assert.Equal(t, 3, b.ActiveCount)
	assert.Equal(t, 2, b.NewAddresses)
	assert.Equal(t, 1, b.LargeTxCount)
	// 26.25 BTC created at 10000, 20 BTC removed at 8000.
	eq(t, "1102500", b.RealizedCap)
	eq(t, "62500", b.ThermoCap)
	eq(t, "40000", b.RealizedProfit)
	eq(t, "0", b.RealizedLoss)
	eq(t, "200", b.CoinDays)
	assert.Equal(t, int64(3), b.Cohorts.Counts[0])
	assert.Equal(t, int64(1), b.Cohorts.Counts[4])
}
