package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

// fold is SQLite's lower() for every alphabet. The built-in one changes only A
// to Z, so a search for "éclair" would miss "Éclair".
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if text, ok := args[0].(string); ok {
			return strings.ToLower(text), nil
		}
		return args[0], nil
	})
}

func openDatabase(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;`); err != nil {
		db.Close()
		return nil, fmt.Errorf("configure sqlite database: %w", err)
	}
	if err := prepareSchema(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type schemaQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// prepareSchema fills an empty database from schema.sql, and refuses one whose
// tables differ from it.
func prepareSchema(ctx context.Context, db *sql.DB) error {
	return withImmediateSQLiteWriteTx(ctx, db, func(tx sqliteExecutor) error {
		found, err := readSchema(ctx, tx)
		if err != nil {
			return err
		}
		if len(found) > 0 {
			return checkSchema(ctx, tx)
		}
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("create database tables: %w", err)
		}
		return nil
	})
}

func checkSchema(ctx context.Context, queryer schemaQueryer) error {
	found, err := readSchema(ctx, queryer)
	if err != nil {
		return err
	}
	want, err := schemaOfNewDatabase(ctx)
	if err != nil {
		return err
	}
	names := maps.Clone(want)
	maps.Copy(names, found)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if found[name] != want[name] {
			return fmt.Errorf("this database was made by a different version of Cookbook (%s differs), and there are no upgrades before the first release; move the database file away to start with a new one", name)
		}
	}
	return nil
}

func schemaOfNewDatabase(ctx context.Context) (map[string]string, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open reference database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("read schema.sql: %w", err)
	}
	return readSchema(ctx, db)
}

// readSchema returns the statement that made each table, index and trigger.
func readSchema(ctx context.Context, queryer schemaQueryer) (map[string]string, error) {
	rows, err := queryer.QueryContext(ctx, `SELECT type||' '||name,sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, fmt.Errorf("read database tables: %w", err)
	}
	defer rows.Close()
	statements := map[string]string{}
	for rows.Next() {
		var name, statement string
		if err := rows.Scan(&name, &statement); err != nil {
			return nil, fmt.Errorf("read database tables: %w", err)
		}
		statements[name] = statement
	}
	return statements, rows.Err()
}
