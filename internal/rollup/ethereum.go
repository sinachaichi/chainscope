package rollup

import (
	"context"
	"errors"
	"time"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

// EthereumBlocks reads the stored Ethereum blocks.
type EthereumBlocks interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
	LastBlock(ctx context.Context) (ethereum.Block, error)
	BlockBefore(ctx context.Context, t time.Time) (ethereum.Block, error)
	BlocksBetween(ctx context.Context, from, to time.Time) ([]ethereum.Block, error)
	PruneAddressLists(ctx context.Context, t time.Time) (int64, error)
}

// Ethereum computes the Ethereum metrics.
type Ethereum struct{ EthereumBlocks }

// FirstBlock skips the genesis block, because its time is 1970.
func (c Ethereum) FirstBlock(ctx context.Context) (int, time.Time, error) {
	height, t, err := c.EthereumBlocks.FirstBlock(ctx)
	if err == nil && height == 0 {
		t = genesis
	}
	return height, t, err
}

// genesis is the day of the first mined block.
var genesis = time.Date(2015, 7, 30, 0, 0, 0, 0, time.UTC)

// LastTime is the time of the last block.
func (c Ethereum) LastTime(ctx context.Context) (time.Time, error) {
	b, err := c.LastBlock(ctx)
	return b.Time, err
}

// Bucket computes every metric of one bucket.
func (c Ethereum) Bucket(ctx context.Context, f metric.Frame, at time.Time) ([]store.Upsert, error) {
	blocks, err := c.BlocksBetween(ctx, at, at.Add(f.Length()))
	if err != nil {
		return nil, err
	}
	var before ethereum.Block
	if len(blocks) == 0 {
		before, err = c.BlockBefore(ctx, at)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	w := ethereum.NewWindow(f.Length(), before, blocks)
	var values []store.Upsert
	for _, m := range ethereum.Metrics() {
		if v, ok := ethereum.Value(m.Name, w); ok {
			values = append(values, store.Upsert{Metric: m.Name, Value: v})
		}
	}
	return values, nil
}
