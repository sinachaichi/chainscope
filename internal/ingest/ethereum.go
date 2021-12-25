package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/store"
)

// EthereumSource returns Ethereum blocks.
type EthereumSource interface {
	Block(ctx context.Context, height int) (ethereum.RawBlock, error)
}

// EthereumState reads account state after a block.
type EthereumState interface {
	Balances(ctx context.Context, addrs []string, height int) ([]decimal.Decimal, error)
	Nonces(ctx context.Context, addrs []string, height int) ([]decimal.Decimal, error)
}

// EthereumLedger is the stored chain state.
type EthereumLedger interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
	LastBlock(ctx context.Context) (ethereum.Block, error)
	Balances(ctx context.Context, addrs []string) (map[string]decimal.Decimal, error)
	SaveBlock(ctx context.Context, b ethereum.Block, deltas []ethereum.Delta) error
	RollbackBlock(ctx context.Context, b ethereum.Block) error
}

// Tip reports the best block of the node.
type Tip interface {
	Status(ctx context.Context) (blockbook.Status, error)
}

// Ethereum adds one Ethereum block at a time.
type Ethereum struct {
	Tip           Tip
	Source        EthereumSource
	State         EthereumState
	Ledger        EthereumLedger
	Cache         Cache
	Confirmations int
	Log           *zap.Logger
}

// Step stores the next block or undoes a stale one.
// It returns false when there is nothing to do.
func (s *Ethereum) Step(ctx context.Context) (bool, error) {
	status, err := s.Tip.Status(ctx)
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
	if !empty && raw.PrevHash != last.Hash {
		s.Log.Warn("reorg, dropping block", zap.Int("height", last.Height), zap.String("hash", last.Hash))
		s.Cache.Forget()
		return true, s.Ledger.RollbackBlock(ctx, last)
	}
	deltas, err := s.deltas(ctx, raw)
	if err != nil {
		return false, fmt.Errorf("balances of block %d: %w", next, err)
	}
	b := ethereum.Process(last, raw, deltas)
	if err := s.Ledger.SaveBlock(ctx, b, deltas); err != nil {
		return false, err
	}
	s.Log.Info("block stored", zap.Int("height", b.Height), zap.Int("behind", tip-next),
		zap.Int("txs", b.TxCount), zap.Duration("took", time.Since(start)))
	return true, nil
}

// deltas reads the real balances from the node, so an address that got an
// unseen internal transfer is corrected the next time it is active.
func (s *Ethereum) deltas(ctx context.Context, raw ethereum.RawBlock) ([]ethereum.Delta, error) {
	known, err := s.Ledger.Balances(ctx, raw.Touched)
	if err != nil {
		return nil, err
	}
	after, err := s.State.Balances(ctx, raw.Touched, raw.Height)
	if err != nil {
		return nil, err
	}
	out := make([]ethereum.Delta, len(raw.Touched))
	var unknown []string
	var at []int
	for i, a := range raw.Touched {
		before, ok := known[a]
		out[i] = ethereum.Delta{Address: a, Before: before, After: after[i], Known: ok}
		if !ok {
			unknown, at = append(unknown, a), append(at, i)
		}
	}
	if len(unknown) == 0 || raw.Height == 0 {
		return out, nil
	}
	before, err := s.State.Balances(ctx, unknown, raw.Height-1)
	if err != nil {
		return nil, err
	}
	nonces, err := s.State.Nonces(ctx, unknown, raw.Height-1)
	if err != nil {
		return nil, err
	}
	first, _, err := s.Ledger.FirstBlock(ctx)
	if err != nil {
		return nil, err
	}
	for i, j := range at {
		out[j].New = before[i].IsZero() && nonces[i].IsZero()
		// A baseline already counts old addresses. A sync from genesis does not.
		if first > 0 {
			out[j].Before = before[i]
		}
	}
	return out, nil
}
