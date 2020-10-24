package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"

	"github.com/jackc/pgx/v4"
)

// CreateKey makes a new API key. Only its hash is stored.
func (s *Store) CreateKey(ctx context.Context, name string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	key := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(key))
	_, err := s.db.Exec(ctx, `INSERT INTO api_keys (name, key_hash) VALUES ($1, $2)`, name, sum[:])
	return key, err
}

// RevokeKeys disables every key with this name.
func (s *Store) RevokeKeys(ctx context.Context, name string) (int64, error) {
	tag, err := s.db.Exec(ctx, `UPDATE api_keys SET revoked_at = now() WHERE name = $1 AND revoked_at IS NULL`, name)
	return tag.RowsAffected(), err
}

// ValidKey reports whether a key exists and is active.
func (s *Store) ValidKey(ctx context.Context, key string) (bool, error) {
	sum := sha256.Sum256([]byte(key))
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM api_keys WHERE key_hash = $1 AND revoked_at IS NULL)`,
		sum[:]).Scan(&ok)
	return ok, err
}

// ReplaceTags swaps the whole list of tagged wallets.
func (s *Store) ReplaceTags(ctx context.Context, tags map[string]string) error {
	addrs, names := make([]string, 0, len(tags)), make([]string, 0, len(tags))
	for a, t := range tags {
		addrs, names = append(addrs, a), append(names, t)
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM wallet_tags`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO wallet_tags SELECT * FROM unnest($1::text[], $2::text[])`, addrs, names)
		return err
	})
}

// Tags returns the tags of the known addresses.
func (s *Store) Tags(ctx context.Context, addrs []string) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `SELECT address, tag FROM wallet_tags WHERE address = ANY($1)`, addrs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var a, t string
		if err := rows.Scan(&a, &t); err != nil {
			return nil, err
		}
		out[a] = t
	}
	return out, rows.Err()
}
