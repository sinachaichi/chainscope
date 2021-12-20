// Package rollup builds the hour, 4hour and day series.
package rollup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

const puellDays = 365

// Store keeps the series of one asset.
type Store interface {
	NextBucket(ctx context.Context, f metric.Frame) (time.Time, error)
	SaveBucket(ctx context.Context, f metric.Frame, at time.Time, values []store.Upsert) error
	Average(ctx context.Context, f metric.Frame, name string, from, to time.Time) (decimal.Decimal, int64, error)
}

// Chain computes the values of one asset from its blocks.
type Chain interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
	LastTime(ctx context.Context) (time.Time, error)
	Bucket(ctx context.Context, f metric.Frame, at time.Time) ([]store.Upsert, error)
	PruneAddressLists(ctx context.Context, t time.Time) (int64, error)
}

// Runner computes closed buckets. Each bucket is labelled by its start.
type Runner struct {
	Store Store
	Chain Chain
	Lag   time.Duration // extra wait, because block times are not ordered
	Log   *zap.Logger
}

// Run computes every bucket that is closed now.
func (r *Runner) Run(ctx context.Context) error {
	last, err := r.Chain.LastTime(ctx)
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
		for ; !next.Add(f.Length() + r.Lag).After(last); next = next.Add(f.Length()) {
			if err := r.bucket(ctx, f, next); err != nil {
				return fmt.Errorf("rollup %s %s: %w", f, next.Format(time.RFC3339), err)
			}
		}
		if next.After(start) {
			r.Log.Info("rollup done", zap.String("frame", string(f)), zap.Time("until", next))
			if f == metric.FrameDay {
				if _, err := r.Chain.PruneAddressLists(ctx, next); err != nil {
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
	height, at, err := r.Chain.FirstBlock(ctx)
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
	values, err := r.Chain.Bucket(ctx, f, at)
	if err != nil {
		return err
	}
	if f == metric.FrameDay {
		for _, v := range values {
			if v.Metric != metric.IssuanceUSD {
				continue
			}
			p, ok, err := r.puell(ctx, at, v.Value)
			if err != nil {
				return err
			}
			if ok {
				values = append(values, store.Upsert{Metric: metric.Puell, Value: p})
			}
			break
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
