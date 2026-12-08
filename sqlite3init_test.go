package sqlite3init_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	s3i "github.com/jtarrio/sqlite3init"
	_ "github.com/mattn/go-sqlite3"
)

// Compile-time checks that standard library types satisfy DB and Queryer.
var (
	_ s3i.DB      = (*sql.DB)(nil)
	_ s3i.DB      = (*sql.Conn)(nil)
	_ s3i.Queryer = (*sql.Tx)(nil)
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func assertCond(t *testing.T, ctx context.Context, db s3i.Queryer, cond s3i.Condition, want bool) {
	t.Helper()
	got, err := cond(ctx, db)
	if err != nil {
		t.Fatalf("unexpected condition error: %v", err)
	}
	if got != want {
		t.Fatalf("condition returned %v, want %v", got, want)
	}
}

func TestConditions(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	assertCond(t, ctx, db, s3i.TableExists("items"), false)
	assertCond(t, ctx, db, s3i.Not(s3i.TableExists("items")), true)
	assertCond(t, ctx, db, s3i.IndexExists("idx_items_code"), false)
	assertCond(t, ctx, db, s3i.ColumnExists("items", "code"), false)
	assertCond(t, ctx, db, s3i.ColumnHasType("items", "code", "TEXT"), false)

	err := s3i.Apply(ctx, db, s3i.Always(
		`CREATE TABLE items (id INTEGER PRIMARY KEY, code TEXT NOT NULL);`,
		`CREATE INDEX idx_items_code ON items (code);`,
	))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	assertCond(t, ctx, db, s3i.TableExists("items"), true)
	assertCond(t, ctx, db, s3i.Not(s3i.TableExists("items")), false)
	assertCond(t, ctx, db, s3i.IndexExists("idx_items_code"), true)
	assertCond(t, ctx, db, s3i.ColumnExists("items", "code"), true)
	assertCond(t, ctx, db, s3i.ColumnExists("items", "missing"), false)
	assertCond(t, ctx, db, s3i.ColumnHasType("items", "code", "TEXT"), true)
	assertCond(t, ctx, db, s3i.ColumnHasType("items", "code", "text"), true)
	assertCond(t, ctx, db, s3i.ColumnHasType("items", "code", "INTEGER"), false)
	assertCond(t, ctx, db, s3i.ColumnHasType("items", "missing", "TEXT"), false)
}

func TestCombinators(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	boom := errors.New("boom")
	called := false
	sentinel := func(ctx context.Context, db s3i.Queryer) (bool, error) {
		called = true
		return true, nil
	}
	alwaysTrue := func(ctx context.Context, db s3i.Queryer) (bool, error) { return true, nil }
	alwaysFalse := func(ctx context.Context, db s3i.Queryer) (bool, error) { return false, nil }
	alwaysErr := func(ctx context.Context, db s3i.Queryer) (bool, error) { return false, boom }

	assertCond(t, ctx, db, s3i.And(alwaysTrue, alwaysTrue), true)
	assertCond(t, ctx, db, s3i.And(alwaysFalse, sentinel), false)
	if called {
		t.Fatal("And did not short-circuit on false")
	}

	assertCond(t, ctx, db, s3i.Or(alwaysFalse, alwaysTrue), true)
	assertCond(t, ctx, db, s3i.Or(alwaysTrue, sentinel), true)
	if called {
		t.Fatal("Or did not short-circuit on true")
	}
	assertCond(t, ctx, db, s3i.Or(alwaysFalse, alwaysFalse), false)

	if _, err := s3i.Not(alwaysErr)(ctx, db); !errors.Is(err, boom) {
		t.Fatalf("Not error = %v, want %v", err, boom)
	}
	if _, err := s3i.And(alwaysTrue, alwaysErr)(ctx, db); !errors.Is(err, boom) {
		t.Fatalf("And error = %v, want %v", err, boom)
	}
	if _, err := s3i.Or(alwaysFalse, alwaysErr)(ctx, db); !errors.Is(err, boom) {
		t.Fatalf("Or error = %v, want %v", err, boom)
	}
}

func TestApplyMigrationsAndIdempotency(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	// Seed a legacy schema with a column to drop and an indexed column whose type must change.
	err := s3i.Apply(ctx, db, s3i.Always(
		`CREATE TABLE posts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			body TEXT NOT NULL,
			legacy_url TEXT NOT NULL,
			kind TEXT NOT NULL
		);`,
		`CREATE INDEX idx_posts_kind ON posts (kind);`,
		`INSERT INTO posts (body, legacy_url, kind) VALUES ('hello world', 'https://example.com/old', '42');`,
	))
	if err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}

	migrations := []s3i.Migration{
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
		s3i.Always(),
	}

	// First run applies migrations.
	if err := s3i.Apply(ctx, db, migrations...); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	// Second run is a complete no-op.
	if err := s3i.Apply(ctx, db, migrations...); err != nil {
		t.Fatalf("second Apply: %v", err)
	}

	assertCond(t, ctx, db, s3i.ColumnExists("posts", "legacy_url"), false)
	assertCond(t, ctx, db, s3i.ColumnHasType("posts", "kind", "INTEGER"), true)
	assertCond(t, ctx, db, s3i.IndexExists("idx_posts_kind"), true)

	var body string
	var kind int
	if err := db.QueryRowContext(ctx, `SELECT body, kind FROM posts`).Scan(&body, &kind); err != nil {
		t.Fatalf("select migrated row: %v", err)
	}
	if body != "hello world" || kind != 42 {
		t.Fatalf("got (%q, %d), want (%q, %d)", body, kind, "hello world", 42)
	}
}

func TestDoIfRollsBackOnStatementError(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	err := s3i.DoIf(ctx, db, s3i.Not(s3i.TableExists("t")),
		`CREATE TABLE t (id INTEGER PRIMARY KEY);`,
		`THIS IS NOT VALID SQL;`,
	)
	if err == nil {
		t.Fatal("expected error from invalid SQL, got nil")
	}

	// Table creation should have been rolled back.
	assertCond(t, ctx, db, s3i.TableExists("t"), false)
}

func TestDoIfSkipsWhenConditionFalse(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	// Invalid SQL is never executed because the condition is false.
	err := s3i.DoIf(ctx, db, s3i.TableExists("nonexistent"),
		`THIS IS NOT VALID SQL;`,
	)
	if err != nil {
		t.Fatalf("expected nil error when skipped, got %v", err)
	}
}

func TestApplyIsAtomicAcrossSteps(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	step2SawStep1 := false
	err := s3i.Apply(ctx, db,
		s3i.If(s3i.Not(s3i.TableExists("step1")),
			`CREATE TABLE step1 (id INTEGER PRIMARY KEY);`,
		),
		s3i.If(func(ctx context.Context, q s3i.Queryer) (bool, error) {
			ok, err := s3i.TableExists("step1")(ctx, q)
			step2SawStep1 = ok
			return ok, err
		},
			`CREATE TABLE step2 (id INTEGER PRIMARY KEY);`,
		),
		s3i.Always(
			`THIS IS NOT VALID SQL;`,
		),
	)
	if err == nil {
		t.Fatal("expected error from failing final migration, got nil")
	}
	if !step2SawStep1 {
		t.Fatal("expected step 2 condition to see uncommitted table created in step 1")
	}

	// Entire Apply must have rolled back: neither table should exist.
	assertCond(t, ctx, db, s3i.TableExists("step1"), false)
	assertCond(t, ctx, db, s3i.TableExists("step2"), false)
}
