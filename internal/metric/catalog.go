package metric

import (
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
)

// Units of the metric values.
const (
	USD     = "USD"
	BTC     = "BTC"
	Count   = "count"
	Ratio   = "ratio"
	Bytes   = "bytes"
	Seconds = "seconds"
)

// Metric is one entry of the catalog.
type Metric struct {
	Name        string `json:"name"`
	Group       string `json:"group"`
	Unit        string `json:"unit"`
	Description string `json:"description"`
	DailyOnly   bool   `json:"dailyOnly,omitempty"`

	value func(Window) (decimal.Decimal, bool)
}

// Value computes the metric. It is false when the window has no answer.
func (m Metric) Value(w Window) (decimal.Decimal, bool) {
	if m.value == nil {
		return decimal.Zero, false
	}
	return m.value(w)
}

// Puell is computed from stored daily values, not from a window.
const (
	Puell       = "puell_multiple"
	IssuanceUSD = "issuance_usd"
)

var (
	catalog = build()
	byName  = index(catalog)
)

// All lists the catalog sorted by name.
func All() []Metric { return append([]Metric(nil), catalog...) }

// Find looks a metric up by name.
func Find(name string) (Metric, bool) {
	m, ok := byName[name]
	return m, ok
}

func index(ms []Metric) map[string]Metric {
	out := make(map[string]Metric, len(ms))
	for _, m := range ms {
		out[m.Name] = m
	}
	return out
}

func build() []Metric {
	const (
		market  = "market"
		mining  = "mining"
		network = "network"
		address = "addresses"
		supply  = "supply"
		profit  = "profitability"
	)
	ms := []Metric{
		{Name: "price", Group: market, Unit: USD, Description: "Closing price",
			value: always(func(w Window) decimal.Decimal { return w.Last.Price })},
		{Name: "price_avg", Group: market, Unit: USD, Description: "Mean price of the blocks",
			value: mean(func(w Window) decimal.Decimal { return w.Price })},
		{Name: "market_cap", Group: market, Unit: USD, Description: "Supply valued at the current price",
			value: always(func(w Window) decimal.Decimal { return w.Last.MarketCap() })},
		{Name: "market_cap_avg", Group: market, Unit: USD, Description: "Mean market cap of the blocks",
			value: mean(func(w Window) decimal.Decimal { return w.MarketCap })},
		{Name: "realized_cap", Group: market, Unit: USD, Description: "Supply valued at the price of its last move",
			value: always(func(w Window) decimal.Decimal { return w.Last.RealizedCap })},
		{Name: "realized_cap_avg", Group: market, Unit: USD, Description: "Mean realized cap of the blocks",
			value: mean(func(w Window) decimal.Decimal { return w.RealizedCap })},
		{Name: "thermo_cap", Group: market, Unit: USD, Description: "All coins valued at the price when mined",
			value: always(func(w Window) decimal.Decimal { return w.Last.ThermoCap })},
		{Name: "mvrv", Group: market, Unit: Ratio, Description: "Market cap over realized cap",
			value: func(w Window) (decimal.Decimal, bool) { return div(w.Last.MarketCap(), w.Last.RealizedCap) }},
		{Name: "nvt", Group: market, Unit: Ratio, Description: "Market cap over transferred USD volume",
			value: func(w Window) (decimal.Decimal, bool) { return div(w.Last.MarketCap(), w.VolumeUSD) }},

		{Name: "difficulty", Group: mining, Unit: Ratio, Description: "Mining difficulty",
			value: always(func(w Window) decimal.Decimal { return w.Last.Difficulty })},
		{Name: "hash_rate", Group: mining, Unit: "H/s", Description: "Estimated hashes per second", value: hashRate},
		{Name: "block_reward", Group: mining, Unit: BTC, Description: "Subsidy and fees of the last block",
			value: always(func(w Window) decimal.Decimal { return w.Last.Reward.BTC() })},
		{Name: "block_reward_sum", Group: mining, Unit: BTC, Description: "Subsidy and fees of all blocks",
			value: always(func(w Window) decimal.Decimal { return w.Reward.BTC() })},
		{Name: "miner_revenue", Group: mining, Unit: BTC, Description: "Total miner income",
			value: always(func(w Window) decimal.Decimal { return w.Reward.BTC() })},
		{Name: "miner_revenue_avg", Group: mining, Unit: BTC, Description: "Mean miner income per block",
			value: mean(func(w Window) decimal.Decimal { return w.Reward.BTC() })},
		{Name: "miner_revenue_usd", Group: mining, Unit: USD, Description: "Total miner income in USD",
			value: always(func(w Window) decimal.Decimal { return w.RewardUSD })},
		{Name: IssuanceUSD, Group: mining, Unit: USD, Description: "Value of the new coins",
			value: always(func(w Window) decimal.Decimal { return w.IssuedUSD })},
		{Name: Puell, Group: mining, Unit: Ratio, DailyOnly: true,
			Description: "Daily issuance in USD over its 365 day mean"},
		{Name: "interval", Group: mining, Unit: Seconds, Description: "Time since the previous block",
			value: always(func(w Window) decimal.Decimal { return num(w.Last.Interval) })},
		{Name: "interval_avg", Group: mining, Unit: Seconds, Description: "Mean time between blocks",
			value: mean(func(w Window) decimal.Decimal { return num(w.Seconds) })},

		{Name: "size", Group: network, Unit: Bytes, Description: "Size of the last block",
			value: always(func(w Window) decimal.Decimal { return num(w.Last.Size) })},
		{Name: "size_sum", Group: network, Unit: Bytes, Description: "Size of all blocks",
			value: always(func(w Window) decimal.Decimal { return num(w.Size) })},
		{Name: "size_avg", Group: network, Unit: Bytes, Description: "Mean block size",
			value: mean(func(w Window) decimal.Decimal { return num(w.Size) })},
		{Name: "tx_count", Group: network, Unit: Count, Description: "Confirmed transactions",
			value: always(func(w Window) decimal.Decimal { return num(w.Txs) })},
		{Name: "tx_rate", Group: network, Unit: "tx/s", Description: "Transactions per second", value: txRate},
		{Name: "tx_value_sum", Group: network, Unit: BTC, Description: "Total output value",
			value: always(func(w Window) decimal.Decimal { return w.Volume.BTC() })},
		{Name: "tx_value_avg", Group: network, Unit: BTC, Description: "Mean output value per transaction",
			value: func(w Window) (decimal.Decimal, bool) { return div(w.Volume.BTC(), num(w.Txs)) }},
		{Name: "large_tx_count", Group: network, Unit: Count, Description: "Transactions of 100,000 USD or more",
			value: always(func(w Window) decimal.Decimal { return num(w.LargeTxs) })},
		{Name: "large_tx_volume", Group: network, Unit: BTC, Description: "Volume of the large transactions",
			value: always(func(w Window) decimal.Decimal { return w.LargeVol.BTC() })},
		{Name: "fees_sum", Group: network, Unit: BTC, Description: "Total fees",
			value: always(func(w Window) decimal.Decimal { return w.Fees.BTC() })},
		{Name: "fees_sum_avg", Group: network, Unit: BTC, Description: "Mean fees per block",
			value: mean(func(w Window) decimal.Decimal { return w.Fees.BTC() })},
		{Name: "fee_per_tx", Group: network, Unit: BTC, Description: "Mean fee per transaction",
			value: func(w Window) (decimal.Decimal, bool) { return div(w.Fees.BTC(), num(w.Txs)) }},
		{Name: "fee_to_reward", Group: network, Unit: Ratio, Description: "Share of fees in miner income",
			value: func(w Window) (decimal.Decimal, bool) { return div(w.Fees.BTC(), w.Reward.BTC()) }},

		{Name: "vin_address_count", Group: address, Unit: Count, Description: "Unique sending addresses",
			value: always(func(w Window) decimal.Decimal { return num(w.Senders) })},
		{Name: "vin_address_count_avg", Group: address, Unit: Count, Description: "Mean sending addresses per block",
			value: mean(func(w Window) decimal.Decimal { return num(w.SenderSum) })},
		{Name: "vout_address_count", Group: address, Unit: Count, Description: "Unique receiving addresses",
			value: always(func(w Window) decimal.Decimal { return num(w.Receivers) })},
		{Name: "vout_address_count_avg", Group: address, Unit: Count, Description: "Mean receiving addresses per block",
			value: mean(func(w Window) decimal.Decimal { return num(w.ReceiverSum) })},
		{Name: "active_address_count", Group: address, Unit: Count, Description: "Unique sending or receiving addresses",
			value: always(func(w Window) decimal.Decimal { return num(w.Active) })},
		{Name: "active_address_count_avg", Group: address, Unit: Count, Description: "Mean active addresses per block",
			value: mean(func(w Window) decimal.Decimal { return num(w.ActiveSum) })},
		{Name: "new_address_count", Group: address, Unit: Count, Description: "Addresses seen for the first time",
			value: always(func(w Window) decimal.Decimal { return num(w.NewAddrs) })},
		{Name: "balance_avg", Group: address, Unit: BTC, Description: "Supply per address with a balance",
			value: func(w Window) (decimal.Decimal, bool) {
				return div(w.Last.Supply.BTC(), num(w.Last.Cohorts.Counts[0]))
			}},

		{Name: "minded_coin_count", Group: supply, Unit: BTC, Description: "Total mined coins",
			value: always(func(w Window) decimal.Decimal { return w.Last.Supply.BTC() })},
		{Name: "new_supply", Group: supply, Unit: BTC, Description: "Newly mined coins",
			value: always(func(w Window) decimal.Decimal { return w.Issued.BTC() })},
		{Name: "stock_to_flow", Group: supply, Unit: Ratio, Description: "Supply over yearly issuance",
			DailyOnly: true, value: stockToFlow},
		{Name: "cdd", Group: supply, Unit: "coin days", Description: "Coin days destroyed",
			value: always(func(w Window) decimal.Decimal { return w.CoinDays })},

		{Name: "sopr", Group: profit, Unit: Ratio, Description: "Value of spent coins now over when received",
			value: func(w Window) (decimal.Decimal, bool) { return div(w.SpentSale, w.SpentCost) }},
		{Name: "nupl", Group: profit, Unit: Ratio, Description: "Net unrealized profit or loss over market cap",
			value: func(w Window) (decimal.Decimal, bool) {
				mc := w.Last.MarketCap()
				return div(mc.Sub(w.Last.RealizedCap), mc)
			}},
		{Name: "realized_profit", Group: profit, Unit: USD, Description: "Profit of coins spent above cost",
			value: always(func(w Window) decimal.Decimal { return w.Profit })},
		{Name: "realized_loss", Group: profit, Unit: USD, Description: "Loss of coins spent below cost",
			value: always(func(w Window) decimal.Decimal { return w.Loss })},
	}
	floors := [chain.CountCohorts]string{"more than 0", "at least 0.01", "at least 0.1", "at least 1",
		"at least 10", "at least 100", "at least 1k", "at least 10k"}
	for i, name := range chain.CountNames {
		i := i
		ms = append(ms, Metric{Name: name, Group: address, Unit: Count,
			Description: "Addresses holding " + floors[i] + " BTC",
			value:       always(func(w Window) decimal.Decimal { return num(w.Last.Cohorts.Counts[i]) })})
	}
	bands := [chain.SupplyCohorts]string{"less than 0.001", "0.001 to 0.01", "0.01 to 0.1", "0.1 to 1",
		"1 to 10", "10 to 100", "100 to 1k", "1k to 10k", "10k to 100k", "100k or more"}
	for i, name := range chain.SupplyNames {
		i := i
		ms = append(ms, Metric{Name: name, Group: supply, Unit: BTC,
			Description: "Supply held by addresses with " + bands[i] + " BTC",
			value:       always(func(w Window) decimal.Decimal { return w.Last.Cohorts.Supply[i].BTC() })})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].Name < ms[j].Name })
	return ms
}

func num(n int64) decimal.Decimal { return decimal.New(n, 0) }

func always(f func(Window) decimal.Decimal) func(Window) (decimal.Decimal, bool) {
	return func(w Window) (decimal.Decimal, bool) { return f(w), true }
}

func mean(f func(Window) decimal.Decimal) func(Window) (decimal.Decimal, bool) {
	return func(w Window) (decimal.Decimal, bool) { return div(f(w), num(w.Blocks)) }
}

func div(a, b decimal.Decimal) (decimal.Decimal, bool) {
	if b.IsZero() {
		return decimal.Zero, false
	}
	return a.Div(b), true
}

// hashRate is difficulty * 2^32 hashes for each block found.
func hashRate(w Window) (decimal.Decimal, bool) {
	work := w.Last.Difficulty.Mul(num(1 << 32))
	if w.Length > 0 {
		return div(work.Mul(num(w.Blocks)), num(int64(w.Length/time.Second)))
	}
	return perSecond(work, w.Seconds)
}

func txRate(w Window) (decimal.Decimal, bool) {
	if w.Length > 0 {
		return div(num(w.Txs), num(int64(w.Length/time.Second)))
	}
	return perSecond(num(w.Txs), w.Seconds)
}

// perSecond treats out of order block times as one second.
func perSecond(v decimal.Decimal, seconds int64) (decimal.Decimal, bool) {
	if seconds < 1 {
		seconds = 1
	}
	return div(v, num(seconds))
}

func stockToFlow(w Window) (decimal.Decimal, bool) {
	year := 365 * 24 * time.Hour
	if w.Length <= 0 {
		return decimal.Zero, false
	}
	return div(w.Last.Supply.BTC(), w.Issued.BTC().Mul(num(int64(year/w.Length))))
}
