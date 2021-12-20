package rollup

import (
	"context"
	"errors"
	"time"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

// BitcoinBlocks reads the stored Bitcoin blocks.
type BitcoinBlocks interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
	LastBlock(ctx context.Context) (chain.Block, error)
	BlockBefore(ctx context.Context, t time.Time) (chain.Block, error)
	BlocksBetween(ctx context.Context, from, to time.Time) ([]chain.Block, error)
	PruneAddressLists(ctx context.Context, t time.Time) (int64, error)
}

// Bitcoin computes the Bitcoin metrics.
type Bitcoin struct{ BitcoinBlocks }

// LastTime is the time of the last block.
func (c Bitcoin) LastTime(ctx context.Context) (time.Time, error) {
	b, err := c.LastBlock(ctx)
	return b.Time, err
}

// Bucket computes every metric of one bucket.
func (c Bitcoin) Bucket(ctx context.Context, f metric.Frame, at time.Time) ([]store.Upsert, error) {
	blocks, err := c.BlocksBetween(ctx, at, at.Add(f.Length()))
	if err != nil {
		return nil, err
	}
	var before chain.Block
	if len(blocks) == 0 {
		before, err = c.BlockBefore(ctx, at)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	w := metric.NewWindow(f.Length(), before, blocks)
	var values []store.Upsert
	for _, m := range metric.All() {
		if m.DailyOnly && f != metric.FrameDay {
			continue
		}
		if v, ok := m.Value(w); ok {
			values = append(values, store.Upsert{Metric: m.Name, Value: v})
		}
	}
	return values, nil
}
