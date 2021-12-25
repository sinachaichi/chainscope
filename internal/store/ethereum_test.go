package store

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
)

func ethBlock(h int, at time.Time) ethereum.Block {
	b := ethereum.Block{Height: h, Hash: "h", PrevHash: "p", Time: at, Price: dec("4000.5"),
		Volume: dec("1.000000000000000001"), Supply: dec("118000000.5"), BaseFee: dec("0.0000001"), TxCount: 3,
		Senders: []string{"a"}, Receivers: []string{"b"}, SenderCount: 1, ReceiverCount: 1, ActiveCount: 2}
	b.Cohorts.Move(decimal.Zero, dec("33.25"))
	return b
}

func TestEthereumRoundTripAndRollback(t *testing.T) {
	base := open(t)
	defer base.Close()
	s := base.Ethereum()
	_, err := s.LastBlock(ctx)
	require.True(t, errors.Is(err, ErrNotFound))

	at := time.Date(2021, 12, 18, 5, 30, 0, 0, time.UTC)
	want := ethBlock(1, at)
	require.NoError(t, s.SaveBlock(ctx, want, []ethereum.Delta{{Address: "a", After: dec("7.5")}}))
	got, err := s.LastBlock(ctx)
	require.NoError(t, err)
	assert.Equal(t, want.Volume.String(), got.Volume.String())
	assert.Equal(t, want.Cohorts.Counts, got.Cohorts.Counts)
	assert.Equal(t, "33.25", got.Cohorts.Supply[5].String())
	assert.Equal(t, want.Senders, got.Senders)
	assert.Equal(t, want.Time, got.Time)

	second := ethBlock(2, at.Add(13*time.Second))
	require.NoError(t, s.SaveBlock(ctx, second, []ethereum.Delta{
		{Address: "a", Before: dec("7.5"), After: dec("2"), Known: true},
		{Address: "b", Before: dec("1"), After: dec("6.5")}}))
	require.NoError(t, s.SaveBucket(ctx, metric.FrameHour, at.Truncate(time.Hour), nil))
	require.NoError(t, s.RollbackBlock(ctx, second))
	bal, err := s.Balances(ctx, []string{"a", "b"})
	require.NoError(t, err)
	require.Len(t, bal, 1)
	assert.Equal(t, "7.5", bal["a"].String())
	next, err := s.NextBucket(ctx, metric.FrameHour)
	require.NoError(t, err)
	assert.Equal(t, at.Truncate(time.Hour), next)
	assert.Equal(t, ErrDeepReorg, s.RollbackBlock(ctx, second))

	ps, err := s.BlockSeries(ctx, "active_address_count", Query{Limit: 5})
	require.NoError(t, err)
	require.Len(t, ps, 1)
	assert.Equal(t, "2", ps[0].Value.String())
	_, err = base.LastBlock(ctx)
	assert.True(t, errors.Is(err, ErrNotFound), "bitcoin has its own blocks")
}

// An older database must keep its bitcoin series.
func TestAssetMigrationKeepsSeries(t *testing.T) {
	s := open(t)
	defer s.Close()
	_, err := s.db.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	require.NoError(t, err)
	all := migrations
	defer func() { migrations = all }()
	migrations = all[:len(all)-2]
	_, err = s.Migrate(ctx)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `INSERT INTO series (frame, metric, time, value, source) VALUES ('day', 'price', now(), 5, 'node')`)
	require.NoError(t, err)
	migrations = all
	_, err = s.Migrate(ctx)
	require.NoError(t, err)
	ps, err := s.Series(ctx, metric.FrameDay, "price", Query{Limit: 5})
	require.NoError(t, err)
	assert.Len(t, ps, 1)
}
