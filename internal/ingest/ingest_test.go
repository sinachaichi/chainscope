package ingest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/store"
)

var ctx = context.Background()

// fakeChain pays each coinbase to its own address.
type fakeChain struct {
	tip    int
	branch map[int]string
	asked  int
}

func (f *fakeChain) hash(h int) string {
	if h < 0 {
		return ""
	}
	return fmt.Sprintf("%d%s", h, f.branch[h])
}

func (f *fakeChain) Status(context.Context) (blockbook.Status, error) {
	var s blockbook.Status
	s.Blockbook.BestHeight = f.tip
	return s, nil
}

func (f *fakeChain) Block(_ context.Context, h int) (chain.RawBlock, error) {
	return chain.RawBlock{Height: h, Hash: f.hash(h), PrevHash: f.hash(h - 1),
		Time: time.Unix(int64(h)*600, 0), Price: decimal.New(1, 0),
		Txs: []chain.Tx{{Coinbase: true, Outputs: []chain.Output{{Address: "m" + f.hash(h), Value: 50e8}}}}}, nil
}

func (f *fakeChain) BalanceBefore(context.Context, string, time.Time) (chain.Sats, bool, error) {
	f.asked++
	return 5e8, true, nil
}

type memLedger struct{ blocks []chain.Block }

func (m *memLedger) FirstBlock(context.Context) (int, time.Time, error) {
	if len(m.blocks) == 0 {
		return 0, time.Time{}, store.ErrNotFound
	}
	return m.blocks[0].Height, m.blocks[0].Time, nil
}

func (m *memLedger) LastBlock(context.Context) (chain.Block, error) {
	if len(m.blocks) == 0 {
		return chain.Block{}, store.ErrNotFound
	}
	return m.blocks[len(m.blocks)-1], nil
}

func (m *memLedger) Balances(context.Context, []string) (map[string]chain.Sats, error) {
	return nil, nil
}

func (m *memLedger) SaveBlock(_ context.Context, b chain.Block, _ []chain.Delta) error {
	m.blocks = append(m.blocks, b)
	return nil
}

func (m *memLedger) RollbackBlock(context.Context, chain.Block) error {
	m.blocks = m.blocks[:len(m.blocks)-1]
	return nil
}

type noCache struct{}

func (noCache) Forget() {}

func service(f *fakeChain, l *memLedger) *Service {
	return &Service{Node: f, Source: f, Ledger: l, Cache: noCache{}, Confirmations: 1, Log: zap.NewNop()}
}

func drain(t *testing.T, s *Service) {
	t.Helper()
	for i := 0; i < 100; i++ {
		more, err := s.Step(ctx)
		require.NoError(t, err)
		if !more {
			return
		}
	}
	t.Fatal("sync never finished")
}

func TestSyncFromGenesis(t *testing.T) {
	f, l := &fakeChain{tip: 4}, &memLedger{}
	drain(t, service(f, l))
	require.Len(t, l.blocks, 4)
	last := l.blocks[3]
	assert.Equal(t, 3, last.Height)
	assert.Equal(t, int64(4), last.Cohorts.Counts[0])
	assert.Equal(t, 1, last.NewAddresses)
	assert.Equal(t, "200", last.RealizedCap.String())
	assert.Zero(t, f.asked)
}

func TestReorg(t *testing.T) {
	f, l := &fakeChain{tip: 4}, &memLedger{}
	s := service(f, l)
	drain(t, s)
	f.branch, f.tip = map[int]string{2: "b", 3: "b", 4: "b"}, 5
	drain(t, s)
	require.Len(t, l.blocks, 5)
	assert.Equal(t, "2b", l.blocks[2].Hash)
	assert.Equal(t, int64(5), l.blocks[4].Cohorts.Counts[0])
}

func TestBaselineAsksNode(t *testing.T) {
	f, l := &fakeChain{tip: 102}, &memLedger{blocks: []chain.Block{{Height: 100}}}
	drain(t, service(f, l))
	require.Len(t, l.blocks, 2)
	assert.Equal(t, 1, f.asked)
	assert.Zero(t, l.blocks[1].NewAddresses)
	// 5 BTC becomes 55 BTC, so the address stays in the 10+ class only once.
	assert.Equal(t, int64(1), l.blocks[1].Cohorts.Counts[4])
}
