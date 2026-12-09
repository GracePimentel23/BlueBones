// api/repo/db.go
//
// Opens the connection pool. InTx runs a function inside a transaction. DBTX
// lets the same query run inside or outside a transaction.

// repo is the data layer, the only place that talks to mysql.
// all queries are prepared statements with params (no string building)
package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("duplicate")
)

// DBTX works for both *sql.DB and *sql.Tx so the same query funcs can run
// inside or outside a transaction
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Open makes the connection pool (max 20 open) and pings mysql so a wrong
// password or a stopped server fails at startup, not on the first request
func Open(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	} else {
		db.SetMaxOpenConns(20)
		db.SetMaxIdleConns(10)
		db.SetConnMaxLifetime(30 * time.Minute)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			return nil, err
		} else {
			return db, nil
		}
	}
}

// InTx runs fn in a transaction. commits if it works, rolls back on error/panic
func InTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	} else {
		defer func() {
			if p := recover(); p != nil {
				tx.Rollback()
				panic(p)
			}
			if err != nil {
				tx.Rollback()
			}
		}()
		if err = fn(tx); err != nil {
			return err
		} else {
			return tx.Commit()
		}
	}
}

// isDuplicate is true for mysql error 1062, a UNIQUE key clash (like a taken
// username)
func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// notFound turns sql.ErrNoRows into our ErrNotFound so the layers above
// don't need to know about database/sql
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else {
		return err
	}
}
