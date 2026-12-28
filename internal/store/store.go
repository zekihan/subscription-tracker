// Package store owns the SQLite schema, transactions and queries.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/zekihan/go-commons/sqlitestore"

	"github.com/zekihan/subscription-tracker/internal/caught"
)

// Store wraps the shared SQLite store with the app's migrations and queries.
type Store struct {
	inner *sqlitestore.Store
}

// Tx is a single database transaction.
type Tx struct {
	inner *sqlitestore.Tx
}

// Open opens (creating if needed) and migrates the database at path.
func Open(ctx context.Context, path string) (*Store, error) {
	inner, err := sqlitestore.Open(ctx, path, Migrations)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	return &Store{inner: inner}, nil
}

// DB exposes the handle for auth queries and database backups.
func (st *Store) DB() *sqlx.DB { return st.inner.DB() }

// Close closes the database.
func (st *Store) Close() error {
	err := st.inner.Close()
	if err != nil {
		return fmt.Errorf("close database: %w", err)
	}

	return nil
}

// Read runs run in a read-only transaction. A panic in it is an error.
func (st *Store) Read(ctx context.Context, run func(context.Context, *Tx) error) error {
	//nolint:wrapcheck // The callback'st errors are already wrapped.
	return st.inner.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return caught.Do(func() error { return run(ctx, &Tx{inner: tx}) })
	})
}

// Write runs run in a write transaction. A panic in it is an error, and rolls
// back.
func (st *Store) Write(ctx context.Context, run func(context.Context, *Tx) error) error {
	//nolint:wrapcheck // The callback'st errors are already wrapped.
	return st.inner.Write(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return caught.Do(func() error { return run(ctx, &Tx{inner: tx}) })
	})
}

func find[T any](ctx context.Context, tx *Tx, query string, args ...any) (*T, error) {
	var row T

	err := tx.inner.Inner().GetContext(ctx, &row, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // A missing row is represented by a nil pointer.
	}

	if err != nil {
		return nil, fmt.Errorf("query sqlite row: %w", err)
	}

	return &row, nil
}

func list[T any](ctx context.Context, tx *Tx, query string, args ...any) ([]T, error) {
	rows := []T{}

	err := tx.inner.Inner().SelectContext(ctx, &rows, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query sqlite rows: %w", err)
	}

	return rows, nil
}

func (tx *Tx) exec(ctx context.Context, query string, args ...any) error {
	_, err := tx.inner.Inner().ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("write sqlite row: %w", err)
	}

	return nil
}
