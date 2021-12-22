// Package ethereum holds the Ethereum rules, node access and metrics.
// All amounts are decimal ether.
package ethereum

import (
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
)

const (
	byzantium      = 4370000
	constantinople = 7280000
)

// GenesisSupply is the ether created by the genesis block.
var GenesisSupply = decimal.RequireFromString("72009990.49948")

// CountCohorts and SupplyCohorts are the sizes of the address groups.
const (
	CountCohorts  = 9
	SupplyCohorts = chain.SupplyCohorts
)

// CountNames are cumulative groups. Staker is 32 ether, the size of a validator.
var CountNames = [CountCohorts]string{
	"nonezero", "centi", "deci", "one", "deca", "staker", "hecto", "kilo", "ten_kilo",
}

var (
	countFloor  = floors("0", "0.01", "0.1", "1", "10", "32", "100", "1000", "10000")
	supplyFloor = floors("0", "0.001", "0.01", "0.1", "1", "10", "100", "1000", "10000", "100000")
)

func floors(vs ...string) []decimal.Decimal {
	out := make([]decimal.Decimal, len(vs))
	for i, v := range vs {
		out[i] = decimal.RequireFromString(v)
	}
	return out
}

// Cohorts is the address distribution at one block.
type Cohorts struct {
	Counts [CountCohorts]int64
	Supply [SupplyCohorts]decimal.Decimal
}

// Move records one address going from an old balance to a new one.
func (c *Cohorts) Move(from, to decimal.Decimal) {
	c.apply(from, -1)
	c.apply(to, 1)
}

func (c *Cohorts) apply(balance decimal.Decimal, sign int64) {
	if !balance.IsPositive() {
		return
	}
	for i, floor := range countFloor { // the first floor is met, balance is above 0
		if balance.GreaterThanOrEqual(floor) {
			c.Counts[i] += sign
		}
	}
	band := 0
	for i, floor := range supplyFloor {
		if balance.GreaterThanOrEqual(floor) {
			band = i
		}
	}
	c.Supply[band] = c.Supply[band].Add(balance.Mul(decimal.New(sign, 0)))
}

// Tx is an external transaction.
type Tx struct {
	From, To       string // To is empty for a contract creation
	Failed         bool
	Value          decimal.Decimal
	Fees           decimal.Decimal
	TokenTransfers int
}

// RawBlock is a block before metrics are computed.
type RawBlock struct {
	Height     int
	Hash       string
	PrevHash   string
	Time       time.Time
	Size       int64
	Difficulty decimal.Decimal
	Price      decimal.Decimal
	GasUsed    int64
	GasLimit   int64
	BaseFee    decimal.Decimal
	Uncles     []int // heights
	Txs        []Tx
	Touched    []string // every address whose balance may have changed
}

// Block is a processed block. Supply, ThermoCap and Cohorts are running totals.
type Block struct {
	Height     int
	Hash       string
	PrevHash   string
	Time       time.Time
	Interval   int64
	Size       int64
	Difficulty decimal.Decimal
	Price      decimal.Decimal

	TxCount        int
	FailedTxs      int
	Creations      int
	TokenTransfers int
	Volume         decimal.Decimal
	LargeTxCount   int
	LargeTxValue   decimal.Decimal

	GasUsed  int64
	GasLimit int64
	BaseFee  decimal.Decimal
	Fees     decimal.Decimal
	Burned   decimal.Decimal
	Issued   decimal.Decimal
	Uncles   int
	Supply   decimal.Decimal

	Senders       []string
	Receivers     []string
	SenderCount   int
	ReceiverCount int
	ActiveCount   int
	NewAddresses  int

	ThermoCap decimal.Decimal
	Cohorts   Cohorts
}

// MarketCap values the supply at the block price.
func (b Block) MarketCap() decimal.Decimal { return b.Supply.Mul(b.Price) }

// Revenue is what miners earn: new coins and the fees that are not burned.
func (b Block) Revenue() decimal.Decimal { return b.Issued.Add(b.Fees).Sub(b.Burned) }

// Delta is the balance of an address before and after a block.
type Delta struct {
	Address string
	Before  decimal.Decimal
	After   decimal.Decimal
	Known   bool // already in the ledger
	New     bool // first use on the chain
}

// Reward is the static block reward. It is zero under proof of stake.
func Reward(height int, difficulty decimal.Decimal) decimal.Decimal {
	switch {
	case height < 1 || difficulty.IsZero():
		return decimal.Zero
	case height < byzantium:
		return decimal.New(5, 0)
	case height < constantinople:
		return decimal.New(3, 0)
	}
	return decimal.New(2, 0)
}

// Issuance adds the uncle rewards and the bonus for including uncles.
func Issuance(height int, difficulty decimal.Decimal, uncles []int) decimal.Decimal {
	reward := Reward(height, difficulty)
	total := reward
	for _, u := range uncles {
		total = total.Add(reward.Mul(decimal.New(int64(8-(height-u)), 0)).Div(decimal.New(8, 0)))
		total = total.Add(reward.Div(decimal.New(32, 0)))
	}
	return total
}

// Process computes every metric of raw on top of prev.
func Process(prev Block, raw RawBlock, deltas []Delta) Block {
	b := Block{
		Height: raw.Height, Hash: raw.Hash, PrevHash: raw.PrevHash, Time: raw.Time,
		Size: raw.Size, Difficulty: raw.Difficulty, Price: raw.Price, TxCount: len(raw.Txs),
		GasUsed: raw.GasUsed, GasLimit: raw.GasLimit, BaseFee: raw.BaseFee,
		Burned: raw.BaseFee.Mul(decimal.New(raw.GasUsed, 0)),
		Issued: Issuance(raw.Height, raw.Difficulty, raw.Uncles), Uncles: len(raw.Uncles),
		Cohorts: prev.Cohorts,
	}
	// The genesis time is zero, so it has no useful interval.
	if raw.Height > 1 && !prev.Time.IsZero() {
		b.Interval = int64(raw.Time.Sub(prev.Time) / time.Second)
	}
	b.Supply = prev.Supply.Add(b.Issued).Sub(b.Burned)
	if raw.Height == 0 {
		b.Supply = GenesisSupply
	}
	b.ThermoCap = prev.ThermoCap.Add(b.Issued.Mul(raw.Price))

	senders, receivers, active := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, tx := range raw.Txs {
		b.Fees = b.Fees.Add(tx.Fees)
		senders[tx.From], active[tx.From] = true, true
		if tx.Failed {
			b.FailedTxs++
			continue
		}
		b.TokenTransfers += tx.TokenTransfers
		b.Volume = b.Volume.Add(tx.Value)
		if tx.Value.Mul(raw.Price).GreaterThanOrEqual(chain.LargeTxUSD) {
			b.LargeTxCount++
			b.LargeTxValue = b.LargeTxValue.Add(tx.Value)
		}
		if tx.To == "" {
			b.Creations++
			continue
		}
		receivers[tx.To], active[tx.To] = true, true
	}
	b.Senders, b.Receivers = keys(senders), keys(receivers)
	b.SenderCount, b.ReceiverCount, b.ActiveCount = len(senders), len(receivers), len(active)

	for _, d := range deltas {
		b.Cohorts.Move(d.Before, d.After)
		if d.New {
			b.NewAddresses++
		}
	}
	return b
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
