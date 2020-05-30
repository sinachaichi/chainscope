// Package rollup builds the hour, 4hour and day series.
package rollup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

const puellDays = 365

// Store is the storage the runner needs.
type Store interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
	LastBlock(ctx context.Context) (chain.Block, error)
	BlockBefore(ctx context.Context, t time.Time) (chain.Block, error)
	BlocksBetween(ctx context.Context, from, to time.Time) ([]chain.Block, error)
	NextBucket(ctx context.Context, f metric.Frame) (time.Time, error)
	SaveBucket(ctx context.Context, f metric.Frame, at time.Time, values []store.Upsert) error
	Average(ctx context.Context, f metric.Frame, name string, from, to time.Time) (decimal.Decimal, int64, error)
	PruneAddressLists(ctx context.Context, t time.Time) (int64, error)
}

// Runner computes closed buckets. Each bucket is labelled by its start.
type Runner struct {
	Store Store
	Lag   time.Duration // extra wait, because block times are not ordered
	Log   *zap.Logger
}

// Run computes every bucket that is closed now.
func (r *Runner) Run(ctx context.Context) error {
	last, err := r.Store.LastBlock(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, f := range metric.Rolled {
		next, err := r.next(ctx, f)
		if err != nil {
			return err
		}
		start := next
		for ; !next.Add(f.Length() + r.Lag).After(last.Time); next = next.Add(f.Length()) {
			if err := r.bucket(ctx, f, next); err != nil {
				return fmt.Errorf("rollup %s %s: %w", f, next.Format(time.RFC3339), err)
			}
		}
		if next.After(start) {
			r.Log.Info("rollup done", zap.String("frame", string(f)), zap.Time("until", next))
			if f == metric.FrameDay {
				if _, err := r.Store.PruneAddressLists(ctx, next); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *Runner) next(ctx context.Context, f metric.Frame) (time.Time, error) {
	t, err := r.Store.NextBucket(ctx, f)
	if !errors.Is(err, store.ErrNotFound) {
		return t, err
	}
	height, at, err := r.Store.FirstBlock(ctx)
	if err != nil {
		return time.Time{}, err
	}
	start := f.Start(at)
	if height > 0 {
		// The bucket of a baseline block is incomplete.
		start = start.Add(f.Length())
	}
	return start, nil
}

func (r *Runner) bucket(ctx context.Context, f metric.Frame, at time.Time) error {
	blocks, err := r.Store.BlocksBetween(ctx, at, at.Add(f.Length()))
	if err != nil {
		return err
	}
	var before chain.Block
	if len(blocks) == 0 {
		before, err = r.Store.BlockBefore(ctx, at)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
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
	if f == metric.FrameDay {
		v, ok, err := r.puell(ctx, at, w.IssuedUSD)
		if err != nil {
			return err
		}
		if ok {
			values = append(values, store.Upsert{Metric: metric.Puell, Value: v})
		}
	}
	return r.Store.SaveBucket(ctx, f, at, values)
}

// puell needs a full year of history, today included.
func (r *Runner) puell(ctx context.Context, day time.Time, today decimal.Decimal) (decimal.Decimal, bool, error) {
	const past = puellDays - 1
	avg, n, err := r.Store.Average(ctx, metric.FrameDay, metric.IssuanceUSD, day.AddDate(0, 0, -past), day)
	if err != nil || n < past {
		return decimal.Zero, false, err
	}
	mean := avg.Mul(decimal.New(past, 0)).Add(today).Div(decimal.New(puellDays, 0))
	if mean.IsZero() {
		return decimal.Zero, false, nil
	}
	return today.Div(mean), true, nil
}
