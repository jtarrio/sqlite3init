// Package sqlite3init provides lightweight, condition-based SQLite schema
// initialization and migration helpers without requiring a schema version table.
package sqlite3init

import (
	"context"
	"database/sql"
	"fmt"
)

// Queryer is the read-only query interface used by Condition functions.
// Standard *sql.DB, *sql.Conn, *sql.Tx, and *sqlx.DB all satisfy this interface.
type Queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB is the minimal database interface required by sqlite3init.
// Standard *sql.DB, *sql.Conn, and *sqlx.DB all satisfy this interface directly.
type DB interface {
	Queryer
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// Condition inspects database schema state and reports whether a migration step
// should run.
type Condition func(ctx context.Context, db Queryer) (bool, error)

// Migration pairs an optional Condition with SQL statements to execute
// when the condition holds.
type Migration struct {
	Condition  Condition
	Statements []string
}

// If builds a Migration that executes stmts when condition evaluates to true.
func If(condition Condition, stmts ...string) Migration {
	return Migration{
		Condition:  condition,
		Statements: stmts,
	}
}

// Always builds an unconditional Migration that always executes stmts.
func Always(stmts ...string) Migration {
	return Migration{
		Statements: stmts,
	}
}

// Apply evaluates and runs all migrations atomically inside a single transaction.
// Conditions observe uncommitted schema changes made by earlier migrations in the
// same Apply call. If any condition or statement fails, the entire transaction is
// rolled back.
func Apply(ctx context.Context, db DB, migrations ...Migration) error {
	if len(migrations) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, m := range migrations {
		if m.Condition != nil {
			ok, err := m.Condition(ctx, tx)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		for _, stmt := range m.Statements {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("error executing `%s`: %w", stmt, err)
			}
		}
	}
	return tx.Commit()
}

// DoIf evaluates condition and, if true (or nil), executes stmts inside a single
// transaction.
func DoIf(ctx context.Context, db DB, condition Condition, stmts ...string) error {
	return Apply(ctx, db, If(condition, stmts...))
}
