package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v4"
	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
)

// Ethereum keeps the Ethereum chain state next to its series.
type Ethereum struct{ *Store }

// Ethereum returns the Ethereum store on the same connections.
func (s *Store) Ethereum() *Ethereum { return &Ethereum{s.For(metric.Ethereum)} }

var ethColumns = []string{
	"height", "hash", "prev_hash", "time", "interval_sec", "size", "difficulty", "price",
	"tx_count", "failed_txs", "creations", "token_transfers", "volume", "large_tx_count", "large_tx_value",
	"gas_used", "gas_limit", "base_fee", "fees", "burned", "issued", "uncles", "supply",
	"senders", "receivers", "sender_count", "receiver_count", "active_count", "new_addresses",
	"thermo_cap", "cohort_counts", "cohort_supply",
}

var (
	selectEth = `SELECT ` + strings.Join(ethColumns, ", ") + `::text[] FROM eth_blocks `
	insertEth = `INSERT INTO eth_blocks (` + strings.Join(ethColumns, ", ") + `) VALUES (` +
		params(len(ethColumns)) + `::text[]::numeric[])`
)

func ethValues(b ethereum.Block) []interface{} {
	return []interface{}{
		b.Height, b.Hash, b.PrevHash, b.Time, b.Interval, b.Size, b.Difficulty, b.Price,
		b.TxCount, b.FailedTxs, b.Creations, b.TokenTransfers, b.Volume, b.LargeTxCount, b.LargeTxValue,
		b.GasUsed, b.GasLimit, b.BaseFee, b.Fees, b.Burned, b.Issued, b.Uncles, b.Supply,
		b.Senders, b.Receivers, b.SenderCount, b.ReceiverCount, b.ActiveCount, b.NewAddresses,
		b.ThermoCap, b.Cohorts.Counts[:], texts(b.Cohorts.Supply[:]),
	}
}

func scanEth(row pgx.Row) (ethereum.Block, error) {
	var b ethereum.Block
	var counts []int64
	var supply []string
	err := row.Scan(
		&b.Height, &b.Hash, &b.PrevHash, &b.Time, &b.Interval, &b.Size, &b.Difficulty, &b.Price,
		&b.TxCount, &b.FailedTxs, &b.Creations, &b.TokenTransfers, &b.Volume, &b.LargeTxCount, &b.LargeTxValue,
		&b.GasUsed, &b.GasLimit, &b.BaseFee, &b.Fees, &b.Burned, &b.Issued, &b.Uncles, &b.Supply,
		&b.Senders, &b.Receivers, &b.SenderCount, &b.ReceiverCount, &b.ActiveCount, &b.NewAddresses,
		&b.ThermoCap, &counts, &supply,
	)
	if err != nil {
		return ethereum.Block{}, notFound(err)
	}
	b.Time = b.Time.UTC()
	copy(b.Cohorts.Counts[:], counts)
	for i := range b.Cohorts.Supply {
		if i < len(supply) {
			if b.Cohorts.Supply[i], err = decimal.NewFromString(supply[i]); err != nil {
				return ethereum.Block{}, err
			}
		}
	}
	return b, nil
}

func texts(vs []decimal.Decimal) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.String()
	}
	return out
}

// LastBlock returns the highest stored block.
func (s *Ethereum) LastBlock(ctx context.Context) (ethereum.Block, error) {
	return scanEth(s.db.QueryRow(ctx, selectEth+`ORDER BY height DESC LIMIT 1`))
}

// BlockBefore returns the last block mined before t.
func (s *Ethereum) BlockBefore(ctx context.Context, t time.Time) (ethereum.Block, error) {
	return scanEth(s.db.QueryRow(ctx, selectEth+`WHERE time < $1 ORDER BY time DESC, height DESC LIMIT 1`, t))
}

// BlocksBetween returns the blocks with from <= time < to in height order.
func (s *Ethereum) BlocksBetween(ctx context.Context, from, to time.Time) ([]ethereum.Block, error) {
	return s.blocks(ctx, `WHERE time >= $1 AND time < $2 ORDER BY height`, from, to)
}

func (s *Ethereum) blocks(ctx context.Context, where string, args ...interface{}) ([]ethereum.Block, error) {
	rows, err := s.db.Query(ctx, selectEth+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ethereum.Block
	for rows.Next() {
		b, err := scanEth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// FirstBlock returns the height and time of the lowest stored block.
func (s *Ethereum) FirstBlock(ctx context.Context) (height int, t time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT height, time FROM eth_blocks ORDER BY height LIMIT 1`).Scan(&height, &t)
	return height, t.UTC(), notFound(err)
}

// BlockPrice returns the stored price of a block.
func (s *Ethereum) BlockPrice(ctx context.Context, height int) (decimal.Decimal, error) {
	var p decimal.Decimal
	err := s.db.QueryRow(ctx, `SELECT price FROM eth_blocks WHERE height = $1`, height).Scan(&p)
	return p, notFound(err)
}

// BlockSeries computes a metric with one point per block.
func (s *Ethereum) BlockSeries(ctx context.Context, name string, q Query) ([]Point, error) {
	where, args := q.sql()
	blocks, err := s.blocks(ctx, `WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []Point{}
	for i := range blocks {
		if v, ok := ethereum.Value(name, ethereum.NewWindow(0, ethereum.Block{}, blocks[i:i+1])); ok {
			out = append(out, Point{Time: blocks[i].Time, Value: v})
		}
	}
	return out, nil
}

// Balances returns the known balances of the given addresses.
func (s *Ethereum) Balances(ctx context.Context, addrs []string) (map[string]decimal.Decimal, error) {
	rows, err := s.db.Query(ctx, `SELECT address, balance FROM eth_addresses WHERE address = ANY($1)`, addrs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]decimal.Decimal, len(addrs))
	for rows.Next() {
		var a string
		var v decimal.Decimal
		if err := rows.Scan(&a, &v); err != nil {
			return nil, err
		}
		out[a] = v
	}
	return out, rows.Err()
}

// SaveBaseline stores a starting block without address changes.
func (s *Ethereum) SaveBaseline(ctx context.Context, b ethereum.Block) error {
	_, err := s.db.Exec(ctx, insertEth, ethValues(b)...)
	return err
}

// SaveBlock stores a block with its address changes in one transaction.
func (s *Ethereum) SaveBlock(ctx context.Context, b ethereum.Block, deltas []ethereum.Delta) error {
	addrs, known := make([]string, len(deltas)), make([]bool, len(deltas))
	before, after := make([]decimal.Decimal, len(deltas)), make([]decimal.Decimal, len(deltas))
	for i, d := range deltas {
		addrs[i], known[i], before[i], after[i] = d.Address, d.Known, d.Before, d.After
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, insertEth, ethValues(b)...); err != nil {
			return fmt.Errorf("insert block %d: %w", b.Height, err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO eth_addresses (address, balance)
			SELECT a, v::numeric FROM unnest($1::text[], $2::text[]) AS t (a, v)
			ON CONFLICT (address) DO UPDATE SET balance = excluded.balance`, addrs, texts(after)); err != nil {
			return fmt.Errorf("update addresses: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO eth_block_undo VALUES ($1, $2, $3::text[]::numeric[], $4)`,
			b.Height, addrs, texts(before), known); err != nil {
			return fmt.Errorf("insert undo: %w", err)
		}
		_, err := tx.Exec(ctx, `DELETE FROM eth_block_undo WHERE height <= $1`, b.Height-UndoDepth)
		return err
	})
}

// RollbackBlock undoes the highest block and reopens the buckets that used it.
func (s *Ethereum) RollbackBlock(ctx context.Context, b ethereum.Block) error {
	const undo = `(SELECT unnest(addresses) AS address, unnest(balances) AS balance, unnest(known) AS known
		FROM eth_block_undo WHERE height = $1) u`
	return s.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM eth_block_undo WHERE height = $1)`,
			b.Height).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrDeepReorg
		}
		for _, q := range []string{
			`UPDATE eth_addresses a SET balance = u.balance FROM ` + undo + ` WHERE a.address = u.address AND u.known`,
			`DELETE FROM eth_addresses a USING ` + undo + ` WHERE a.address = u.address AND NOT u.known`,
			`DELETE FROM eth_blocks WHERE height = $1`,
		} {
			if _, err := tx.Exec(ctx, q, b.Height); err != nil {
				return err
			}
		}
		return s.reopenBuckets(ctx, tx, b.Time)
	})
}

// PruneAddressLists drops the address lists of blocks older than t.
func (s *Ethereum) PruneAddressLists(ctx context.Context, t time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE eth_blocks SET senders = NULL, receivers = NULL
		WHERE time < $1 AND senders IS NOT NULL
		  AND height <= (SELECT max(height) FROM eth_blocks) - $2::integer`, t, UndoDepth)
	return tag.RowsAffected(), err
}
