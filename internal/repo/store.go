package repo

import (
	"accounting/internal/repo/db"
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DataStore defines the persistence operations required by accounting services.
type DataStore interface {
	Queries() db.Querier
	ExecTx(ctx context.Context, fn func(db.Querier) error) error
}

type Store struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

var _ DataStore = (*Store)(nil)

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool:    pool,
		queries: db.New(pool),
	}
}

func (s *Store) Queries() db.Querier {
	return s.queries
}

func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

func (s *Store) ExecTx(ctx context.Context, fn func(db.Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)
	err = fn(q)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}
