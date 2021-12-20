package rollup

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

type memStore struct {
	blocks []chain.Block
	next   map[metric.Frame]time.Time
	saved  map[metric.Frame]map[time.Time]map[string]string
	avg    decimal.Decimal
	avgN   int64
	pruned time.Time
}

func (m *memStore) FirstBlock(context.Context) (int, time.Time, error) {
	return m.blocks[0].Height, m.blocks[0].Time, nil
}

func (m *memStore) LastBlock(context.Context) (chain.Block, error) {
	if len(m.blocks) == 0 {
		return chain.Block{}, store.ErrNotFound
	}
	return m.blocks[len(m.blocks)-1], nil
}

func (m *memStore) BlockBefore(_ context.Context, t time.Time) (chain.Block, error) {
	for i := len(m.blocks) - 1; i >= 0; i-- {
		if m.blocks[i].Time.Before(t) {
			return m.blocks[i], nil
		}
	}
	return chain.Block{}, store.ErrNotFound
}

func (m *memStore) BlocksBetween(_ context.Context, from, to time.Time) ([]chain.Block, error) {
	var out []chain.Block
	for _, b := range m.blocks {
		if !b.Time.Before(from) && b.Time.Before(to) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memStore) NextBucket(_ context.Context, f metric.Frame) (time.Time, error) {
	if t, ok := m.next[f]; ok {
		return t, nil
	}
	return time.Time{}, store.ErrNotFound
}

func (m *memStore) SaveBucket(_ context.Context, f metric.Frame, at time.Time, vs []store.Upsert) error {
	if m.saved[f] == nil {
		m.saved[f] = map[time.Time]map[string]string{}
	}
	m.saved[f][at] = map[string]string{}
	for _, v := range vs {
		m.saved[f][at][v.Metric] = v.Value.String()
	}
	m.next[f] = at.Add(f.Length())
	return nil
}

func (m *memStore) Average(context.Context, metric.Frame, string, time.Time, time.Time) (decimal.Decimal, int64, error) {
	return m.avg, m.avgN, nil
}

func (m *memStore) PruneAddressLists(_ context.Context, t time.Time) (int64, error) {
	m.pruned = t
	return 0, nil
}

func run(t *testing.T, m *memStore) {
	t.Helper()
	m.next = map[metric.Frame]time.Time{}
	m.saved = map[metric.Frame]map[time.Time]map[string]string{}
	require.NoError(t, (&Runner{Store: m, Chain: Bitcoin{m}, Lag: time.Hour, Log: zap.NewNop()}).Run(context.Background()))
}

var day = time.Date(2021, 10, 18, 0, 0, 0, 0, time.UTC)

func at(h, m int) time.Time {
	return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

func TestBucketsDoNotOverlap(t *testing.T) {
	one := decimal.New(1, 0)
	m := &memStore{blocks: []chain.Block{
		{Height: 0, Time: at(0, 0), TxCount: 1, Price: one},
		{Height: 1, Time: at(0, 59), TxCount: 2, Price: one},
		{Height: 2, Time: at(1, 0), TxCount: 4, Price: one},
		{Height: 3, Time: at(4, 0), TxCount: 8, Price: one},
	}}
	run(t, m)
	hours := m.saved[metric.FrameHour]
	assert.Len(t, hours, 3, "the lag keeps the hour before the last block open")
	assert.Equal(t, "3", hours[at(0, 0)]["tx_count"])
	assert.Equal(t, "4", hours[at(1, 0)]["tx_count"])
	assert.Equal(t, "0", hours[at(2, 0)]["tx_count"])
	assert.Equal(t, "1", hours[at(2, 0)]["price"], "an empty bucket keeps the last state")
	assert.Empty(t, m.saved[metric.FrameDay])
}

func TestBaselineSkipsPartialBucket(t *testing.T) {
	m := &memStore{blocks: []chain.Block{{Height: 9, Time: at(0, 30)}, {Height: 10, Time: at(3, 0)}}}
	run(t, m)
	_, ok := m.saved[metric.FrameHour][at(0, 0)]
	assert.False(t, ok)
	assert.Len(t, m.saved[metric.FrameHour], 1)
}

func TestPuell(t *testing.T) {
	m := &memStore{avg: decimal.New(100, 0), avgN: 364, blocks: []chain.Block{
		{Height: 0, Time: at(1, 0), Issued: 100e8, Price: decimal.New(1, 0)}, {Height: 1, Time: at(26, 0)}}}
	run(t, m)
	assert.Equal(t, "1", m.saved[metric.FrameDay][day][metric.Puell])
	assert.Equal(t, day.AddDate(0, 0, 1), m.pruned)

	m.avgN = 10
	run(t, m)
	assert.NotContains(t, m.saved[metric.FrameDay][day], metric.Puell)
}

func TestNoBlocks(t *testing.T) { run(t, &memStore{}) }
