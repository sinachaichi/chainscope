// Package metric turns blocks into named time series values.
package metric

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
)

// Window is the group of blocks behind one data point.
// Last is the state at the end, also when the window has no block.
type Window struct {
	Length time.Duration
	Last   chain.Block
	Blocks int64

	Seconds   int64
	Size      int64
	Txs       int64
	LargeTxs  int64
	Volume    chain.Sats
	LargeVol  chain.Sats
	Fees      chain.Sats
	Reward    chain.Sats
	Issued    chain.Sats
	NewAddrs  int64
	Senders   int64
	Receivers int64
	Active    int64

	// Sums of per block counts, for the averages.
	SenderSum   int64
	ReceiverSum int64
	ActiveSum   int64

	Price       decimal.Decimal
	MarketCap   decimal.Decimal
	RealizedCap decimal.Decimal
	VolumeUSD   decimal.Decimal
	IssuedUSD   decimal.Decimal
	RewardUSD   decimal.Decimal
	SpentSale   decimal.Decimal
	SpentCost   decimal.Decimal
	Profit      decimal.Decimal
	Loss        decimal.Decimal
	CoinDays    decimal.Decimal
}

// NewWindow groups blocks sorted by height. before is the block preceding them.
func NewWindow(length time.Duration, before chain.Block, blocks []chain.Block) Window {
	w := Window{Length: length, Last: before}
	senders, receivers, active := set{}, set{}, set{}
	for _, b := range blocks {
		w.Last = b
		w.Blocks++
		w.Seconds += b.Interval
		w.Size += b.Size
		w.Txs += int64(b.TxCount)
		w.LargeTxs += int64(b.LargeTxCount)
		w.Volume += b.TxVolume
		w.LargeVol += b.LargeTxValue
		w.Fees += b.Fees
		w.Reward += b.Reward
		w.Issued += b.Issued
		w.NewAddrs += int64(b.NewAddresses)
		w.SenderSum += int64(b.SenderCount)
		w.ReceiverSum += int64(b.ReceiverCount)
		w.ActiveSum += int64(b.ActiveCount)
		w.Price = w.Price.Add(b.Price)
		w.MarketCap = w.MarketCap.Add(b.MarketCap())
		w.RealizedCap = w.RealizedCap.Add(b.RealizedCap)
		w.VolumeUSD = w.VolumeUSD.Add(b.TxVolume.USD(b.Price))
		w.IssuedUSD = w.IssuedUSD.Add(b.Issued.USD(b.Price))
		w.RewardUSD = w.RewardUSD.Add(b.Reward.USD(b.Price))
		w.SpentSale = w.SpentSale.Add(b.SpentAtSale)
		w.SpentCost = w.SpentCost.Add(b.SpentAtCost)
		w.Profit = w.Profit.Add(b.RealizedProfit)
		w.Loss = w.Loss.Add(b.RealizedLoss)
		w.CoinDays = w.CoinDays.Add(b.CoinDays)
		senders.add(b.Senders)
		receivers.add(b.Receivers)
		active.add(b.Senders)
		active.add(b.Receivers)
	}
	w.Senders, w.Receivers, w.Active = int64(len(senders)), int64(len(receivers)), int64(len(active))
	if w.Blocks == 1 {
		// Address lists of old blocks are pruned, the counts are not.
		w.Senders, w.Receivers, w.Active = w.SenderSum, w.ReceiverSum, w.ActiveSum
	}
	return w
}

type set map[string]struct{}

func (s set) add(vs []string) {
	for _, v := range vs {
		s[v] = struct{}{}
	}
}
