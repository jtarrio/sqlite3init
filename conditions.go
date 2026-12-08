package sqlite3init

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Not negates condition.
func Not(condition Condition) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		ok, err := condition(ctx, db)
		if err != nil {
			return false, err
		}
		return !ok, nil
	}
}

// And returns true if every condition evaluates to true, short-circuiting on the
// first false result or error.
func And(conditions ...Condition) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		for _, condition := range conditions {
			ok, err := condition(ctx, db)
			if err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	}
}

// Or returns true if any condition evaluates to true, short-circuiting on the
// first true result or error.
func Or(conditions ...Condition) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		for _, condition := range conditions {
			ok, err := condition(ctx, db)
			if err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
}

// TableExists returns a Condition that is true if the named table exists.
func TableExists(table string) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		const query = `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)`
		var exists bool
		err := db.QueryRowContext(ctx, query, table).Scan(&exists)
		return exists, err
	}
}

// IndexExists returns a Condition that is true if the named index exists.
func IndexExists(index string) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		const query = `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='index' AND name=?)`
		var exists bool
		err := db.QueryRowContext(ctx, query, index).Scan(&exists)
		return exists, err
	}
}

// ColumnExists returns a Condition that is true if the named column exists in table.
func ColumnExists(table, column string) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		const query = `SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)`
		var exists bool
		err := db.QueryRowContext(ctx, query, table, column).Scan(&exists)
		return exists, err
	}
}

// ColumnHasType returns a Condition that is true if column exists in table and
// its declared type matches typeName (case-insensitively).
// If the table or column does not exist, it returns (false, nil).
func ColumnHasType(table, column, typeName string) Condition {
	return func(ctx context.Context, db Queryer) (bool, error) {
		const query = `SELECT type FROM pragma_table_info(?) WHERE name=?`
		var foundType string
		err := db.QueryRowContext(ctx, query, table, column).Scan(&foundType)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return strings.EqualFold(foundType, typeName), nil
	}
}
