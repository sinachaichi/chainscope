package rollup

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

type memEth struct{ blocks []ethereum.Block }

func (m memEth) FirstBlock(context.Context) (int, time.Time, error) {
	return m.blocks[0].Height, m.blocks[0].Time, nil
}

func (m memEth) LastBlock(context.Context) (ethereum.Block, error) {
	return m.blocks[len(m.blocks)-1], nil
}

func (m memEth) BlockBefore(context.Context, time.Time) (ethereum.Block, error) {
	return ethereum.Block{}, store.ErrNotFound
}

func (m memEth) BlocksBetween(_ context.Context, from, to time.Time) ([]ethereum.Block, error) {
	var out []ethereum.Block
	for _, b := range m.blocks {
		if !b.Time.Before(from) && b.Time.Before(to) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m memEth) PruneAddressLists(context.Context, time.Time) (int64, error) { return 0, nil }

func TestEthereumStartsAtFirstMinedDay(t *testing.T) {
	out := &memStore{next: map[metric.Frame]time.Time{}, saved: map[metric.Frame]map[time.Time]map[string]string{}}
	in := memEth{[]ethereum.Block{{Time: time.Unix(0, 0)}, {Height: 1, Time: genesis.Add(15 * time.Hour), TxCount: 2},
		{Height: 2, Time: genesis.Add(26 * time.Hour)}}}
	r := &Runner{Store: out, Chain: Ethereum{in}, Lag: time.Hour, Log: zap.NewNop()}
	require.NoError(t, r.Run(context.Background()))
	require.Len(t, out.saved[metric.FrameDay], 1)
	assert.Equal(t, "2", out.saved[metric.FrameDay][genesis]["tx_count"])
	assert.Len(t, out.saved[metric.FrameHour], 25)
}
