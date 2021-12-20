// Package store keeps all state in PostgreSQL.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v4"
	"github.com/jackc/pgx/v4/pgxpool"

	"github.com/sinachaichi/chainscope/internal/metric"
)

// ErrNotFound means the row does not exist.
var ErrNotFound = errors.New("store: not found")

const migrateLock = 72616701

// Store is safe for concurrent use.
type Store struct {
	db    *pgxpool.Pool
	asset metric.Asset
}

// Open connects to the database.
func Open(ctx context.Context, url string) (*Store, error) {
	db, err := pgxpool.Connect(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return &Store{db: db, asset: metric.Bitcoin}, nil
}

// For returns a store for the series of another asset on the same connections.
func (s *Store) For(a metric.Asset) *Store { return &Store{db: s.db, asset: a} }

// Close releases the connections.
func (s *Store) Close() { s.db.Close() }

// Ping checks the connection.
func (s *Store) Ping(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `SELECT 1`)
	return err
}

// Migrate applies the pending migrations in one transaction.
func (s *Store) Migrate(ctx context.Context) (applied int, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(migrateLock)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version integer NOT NULL)`); err != nil {
			return err
		}
		var version int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM schema_version`).Scan(&version); err != nil {
			return err
		}
		for ; version < len(migrations); version++ {
			if _, err := tx.Exec(ctx, migrations[version]); err != nil {
				return fmt.Errorf("migration %d: %w", version+1, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_version VALUES ($1)`, version+1); err != nil {
				return err
			}
			applied++
		}
		return nil
	})
	return applied, err
}

func (s *Store) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
