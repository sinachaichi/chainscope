package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
)

var ctx = context.Background()

// open needs TEST_DATABASE_URL and clears that database.
func open(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	s, err := Open(ctx, url)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	require.NoError(t, err)
	n, err := s.Migrate(ctx)
	require.NoError(t, err)
	require.Equal(t, len(migrations), n)
	return s
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func block(h int, at time.Time) chain.Block {
	b := chain.Block{Height: h, Hash: "h", PrevHash: "p", Time: at, Price: dec("61234.56"),
		Difficulty: dec("20082460130830.84"), TxCount: 1, TxVolume: 5e8, Reward: 5e8, Supply: 9e8,
		Senders: []string{"a"}, Receivers: []string{"b"}, SenderCount: 1, ReceiverCount: 1, ActiveCount: 2,
		RealizedCap: dec("123.456")}
	b.Cohorts.Move(0, 5e8)
	return b
}

func TestMigrateTwice(t *testing.T) {
	s := open(t)
	defer s.Close()
	n, err := s.Migrate(ctx)
	require.NoError(t, err)
	assert.Zero(t, n)
}

func TestBlockRoundTripAndRollback(t *testing.T) {
	s := open(t)
	defer s.Close()
	_, err := s.LastBlock(ctx)
	require.True(t, errors.Is(err, ErrNotFound))

	at := time.Date(2021, 10, 18, 5, 30, 0, 0, time.UTC)
	want := block(1, at)
	require.NoError(t, s.SaveBlock(ctx, want, []chain.Delta{{Address: "a", Change: 7, New: true}}))
	got, err := s.LastBlock(ctx)
	require.NoError(t, err)
	assert.True(t, want.Price.Equal(got.Price))
	assert.True(t, want.Difficulty.Equal(got.Difficulty))
	assert.Equal(t, want.Cohorts, got.Cohorts)
	assert.Equal(t, want.Senders, got.Senders)
	assert.Equal(t, want.Time, got.Time)

	second := block(2, at.Add(time.Minute))
	require.NoError(t, s.SaveBlock(ctx, second, []chain.Delta{
		{Address: "a", Before: 7, Change: -3}, {Address: "b", Change: 3, New: true}}))
	require.NoError(t, s.SaveBucket(ctx, metric.FrameHour, at.Truncate(time.Hour), nil))

	require.NoError(t, s.RollbackBlock(ctx, second))
	bal, err := s.Balances(ctx, []string{"a", "b"})
	require.NoError(t, err)
	assert.Equal(t, map[string]chain.Sats{"a": 7}, bal)
	next, err := s.NextBucket(ctx, metric.FrameHour)
	require.NoError(t, err)
	assert.Equal(t, at.Truncate(time.Hour), next)
	assert.Equal(t, ErrDeepReorg, s.RollbackBlock(ctx, second))
}

func TestSeries(t *testing.T) {
	s := open(t)
	defer s.Close()
	day := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, s.SaveBucket(ctx, metric.FrameDay, day, []Upsert{{"price", dec("1.5")}}))
	n, err := s.Import(ctx, metric.FrameDay, "price", "csv", []Point{
		{day, dec("9")}, {day.AddDate(0, 0, 1), dec("2.5")}, {day.AddDate(0, 0, 2), dec("3.5")}})
	require.NoError(t, err)
	assert.EqualValues(t, 2, n, "node values must not be replaced")

	ps, err := s.Series(ctx, metric.FrameDay, "price", Query{Before: day.AddDate(0, 0, 1), Limit: 10, Desc: true})
	require.NoError(t, err)
	require.Len(t, ps, 2)
	assert.Equal(t, "2.5", ps[0].Value.String())
	assert.Equal(t, "1.5", ps[1].Value.String())

	other, err := s.For(metric.Ethereum).Series(ctx, metric.FrameDay, "price", Query{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, other, "assets must not share series")

	avg, count, err := s.Average(ctx, metric.FrameDay, "price", day, day.AddDate(0, 0, 3))
	require.NoError(t, err)
	assert.EqualValues(t, 3, count)
	assert.True(t, dec("2.5").Equal(avg))
}

func TestBlockSeriesAfterPrune(t *testing.T) {
	s := open(t)
	defer s.Close()
	at := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, s.SaveBaseline(ctx, block(1, at)))
	require.NoError(t, s.SaveBaseline(ctx, block(1+UndoDepth, at.AddDate(0, 0, 1))))
	n, err := s.PruneAddressLists(ctx, at.AddDate(0, 0, 9))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	ps, err := s.BlockSeries(ctx, "active_address_count", Query{Limit: 10})
	require.NoError(t, err)
	require.Len(t, ps, 2)
	assert.Equal(t, "2", ps[0].Value.String())
}
