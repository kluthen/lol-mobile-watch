package relay

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is a Store in one locked row: every operation of every replica goes through it in
// turn, which is plenty for a handful of agents and their viewers.
type Postgres struct{ pool *pgxpool.Pool }

// OpenPostgres connects to url and creates the table if needed.
func OpenPostgres(ctx context.Context, url string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	// The lock keeps replicas starting together from creating the table at the same time.
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, q := range []string{
			`SELECT pg_advisory_xact_lock(hashtext('lmw_relay_state'))`,
			`CREATE TABLE IF NOT EXISTS relay_state (id int PRIMARY KEY, data text NOT NULL)`,
			`INSERT INTO relay_state (id, data) VALUES (1, '') ON CONFLICT DO NOTHING`,
		} {
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool}, nil
}

func (p *Postgres) Close() { p.pool.Close() }

func (p *Postgres) Update(ctx context.Context, fn func([]byte) ([]byte, error)) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		var data string
		if err := tx.QueryRow(ctx, `SELECT data FROM relay_state WHERE id = 1 FOR UPDATE`).Scan(&data); err != nil {
			return err
		}
		next, err := fn([]byte(data))
		if err != nil || next == nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE relay_state SET data = $1 WHERE id = 1`, string(next))
		return err
	})
}
