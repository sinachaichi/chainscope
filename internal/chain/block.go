package chain

import (
	"sort"
	"time"

	"github.com/shopspring/decimal"
)

// LargeTxUSD is the threshold of the large transaction metrics.
var LargeTxUSD = decimal.New(100000, 0)

// Output is an amount paid to an address. Address is empty for scripts without one.
type Output struct {
	Address string
	Value   Sats
}

// Input is a spent output with the place it was created.
type Input struct {
	Output
	CreatedAt    time.Time
	CreatedPrice decimal.Decimal
}

// Tx is a transaction with resolved inputs. A coinbase has no inputs.
type Tx struct {
	ID       string
	Coinbase bool
	Fees     Sats
	Inputs   []Input
	Outputs  []Output
}

// RawBlock is a full block before metrics are computed.
type RawBlock struct {
	Height     int
	Hash       string
	PrevHash   string
	Time       time.Time
	Size       int64
	Difficulty decimal.Decimal
	Price      decimal.Decimal
	Txs        []Tx
}

// Block is a processed block. Cohorts, RealizedCap and ThermoCap are running totals.
type Block struct {
	Height     int
	Hash       string
	PrevHash   string
	Time       time.Time
	Interval   int64
	Size       int64
	Difficulty decimal.Decimal
	Price      decimal.Decimal

	TxCount      int
	TxVolume     Sats
	LargeTxCount int
	LargeTxValue Sats
	Fees         Sats
	Reward       Sats
	Issued       Sats
	Supply       Sats

	Senders       []string
	Receivers     []string
	SenderCount   int
	ReceiverCount int
	ActiveCount   int
	NewAddresses  int

	RealizedCap    decimal.Decimal
	ThermoCap      decimal.Decimal
	SpentAtSale    decimal.Decimal
	SpentAtCost    decimal.Decimal
	RealizedProfit decimal.Decimal
	RealizedLoss   decimal.Decimal
	CoinDays       decimal.Decimal

	Cohorts Cohorts
}

// MarketCap values the supply at the block price.
func (b Block) MarketCap() decimal.Decimal { return b.Supply.USD(b.Price) }

// Delta is the change of one address in a block.
type Delta struct {
	Address string
	Before  Sats
	Change  Sats
	New     bool
}

// Deltas returns the net change per address, sorted by address.
func (b RawBlock) Deltas() []Delta {
	net := make(map[string]Sats)
	for _, tx := range b.Txs {
		for _, in := range tx.Inputs {
			if in.Address != "" {
				net[in.Address] -= in.Value
			}
		}
		for _, out := range tx.Outputs {
			if out.Address != "" {
				net[out.Address] += out.Value
			}
		}
	}
	deltas := make([]Delta, 0, len(net))
	for addr, change := range net {
		deltas = append(deltas, Delta{Address: addr, Change: change})
	}
	sort.Slice(deltas, func(i, j int) bool { return deltas[i].Address < deltas[j].Address })
	return deltas
}

// Process computes every metric of raw on top of prev.
// Each delta must already carry its balance before the block.
func Process(prev Block, raw RawBlock, deltas []Delta) Block {
	b := Block{
		Height: raw.Height, Hash: raw.Hash, PrevHash: raw.PrevHash, Time: raw.Time,
		Size: raw.Size, Difficulty: raw.Difficulty, Price: raw.Price,
		TxCount: len(raw.Txs), Issued: Subsidy(raw.Height), Supply: Supply(raw.Height),
		Cohorts: prev.Cohorts, ActiveCount: len(deltas),
	}
	// Block times are not strictly ordered, so the interval may be negative.
	if !prev.Time.IsZero() {
		b.Interval = int64(raw.Time.Sub(prev.Time) / time.Second)
	}

	created := decimal.Zero
	senders, receivers := set{}, set{}
	for _, tx := range raw.Txs {
		var value Sats
		for _, out := range tx.Outputs {
			value += out.Value
			receivers.add(out.Address)
		}
		created = created.Add(value.USD(raw.Price))
		b.Fees += tx.Fees
		b.TxVolume += value
		if tx.Coinbase {
			b.Reward += value
			continue
		}
		if value.USD(raw.Price).GreaterThanOrEqual(LargeTxUSD) {
			b.LargeTxCount++
			b.LargeTxValue += value
		}
		for _, in := range tx.Inputs {
			senders.add(in.Address)
			b.spend(in)
		}
	}
	b.Senders, b.Receivers = senders.sorted(), receivers.sorted()
	b.SenderCount, b.ReceiverCount = len(b.Senders), len(b.Receivers)
	b.RealizedCap = prev.RealizedCap.Add(created).Sub(b.SpentAtCost)
	b.ThermoCap = prev.ThermoCap.Add(b.Issued.USD(raw.Price))

	for _, d := range deltas {
		b.Cohorts.Move(d.Before, d.Before+d.Change)
		if d.New {
			b.NewAddresses++
		}
	}
	return b
}

func (b *Block) spend(in Input) {
	sale, cost := in.Value.USD(b.Price), in.Value.USD(in.CreatedPrice)
	b.SpentAtSale = b.SpentAtSale.Add(sale)
	b.SpentAtCost = b.SpentAtCost.Add(cost)
	if gain := sale.Sub(cost); gain.IsPositive() {
		b.RealizedProfit = b.RealizedProfit.Add(gain)
	} else {
		b.RealizedLoss = b.RealizedLoss.Add(gain.Neg())
	}
	if age := b.Time.Sub(in.CreatedAt); age > 0 {
		days := decimal.New(int64(age/time.Second), 0).Div(decimal.New(86400, 0))
		b.CoinDays = b.CoinDays.Add(in.Value.BTC().Mul(days))
	}
}

type set map[string]struct{}

func (s set) add(v string) {
	if v != "" {
		s[v] = struct{}{}
	}
}

func (s set) sorted() []string {
	out := make([]string, 0, len(s))
	for v := range s {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
