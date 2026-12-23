// Package store is the PostgreSQL implementation of the data access the
// services need. It returns domain types and turns the database errors a
// caller is expected to handle into the errors defined in package models.
package store

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IFA-01/messenger/internal/repository/queries"
)

const uniqueViolationCode = "23505"

type Store struct {
	pool *pgxpool.Pool
	q    *queries.Queries
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: queries.New(pool)}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode
}

// notFoundOr returns notFound when the query matched no rows. Any other
// error is wrapped with the operation name and stays an internal error.
func notFoundOr(notFound error, operation string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	return fmt.Errorf("%s: %w", operation, err)
}
