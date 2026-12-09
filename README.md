Package `sqlite3init` provides lightweight, condition-based SQLite 3 schema initialization and migration helpers without requiring a schema version table.

This package is designed specifically for **SQLite 3**: its built-in conditions query SQLite metadata (`sqlite_master`, `pragma_table_info`), and `Apply` relies on SQLite's transactional DDL to run all migrations atomically inside a single transaction—so either every migration succeeds or none are applied. It is not intended for other databases (in particular, databases like MySQL that implicitly commit on DDL will not get atomic rollback semantics).

> Note: Because `Apply` runs inside a single transaction, statements that SQLite does not allow (or ignores) inside transactions—such as `PRAGMA journal_mode`, `VACUUM`, or `PRAGMA foreign_keys = OFF`—should be run outside `Apply` (or use `PRAGMA defer_foreign_keys = ON` inside a migration).

## Installation

```shell
go get github.com/jtarrio/sqlite3init
```

Production code depends only on the Go standard library (`database/sql`) and does not import a specific SQLite driver. Both `*sql.DB` and `*sqlx.DB` satisfy the `DB` interface directly.

## Example

```go
package main

import (
	"context"
	"database/sql"

	s3i "github.com/jtarrio/sqlite3init"
	_ "github.com/mattn/go-sqlite3"
)

func initDB(ctx context.Context, db *sql.DB) error {
	return s3i.Apply(ctx, db,
		s3i.If(s3i.Not(s3i.TableExists("posts")),
			`CREATE TABLE posts (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				body TEXT NOT NULL,
				kind INTEGER NOT NULL
			);`,
		),
		s3i.If(s3i.ColumnExists("posts", "legacy_url"),
			`ALTER TABLE posts DROP COLUMN legacy_url;`,
		),
		s3i.If(s3i.ColumnHasType("posts", "kind", "TEXT"),
			`DROP INDEX IF EXISTS idx_posts_kind;`,
			`ALTER TABLE posts ADD COLUMN new_kind INTEGER NOT NULL DEFAULT 0;`,
			`UPDATE posts SET new_kind = CAST(kind AS INTEGER);`,
			`ALTER TABLE posts DROP COLUMN kind;`,
			`ALTER TABLE posts RENAME COLUMN new_kind TO kind;`,
		),
		s3i.If(s3i.Not(s3i.IndexExists("idx_posts_kind")),
			`CREATE INDEX idx_posts_kind ON posts (kind);`,
		),
	)
}
```

Single steps can also be executed directly with `s3i.DoIf(ctx, db, condition, stmts...)`, and conditions can be composed with `Not`, `And`, and `Or`.

## AI usage disclosure

The code in this repository was extracted by an LLM from multiple codebases handwritten by Jacobo Tarrío.
