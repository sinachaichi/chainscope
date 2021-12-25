package ingest

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/store"
)

// fakeEth pays 2 ether to the address "m" in every block.
type fakeEth struct{ fakeChain }

func (f *fakeEth) Block(_ context.Context, h int) (ethereum.RawBlock, error) {
	return ethereum.RawBlock{Height: h, Hash: f.hash(h), PrevHash: f.hash(h - 1),
		Time: time.Unix(int64(h)*13, 0), Touched: []string{"m"}}, nil
}

func (f *fakeEth) Balances(_ context.Context, addrs []string, h int) ([]decimal.Decimal, error) {
	out := make([]decimal.Decimal, len(addrs))
	for i := range out {
		out[i] = decimal.New(int64(2*h), 0)
	}
	return out, nil
}

func (f *fakeEth) Nonces(_ context.Context, addrs []string, _ int) ([]decimal.Decimal, error) {
	return make([]decimal.Decimal, len(addrs)), nil
}

type memEth struct {
	blocks   []ethereum.Block
	balances []map[string]decimal.Decimal
}

func (m *memEth) FirstBlock(context.Context) (int, time.Time, error) {
	return m.blocks[0].Height, m.blocks[0].Time, nil
}

func (m *memEth) LastBlock(context.Context) (ethereum.Block, error) {
	if len(m.blocks) == 0 {
		return ethereum.Block{}, store.ErrNotFound
	}
	return m.blocks[len(m.blocks)-1], nil
}

func (m *memEth) Balances(context.Context, []string) (map[string]decimal.Decimal, error) {
	if len(m.balances) == 0 {
		return nil, nil
	}
	return m.balances[len(m.balances)-1], nil
}

func (m *memEth) SaveBlock(_ context.Context, b ethereum.Block, ds []ethereum.Delta) error {
	next := map[string]decimal.Decimal{}
	for _, d := range ds {
		next[d.Address] = d.After
	}
	m.blocks, m.balances = append(m.blocks, b), append(m.balances, next)
	return nil
}

func (m *memEth) RollbackBlock(context.Context, ethereum.Block) error {
	m.blocks, m.balances = m.blocks[:len(m.blocks)-1], m.balances[:len(m.balances)-1]
	return nil
}

func drainEth(t *testing.T, f *fakeEth, m *memEth) {
	t.Helper()
	s := &Ethereum{Tip: f, Source: f, State: f, Ledger: m, Cache: noCache{}, Confirmations: 1, Log: zap.NewNop()}
	for i := 0; i < 100; i++ {
		more, err := s.Step(ctx)
		require.NoError(t, err)
		if !more {
			return
		}
	}
	t.Fatal("sync never finished")
}

func TestEthereumSyncAndReorg(t *testing.T) {
	f, m := &fakeEth{fakeChain{tip: 5}}, &memEth{}
	drainEth(t, f, m)
	require.Len(t, m.blocks, 5)
	assert.Equal(t, int64(1), m.blocks[4].Cohorts.Counts[0])
	assert.Equal(t, "8", m.blocks[4].Cohorts.Supply[4].String())

	f.branch, f.tip = map[int]string{3: "b", 4: "b", 5: "b"}, 6
	drainEth(t, f, m)
	require.Len(t, m.blocks, 6)
	assert.Equal(t, "3b", m.blocks[3].Hash)
	assert.Equal(t, "10", m.blocks[5].Cohorts.Supply[5].String())
}

func TestEthereumBaseline(t *testing.T) {
	start := ethereum.Block{Height: 10, Hash: "10"}
	start.Cohorts.Move(decimal.Zero, decimal.New(20, 0))
	f, m := &fakeEth{fakeChain{tip: 12}}, &memEth{blocks: []ethereum.Block{start}}
	drainEth(t, f, m)
	last := m.blocks[len(m.blocks)-1]
	assert.Equal(t, int64(1), last.Cohorts.Counts[0], "the baseline already has the address")
	assert.Equal(t, "22", last.Cohorts.Supply[5].String())
	assert.Zero(t, last.NewAddresses)
}
