package ethereum

import (
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
)

// ETH and Gwei are units of the metric values.
const (
	ETH  = "ETH"
	Gwei = "gwei"
)

// Window is the group of blocks behind one data point.
// Last is the state at the end, also when the window has no block.
type Window struct {
	Length time.Duration
	Last   Block
	Sum    Block // sums of the per block fields
	Blocks int64

	Senders, Receivers, Active      int64
	MarketCap, VolumeUSD            decimal.Decimal
	IssuedUSD, RevenueUSD, GasSpent decimal.Decimal
}

// NewWindow groups blocks sorted by height. before is the block preceding them.
func NewWindow(length time.Duration, before Block, blocks []Block) Window {
	w := Window{Length: length, Last: before}
	senders, receivers, active := map[string]bool{}, map[string]bool{}, map[string]bool{}
	s := &w.Sum
	for _, b := range blocks {
		w.Last = b
		w.Blocks++
		s.Interval += b.Interval
		s.Size += b.Size
		s.Difficulty = s.Difficulty.Add(b.Difficulty)
		s.Price = s.Price.Add(b.Price)
		s.TxCount += b.TxCount
		s.FailedTxs += b.FailedTxs
		s.Creations += b.Creations
		s.TokenTransfers += b.TokenTransfers
		s.Volume = s.Volume.Add(b.Volume)
		s.LargeTxCount += b.LargeTxCount
		s.LargeTxValue = s.LargeTxValue.Add(b.LargeTxValue)
		s.GasUsed += b.GasUsed
		s.GasLimit += b.GasLimit
		s.BaseFee = s.BaseFee.Add(b.BaseFee)
		s.Fees = s.Fees.Add(b.Fees)
		s.Burned = s.Burned.Add(b.Burned)
		s.Issued = s.Issued.Add(b.Issued)
		s.Uncles += b.Uncles
		s.SenderCount += b.SenderCount
		s.ReceiverCount += b.ReceiverCount
		s.ActiveCount += b.ActiveCount
		s.NewAddresses += b.NewAddresses
		w.MarketCap = w.MarketCap.Add(b.MarketCap())
		w.VolumeUSD = w.VolumeUSD.Add(b.Volume.Mul(b.Price))
		w.IssuedUSD = w.IssuedUSD.Add(b.Issued.Mul(b.Price))
		w.RevenueUSD = w.RevenueUSD.Add(b.Revenue().Mul(b.Price))
		for _, a := range b.Senders {
			senders[a], active[a] = true, true
		}
		for _, a := range b.Receivers {
			receivers[a], active[a] = true, true
		}
	}
	w.Senders, w.Receivers, w.Active = int64(len(senders)), int64(len(receivers)), int64(len(active))
	if w.Blocks == 1 {
		// Address lists of old blocks are pruned, the counts are not.
		w.Senders, w.Receivers, w.Active = int64(s.SenderCount), int64(s.ReceiverCount), int64(s.ActiveCount)
	}
	return w
}

type formula func(Window) (decimal.Decimal, bool)

var (
	catalog  []metric.Metric
	formulas = map[string]formula{}
)

// Metrics lists the Ethereum catalog sorted by name.
func Metrics() []metric.Metric { return append([]metric.Metric(nil), catalog...) }

// Find looks a metric up by name.
func Find(name string) (metric.Metric, bool) {
	for _, m := range catalog {
		if m.Name == name {
			return m, true
		}
	}
	return metric.Metric{}, false
}

// Value computes a metric. It is false when the window has no answer.
func Value(name string, w Window) (decimal.Decimal, bool) {
	f := formulas[name]
	if f == nil {
		return decimal.Zero, false
	}
	return f(w)
}

func add(group, name, unit, desc string, f formula) {
	catalog = append(catalog, metric.Metric{Name: name, Group: group, Unit: unit, Description: desc,
		DailyOnly: name == metric.Puell})
	if f != nil {
		formulas[name] = f
	}
}

func init() {
	const (
		market  = "market"
		mining  = "mining"
		network = "network"
		gas     = "gas"
		address = "addresses"
		supply  = "supply"
	)
	add(market, "price", metric.USD, "Closing price", always(func(w Window) decimal.Decimal { return w.Last.Price }))
	add(market, "price_avg", metric.USD, "Mean price of the blocks", mean(func(w Window) decimal.Decimal { return w.Sum.Price }))
	add(market, "market_cap", metric.USD, "Supply valued at the current price",
		always(func(w Window) decimal.Decimal { return w.Last.MarketCap() }))
	add(market, "market_cap_avg", metric.USD, "Mean market cap of the blocks",
		mean(func(w Window) decimal.Decimal { return w.MarketCap }))
	add(market, "thermo_cap", metric.USD, "Mined coins valued at the price when mined",
		always(func(w Window) decimal.Decimal { return w.Last.ThermoCap }))
	add(market, "nvt", metric.Ratio, "Market cap over transferred USD volume",
		ratio(func(w Window) decimal.Decimal { return w.Last.MarketCap() }, func(w Window) decimal.Decimal { return w.VolumeUSD }))

	add(mining, "difficulty", metric.Ratio, "Mining difficulty",
		always(func(w Window) decimal.Decimal { return w.Last.Difficulty }))
	add(mining, "hash_rate", "H/s", "Estimated hashes per second",
		perSecond(func(w Window) decimal.Decimal { return w.Sum.Difficulty }))
	add(mining, "miner_revenue", ETH, "New coins and fees that are not burned", always(revenue))
	add(mining, "miner_revenue_avg", ETH, "Mean miner income per block", mean(revenue))
	add(mining, "miner_revenue_usd", metric.USD, "Miner income in USD",
		always(func(w Window) decimal.Decimal { return w.RevenueUSD }))
	add(mining, metric.IssuanceUSD, metric.USD, "Value of the new coins",
		always(func(w Window) decimal.Decimal { return w.IssuedUSD }))
	add(mining, metric.Puell, metric.Ratio, "Daily issuance in USD over its 365 day mean", nil)
	add(mining, "interval", metric.Seconds, "Time since the previous block",
		always(func(w Window) decimal.Decimal { return num(w.Last.Interval) }))
	add(mining, "interval_avg", metric.Seconds, "Mean time between blocks",
		mean(func(w Window) decimal.Decimal { return num(w.Sum.Interval) }))
	add(mining, "uncle_count", metric.Count, "Included uncle blocks",
		always(func(w Window) decimal.Decimal { return num(int64(w.Sum.Uncles)) }))
	add(mining, "uncle_rate", metric.Ratio, "Uncles per block", mean(func(w Window) decimal.Decimal { return num(int64(w.Sum.Uncles)) }))

	add(network, "block_count", metric.Count, "Blocks", always(func(w Window) decimal.Decimal { return num(w.Blocks) }))
	add(network, "size", metric.Bytes, "Size of the last block", always(func(w Window) decimal.Decimal { return num(w.Last.Size) }))
	add(network, "size_sum", metric.Bytes, "Size of all blocks", always(func(w Window) decimal.Decimal { return num(w.Sum.Size) }))
	add(network, "size_avg", metric.Bytes, "Mean block size", mean(func(w Window) decimal.Decimal { return num(w.Sum.Size) }))
	add(network, "tx_count", metric.Count, "Transactions", always(txs))
	add(network, "tx_rate", "tx/s", "Transactions per second", perSecond(txs))
	add(network, "failed_tx_count", metric.Count, "Failed transactions",
		always(func(w Window) decimal.Decimal { return num(int64(w.Sum.FailedTxs)) }))
	add(network, "tx_value_sum", ETH, "Ether moved by transactions",
		always(func(w Window) decimal.Decimal { return w.Sum.Volume }))
	add(network, "tx_value_avg", ETH, "Mean ether per transaction",
		ratio(func(w Window) decimal.Decimal { return w.Sum.Volume }, txs))
	add(network, "large_tx_count", metric.Count, "Transactions of 100,000 USD or more",
		always(func(w Window) decimal.Decimal { return num(int64(w.Sum.LargeTxCount)) }))
	add(network, "large_tx_volume", ETH, "Volume of the large transactions",
		always(func(w Window) decimal.Decimal { return w.Sum.LargeTxValue }))
	add(network, "contract_creation_count", metric.Count, "Contracts created by transactions",
		always(func(w Window) decimal.Decimal { return num(int64(w.Sum.Creations)) }))
	add(network, "token_transfer_count", metric.Count, "Token transfers",
		always(func(w Window) decimal.Decimal { return num(int64(w.Sum.TokenTransfers)) }))

	add(gas, "gas_used_sum", "gas", "Gas used", always(func(w Window) decimal.Decimal { return num(w.Sum.GasUsed) }))
	add(gas, "gas_limit", "gas", "Gas limit of the last block", always(func(w Window) decimal.Decimal { return num(w.Last.GasLimit) }))
	add(gas, "gas_utilization", metric.Ratio, "Used share of the gas limit",
		ratio(func(w Window) decimal.Decimal { return num(w.Sum.GasUsed) }, func(w Window) decimal.Decimal { return num(w.Sum.GasLimit) }))
	add(gas, "gas_price_avg", Gwei, "Mean price paid for gas",
		ratio(func(w Window) decimal.Decimal { return w.Sum.Fees.Shift(9) }, func(w Window) decimal.Decimal { return num(w.Sum.GasUsed) }))
	add(gas, "base_fee", Gwei, "Base fee of the last block", always(func(w Window) decimal.Decimal { return w.Last.BaseFee.Shift(9) }))
	add(gas, "base_fee_avg", Gwei, "Mean base fee of the blocks", mean(func(w Window) decimal.Decimal { return w.Sum.BaseFee.Shift(9) }))
	add(gas, "fees_sum", ETH, "Total fees", always(fees))
	add(gas, "fees_sum_avg", ETH, "Mean fees per block", mean(fees))
	add(gas, "fees_burned", ETH, "Fees burned by the base fee", always(func(w Window) decimal.Decimal { return w.Sum.Burned }))
	add(gas, "fee_per_tx", ETH, "Mean fee per transaction", ratio(fees, txs))
	add(gas, "fee_to_reward", metric.Ratio, "Share of tips in miner income",
		ratio(func(w Window) decimal.Decimal { return w.Sum.Fees.Sub(w.Sum.Burned) }, revenue))

	add(address, "vin_address_count", metric.Count, "Unique sending addresses",
		always(func(w Window) decimal.Decimal { return num(w.Senders) }))
	add(address, "vout_address_count", metric.Count, "Unique receiving addresses",
		always(func(w Window) decimal.Decimal { return num(w.Receivers) }))
	add(address, "active_address_count", metric.Count, "Unique sending or receiving addresses",
		always(func(w Window) decimal.Decimal { return num(w.Active) }))
	add(address, "active_address_count_avg", metric.Count, "Mean active addresses per block",
		mean(func(w Window) decimal.Decimal { return num(int64(w.Sum.ActiveCount)) }))
	add(address, "new_address_count", metric.Count, "Addresses seen for the first time",
		always(func(w Window) decimal.Decimal { return num(int64(w.Sum.NewAddresses)) }))
	add(address, "balance_avg", ETH, "Supply per address with a balance",
		ratio(func(w Window) decimal.Decimal { return w.Last.Supply }, func(w Window) decimal.Decimal { return num(w.Last.Cohorts.Counts[0]) }))

	add(supply, "supply", ETH, "Total supply", always(func(w Window) decimal.Decimal { return w.Last.Supply }))
	add(supply, "new_supply", ETH, "Newly mined coins", always(func(w Window) decimal.Decimal { return w.Sum.Issued }))
	add(supply, "net_issuance", ETH, "New coins minus burned fees",
		always(func(w Window) decimal.Decimal { return w.Sum.Issued.Sub(w.Sum.Burned) }))

	holds := [CountCohorts]string{"more than 0", "at least 0.01", "at least 0.1", "at least 1", "at least 10",
		"at least 32", "at least 100", "at least 1k", "at least 10k"}
	for i, name := range CountNames {
		i := i
		add(address, name, metric.Count, "Addresses holding "+holds[i]+" ETH",
			always(func(w Window) decimal.Decimal { return num(w.Last.Cohorts.Counts[i]) }))
	}
	bands := [SupplyCohorts]string{"less than 0.001", "0.001 to 0.01", "0.01 to 0.1", "0.1 to 1", "1 to 10",
		"10 to 100", "100 to 1k", "1k to 10k", "10k to 100k", "100k or more"}
	for i, name := range chain.SupplyNames {
		i := i
		add(supply, name, ETH, "Supply held by addresses with "+bands[i]+" ETH",
			always(func(w Window) decimal.Decimal { return w.Last.Cohorts.Supply[i] }))
	}
	sort.Slice(catalog, func(i, j int) bool { return catalog[i].Name < catalog[j].Name })
}

func fees(w Window) decimal.Decimal    { return w.Sum.Fees }
func revenue(w Window) decimal.Decimal { return w.Sum.Revenue() }
func txs(w Window) decimal.Decimal     { return num(int64(w.Sum.TxCount)) }

func num(n int64) decimal.Decimal { return decimal.New(n, 0) }

type part func(Window) decimal.Decimal

func always(f part) formula {
	return func(w Window) (decimal.Decimal, bool) { return f(w), true }
}

func ratio(a, b part) formula {
	return func(w Window) (decimal.Decimal, bool) {
		d := b(w)
		if d.IsZero() {
			return decimal.Zero, false
		}
		return a(w).Div(d), true
	}
}

func mean(f part) formula {
	return ratio(f, func(w Window) decimal.Decimal { return num(w.Blocks) })
}

func perSecond(f part) formula {
	return ratio(f, func(w Window) decimal.Decimal {
		if w.Length > 0 {
			return num(int64(w.Length / time.Second))
		}
		return num(w.Sum.Interval)
	})
}
