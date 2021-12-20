package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v4"
	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
)

// SourceNode marks values computed from the chain. Others are imported.
const SourceNode = "node"

// Point is one value of a series.
type Point struct {
	Time  time.Time       `json:"time"`
	Value decimal.Decimal `json:"value"`
}

// Query selects a range of a series. Zero times are open ends, both ends are inclusive.
type Query struct {
	After, Before time.Time
	Desc          bool
	Limit         int
}

func (q Query) sql() (string, []interface{}) {
	order := "ASC"
	if q.Desc {
		order = "DESC"
	}
	var after, before *time.Time
	if !q.After.IsZero() {
		after = &q.After
	}
	if !q.Before.IsZero() {
		before = &q.Before
	}
	return `($1::timestamptz IS NULL OR time >= $1) AND ($2::timestamptz IS NULL OR time <= $2)
		ORDER BY time ` + order + ` LIMIT $3`, []interface{}{after, before, q.Limit}
}

// Series reads a stored series.
func (s *Store) Series(ctx context.Context, f metric.Frame, name string, q Query) ([]Point, error) {
	where, args := q.sql()
	rows, err := s.db.Query(ctx, `SELECT time, value FROM series WHERE frame = $4 AND metric = $5 AND asset = $6 AND `+where,
		append(args, string(f), name, string(s.asset))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Time, &p.Value); err != nil {
			return nil, err
		}
		p.Time = p.Time.UTC()
		out = append(out, p)
	}
	return out, rows.Err()
}

// BlockSeries computes a metric with one point per block.
func (s *Store) BlockSeries(ctx context.Context, name string, q Query) ([]Point, error) {
	m, ok := metric.Find(name)
	if !ok {
		return nil, ErrNotFound
	}
	where, args := q.sql()
	blocks, err := s.blocks(ctx, `WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []Point{}
	for i := range blocks {
		if v, ok := m.Value(metric.NewWindow(0, chain.Block{}, blocks[i:i+1])); ok {
			out = append(out, Point{Time: blocks[i].Time, Value: v})
		}
	}
	return out, nil
}

// Average is the mean of a series for from <= time < to.
func (s *Store) Average(ctx context.Context, f metric.Frame, name string, from, to time.Time) (decimal.Decimal, int64, error) {
	var avg decimal.Decimal
	var n int64
	err := s.db.QueryRow(ctx, `SELECT coalesce(avg(value), 0), count(*) FROM series
		WHERE frame = $1 AND metric = $2 AND time >= $3 AND time < $4 AND asset = $5`, string(f), name, from, to, string(s.asset)).Scan(&avg, &n)
	return avg, n, err
}

// Upsert is one computed value to store.
type Upsert struct {
	Metric string
	Value  decimal.Decimal
}

// SaveBucket replaces every value of a bucket and moves the frame forward.
func (s *Store) SaveBucket(ctx context.Context, f metric.Frame, at time.Time, values []Upsert) error {
	names, vals := make([]string, len(values)), make([]string, len(values))
	for i, v := range values {
		names[i], vals[i] = v.Metric, v.Value.String()
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO series (asset, frame, metric, time, value, source)
			SELECT $6, $1, m, $2, v::numeric, $5 FROM unnest($3::text[], $4::text[]) AS t (m, v)
			ON CONFLICT (asset, frame, metric, time) DO UPDATE SET value = excluded.value, source = excluded.source`,
			string(f), at, names, vals, SourceNode, string(s.asset)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rollup_state (asset, frame, next_time) VALUES ($3, $1, $2)
			ON CONFLICT (asset, frame) DO UPDATE SET next_time = excluded.next_time`, string(f), at.Add(f.Length()), string(s.asset))
		return err
	})
}

// NextBucket returns the next bucket to compute for a frame.
func (s *Store) NextBucket(ctx context.Context, f metric.Frame) (time.Time, error) {
	var t time.Time
	err := s.db.QueryRow(ctx, `SELECT next_time FROM rollup_state WHERE frame = $1 AND asset = $2`,
		string(f), string(s.asset)).Scan(&t)
	return t.UTC(), notFound(err)
}

// reopenBuckets makes the buckets that hold t be computed again.
func (s *Store) reopenBuckets(ctx context.Context, tx pgx.Tx, t time.Time) error {
	for _, f := range metric.Rolled {
		if _, err := tx.Exec(ctx, `UPDATE rollup_state SET next_time = least(next_time, $3)
			WHERE asset = $1 AND frame = $2`, string(s.asset), string(f), f.Start(t)); err != nil {
			return err
		}
	}
	return nil
}

// Import stores external history. Values computed from the chain always win.
func (s *Store) Import(ctx context.Context, f metric.Frame, name, source string, points []Point) (int64, error) {
	const chunk = 5000
	var total int64
	for len(points) > 0 {
		n := len(points)
		if n > chunk {
			n = chunk
		}
		times, vals := make([]time.Time, n), make([]string, n)
		for i, p := range points[:n] {
			times[i], vals[i] = p.Time, p.Value.String()
		}
		tag, err := s.db.Exec(ctx, `
			INSERT INTO series (asset, frame, metric, time, value, source)
			SELECT $7, $1, $2, t, v::numeric, $5 FROM unnest($3::timestamptz[], $4::text[]) AS x (t, v)
			ON CONFLICT (asset, frame, metric, time) DO UPDATE SET value = excluded.value, source = excluded.source
			WHERE series.source <> $6`, string(f), name, times, vals, source, SourceNode, string(s.asset))
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
		points = points[n:]
	}
	return total, nil
}

// PriceNear returns the closest stored price in the two days before t.
func (s *Store) PriceNear(ctx context.Context, t time.Time) (decimal.Decimal, error) {
	var p decimal.Decimal
	err := s.db.QueryRow(ctx, `SELECT value FROM series
		WHERE frame = ANY($1) AND metric = 'price' AND time <= $2 AND time > $3 AND asset = $4
		ORDER BY time DESC LIMIT 1`,
		[]string{string(metric.FrameHour), string(metric.FrameFourHour), string(metric.FrameDay)},
		t, t.Add(-48*time.Hour), string(s.asset)).Scan(&p)
	return p, notFound(err)
}
