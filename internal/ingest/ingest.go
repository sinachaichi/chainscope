// Package ingest follows the chain and stores processed blocks.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/store"
)

// Node answers questions about the current chain state.
type Node interface {
	Status(ctx context.Context) (blockbook.Status, error)
	BalanceBefore(ctx context.Context, addr string, t time.Time) (chain.Sats, bool, error)
}

// Source returns full blocks.
type Source interface {
	Block(ctx context.Context, height int) (chain.RawBlock, error)
}

// Ledger is the stored chain state.
type Ledger interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
	LastBlock(ctx context.Context) (chain.Block, error)
	Balances(ctx context.Context, addrs []string) (map[string]chain.Sats, error)
	SaveBlock(ctx context.Context, b chain.Block, deltas []chain.Delta) error
	RollbackBlock(ctx context.Context, b chain.Block) error
}

// Cache holds data that a reorg makes stale.
type Cache interface{ Forget() }

// Service adds one block at a time.
type Service struct {
	Node          Node
	Source        Source
	Ledger        Ledger
	Cache         Cache
	Confirmations int
	Log           *zap.Logger
}

// Step stores the next block or undoes a stale one.
// It returns false when there is nothing to do.
func (s *Service) Step(ctx context.Context) (bool, error) {
	status, err := s.Node.Status(ctx)
	if err != nil {
		return false, err
	}
	tip := status.Blockbook.BestHeight - s.Confirmations

	last, err := s.Ledger.LastBlock(ctx)
	empty := errors.Is(err, store.ErrNotFound)
	if err != nil && !empty {
		return false, err
	}
	next := last.Height + 1
	if empty {
		next = 0
	}
	if next > tip {
		return false, nil
	}

	start := time.Now()
	raw, err := s.Source.Block(ctx, next)
	if err != nil {
		return false, fmt.Errorf("read block %d: %w", next, err)
	}
	// A baseline block may have no hash.
	if !empty && last.Hash != "" && raw.PrevHash != last.Hash {
		s.Log.Warn("reorg, dropping block", zap.Int("height", last.Height), zap.String("hash", last.Hash))
		s.Cache.Forget()
		return true, s.Ledger.RollbackBlock(ctx, last)
	}

	deltas := raw.Deltas()
	if err := s.fillBalances(ctx, raw, deltas); err != nil {
		return false, fmt.Errorf("balances of block %d: %w", next, err)
	}
	b := chain.Process(last, raw, deltas)
	if err := s.Ledger.SaveBlock(ctx, b, deltas); err != nil {
		return false, err
	}
	s.Log.Info("block stored", zap.Int("height", b.Height), zap.Int("behind", tip-next),
		zap.Int("txs", b.TxCount), zap.Duration("took", time.Since(start)))
	return true, nil
}

// fillBalances sets the balance before the block for each address.
func (s *Service) fillBalances(ctx context.Context, raw chain.RawBlock, deltas []chain.Delta) error {
	addrs := make([]string, len(deltas))
	for i, d := range deltas {
		addrs[i] = d.Address
	}
	known, err := s.Ledger.Balances(ctx, addrs)
	if err != nil {
		return err
	}
	first, _, err := s.Ledger.FirstBlock(ctx)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	// With history from genesis, an unknown address is a new one.
	complete := first == 0

	g, gctx := errgroup.WithContext(ctx)
	slots := make(chan struct{}, 64)
	for i := range deltas {
		d := &deltas[i]
		if v, ok := known[d.Address]; ok {
			d.Before = v
			continue
		}
		if complete {
			d.New = true
			continue
		}
		slots <- struct{}{}
		g.Go(func() error {
			defer func() { <-slots }()
			v, seen, err := s.Node.BalanceBefore(gctx, d.Address, raw.Time)
			d.Before, d.New = v, !seen
			return err
		})
	}
	return g.Wait()
}
