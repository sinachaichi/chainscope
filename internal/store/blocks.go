package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v4"
	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
)

// UndoDepth is the longest reorg that can be rolled back.
const UndoDepth = 100

// ErrDeepReorg means the undo data of a block is gone.
var ErrDeepReorg = errors.New("store: reorg is deeper than the undo history")

var blockColumns = []string{
	"height", "hash", "prev_hash", "time", "interval_sec", "size", "difficulty", "price",
	"tx_count", "tx_volume", "large_tx_count", "large_tx_value", "fees", "reward", "issued", "supply",
	"senders", "receivers", "sender_count", "receiver_count", "active_count", "new_addresses",
	"realized_cap", "thermo_cap", "spent_sale", "spent_cost", "realized_profit", "realized_loss", "coin_days",
	"cohort_counts", "cohort_supply",
}

var (
	selectBlock = `SELECT ` + strings.Join(blockColumns, ", ") + ` FROM blocks `
	insertBlock = `INSERT INTO blocks (` + strings.Join(blockColumns, ", ") + `) VALUES (` + params(len(blockColumns)) + `)`
)

func params(n int) string {
	p := make([]string, n)
	for i := range p {
		p[i] = "$" + strconv.Itoa(i+1)
	}
	return strings.Join(p, ", ")
}

func blockValues(b chain.Block) []interface{} {
	supply := make([]int64, len(b.Cohorts.Supply))
	for i, v := range b.Cohorts.Supply {
		supply[i] = int64(v)
	}
	return []interface{}{
		b.Height, b.Hash, b.PrevHash, b.Time, b.Interval, b.Size, b.Difficulty, b.Price,
		b.TxCount, int64(b.TxVolume), b.LargeTxCount, int64(b.LargeTxValue),
		int64(b.Fees), int64(b.Reward), int64(b.Issued), int64(b.Supply),
		b.Senders, b.Receivers, b.SenderCount, b.ReceiverCount, b.ActiveCount, b.NewAddresses,
		b.RealizedCap, b.ThermoCap, b.SpentAtSale, b.SpentAtCost, b.RealizedProfit, b.RealizedLoss, b.CoinDays,
		b.Cohorts.Counts[:], supply,
	}
}

func scanBlock(row pgx.Row) (chain.Block, error) {
	var b chain.Block
	var volume, large, fees, reward, issued, total int64
	var counts, supply []int64
	err := row.Scan(
		&b.Height, &b.Hash, &b.PrevHash, &b.Time, &b.Interval, &b.Size, &b.Difficulty, &b.Price,
		&b.TxCount, &volume, &b.LargeTxCount, &large, &fees, &reward, &issued, &total,
		&b.Senders, &b.Receivers, &b.SenderCount, &b.ReceiverCount, &b.ActiveCount, &b.NewAddresses,
		&b.RealizedCap, &b.ThermoCap, &b.SpentAtSale, &b.SpentAtCost, &b.RealizedProfit, &b.RealizedLoss, &b.CoinDays,
		&counts, &supply,
	)
	if err != nil {
		return chain.Block{}, notFound(err)
	}
	b.Time = b.Time.UTC()
	b.TxVolume, b.LargeTxValue, b.Fees = chain.Sats(volume), chain.Sats(large), chain.Sats(fees)
	b.Reward, b.Issued, b.Supply = chain.Sats(reward), chain.Sats(issued), chain.Sats(total)
	copy(b.Cohorts.Counts[:], counts)
	for i := range b.Cohorts.Supply {
		if i < len(supply) {
			b.Cohorts.Supply[i] = chain.Sats(supply[i])
		}
	}
	return b, nil
}

// LastBlock returns the highest stored block.
func (s *Store) LastBlock(ctx context.Context) (chain.Block, error) {
	return scanBlock(s.db.QueryRow(ctx, selectBlock+`ORDER BY height DESC LIMIT 1`))
}

// Block returns the block at height.
func (s *Store) Block(ctx context.Context, height int) (chain.Block, error) {
	return scanBlock(s.db.QueryRow(ctx, selectBlock+`WHERE height = $1`, height))
}

// BlockBefore returns the last block mined before t.
func (s *Store) BlockBefore(ctx context.Context, t time.Time) (chain.Block, error) {
	return scanBlock(s.db.QueryRow(ctx, selectBlock+`WHERE time < $1 ORDER BY time DESC, height DESC LIMIT 1`, t))
}

// BlocksBetween returns the blocks with from <= time < to in height order.
func (s *Store) BlocksBetween(ctx context.Context, from, to time.Time) ([]chain.Block, error) {
	return s.blocks(ctx, `WHERE time >= $1 AND time < $2 ORDER BY height`, from, to)
}

func (s *Store) blocks(ctx context.Context, where string, args ...interface{}) ([]chain.Block, error) {
	rows, err := s.db.Query(ctx, selectBlock+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chain.Block
	for rows.Next() {
		b, err := scanBlock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// FirstBlock returns the height and time of the lowest stored block.
func (s *Store) FirstBlock(ctx context.Context) (height int, t time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT height, time FROM blocks ORDER BY height LIMIT 1`).Scan(&height, &t)
	return height, t.UTC(), notFound(err)
}

// BlockPrice returns the stored price of a block.
func (s *Store) BlockPrice(ctx context.Context, height int) (decimal.Decimal, error) {
	var p decimal.Decimal
	err := s.db.QueryRow(ctx, `SELECT price FROM blocks WHERE height = $1`, height).Scan(&p)
	return p, notFound(err)
}

// Balances returns the known balances of the given addresses.
func (s *Store) Balances(ctx context.Context, addrs []string) (map[string]chain.Sats, error) {
	rows, err := s.db.Query(ctx, `SELECT address, balance FROM addresses WHERE address = ANY($1)`, addrs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]chain.Sats, len(addrs))
	for rows.Next() {
		var a string
		var v int64
		if err := rows.Scan(&a, &v); err != nil {
			return nil, err
		}
		out[a] = chain.Sats(v)
	}
	return out, rows.Err()
}

// SaveBaseline stores a starting block without address changes.
func (s *Store) SaveBaseline(ctx context.Context, b chain.Block) error {
	_, err := s.db.Exec(ctx, insertBlock, blockValues(b)...)
	return err
}

// SaveBlock stores a block with its address changes in one transaction.
func (s *Store) SaveBlock(ctx context.Context, b chain.Block, deltas []chain.Delta) error {
	addrs := make([]string, len(deltas))
	after := make([]int64, len(deltas))
	changes := make([]int64, len(deltas))
	created := make([]bool, len(deltas))
	for i, d := range deltas {
		addrs[i], changes[i], created[i] = d.Address, int64(d.Change), d.New
		after[i] = int64(d.Before + d.Change)
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, insertBlock, blockValues(b)...); err != nil {
			return fmt.Errorf("insert block %d: %w", b.Height, err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO addresses (address, balance, first_height)
			SELECT a, v, CASE WHEN n THEN $4::integer END
			FROM unnest($1::text[], $2::bigint[], $3::boolean[]) AS t (a, v, n)
			ON CONFLICT (address) DO UPDATE SET balance = excluded.balance`,
			addrs, after, created, b.Height); err != nil {
			return fmt.Errorf("update addresses: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO block_undo VALUES ($1, $2, $3, $4)`,
			b.Height, addrs, changes, created); err != nil {
			return fmt.Errorf("insert undo: %w", err)
		}
		_, err := tx.Exec(ctx, `DELETE FROM block_undo WHERE height <= $1`, b.Height-UndoDepth)
		return err
	})
}

// RollbackBlock undoes the highest block and reopens the buckets that used it.
func (s *Store) RollbackBlock(ctx context.Context, b chain.Block) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE addresses SET balance = balance - u.change
			FROM (SELECT unnest(addresses) AS address, unnest(changes) AS change
			      FROM block_undo WHERE height = $1) u
			WHERE addresses.address = u.address`, b.Height)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrDeepReorg
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM addresses USING (SELECT unnest(addresses) AS address, unnest(created) AS created
			                             FROM block_undo WHERE height = $1) u
			WHERE addresses.address = u.address AND u.created`, b.Height); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM blocks WHERE height = $1`, b.Height); err != nil {
			return err
		}
		for _, f := range metric.Rolled {
			if _, err := tx.Exec(ctx, `UPDATE rollup_state SET next_time = least(next_time, $2) WHERE frame = $1`,
				string(f), f.Start(b.Time)); err != nil {
				return err
			}
		}
		return nil
	})
}

// PruneAddressLists drops the address lists of blocks older than t.
func (s *Store) PruneAddressLists(ctx context.Context, t time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE blocks SET senders = NULL, receivers = NULL
		WHERE time < $1 AND senders IS NOT NULL
		  AND height <= (SELECT max(height) FROM blocks) - $2::integer`, t, UndoDepth)
	return tag.RowsAffected(), err
}
