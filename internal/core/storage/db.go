package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sqlite"
)

const databaseName = "localink.db"

var ErrNotFound = errors.New("storage: record not found")

type DB struct {
	conn *sqlite.DB
}

func Open(ctx context.Context) (*DB, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return nil, fmt.Errorf("resolve user data directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return OpenPath(ctx, filepath.Join(dir, databaseName))
}

// OpenPath opens an on-disk database in an existing directory. Tests can use
// t.TempDir with this entry point to exercise WAL without writing user data.
func OpenPath(ctx context.Context, path string) (*DB, error) {
	conn, err := sqlite.Open(ctx, path, sqlite.OpenOptions{BusyTimeout: 5 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("open Localink database: %w", err)
	}
	if err := initialize(ctx, conn); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return &DB{conn: conn}, nil
}

func initialize(ctx context.Context, conn *sqlite.DB) error {
	pragmas := []struct {
		set, read string
		want      any
	}{
		{"PRAGMA journal_mode=WAL", "PRAGMA journal_mode", "wal"},
		{"PRAGMA foreign_keys=ON", "PRAGMA foreign_keys", int64(1)},
		// This PRAGMA installs SQLite's busy handler in place of MyGo's.
		{"PRAGMA busy_timeout=5000", "PRAGMA busy_timeout", int64(5000)},
	}
	for _, pragma := range pragmas {
		if _, err := conn.Execute(ctx, pragma.set); err != nil {
			return fmt.Errorf("%s: %w", pragma.set, err)
		}
		rows, err := conn.Query(ctx, pragma.read)
		if err != nil {
			return fmt.Errorf("%s: %w", pragma.read, err)
		}
		if len(rows.Values) != 1 || len(rows.Values[0]) != 1 || rows.Values[0][0] != pragma.want {
			return fmt.Errorf("%s: expected %v, got %v", pragma.read, pragma.want, rows.Values)
		}
	}
	_, err := conn.Transaction(ctx, schema)
	if err != nil {
		return fmt.Errorf("initialize Localink schema: %w", err)
	}
	return nil
}

func (d *DB) Close() error { return d.conn.Close() }

func (d *DB) update(ctx context.Context, sql string, args ...any) error {
	_, err := d.conn.Execute(ctx, sql, args...)
	return err
}

func queryList[T any](ctx context.Context, d *DB, decode func([]any) T, sql string, args ...any) ([]T, error) {
	rows, err := d.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	values := make([]T, 0, len(rows.Values))
	for _, row := range rows.Values {
		values = append(values, decode(row))
	}
	return values, nil
}

func queryOne[T any](ctx context.Context, d *DB, decode func([]any) T, sql string, args ...any) (T, error) {
	rows, err := d.conn.Query(ctx, sql, args...)
	var zero T
	if err != nil {
		return zero, err
	}
	if len(rows.Values) == 0 {
		return zero, ErrNotFound
	}
	return decode(rows.Values[0]), nil
}

func stringValue(value any) string {
	s, _ := value.(string)
	return s
}

func intValue(value any) int64 {
	n, _ := value.(int64)
	return n
}

func intPointer(value any) *int64 {
	if value == nil {
		return nil
	}
	n := value.(int64)
	return &n
}

func intArg(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func pageLimit(limit int) int {
	if limit <= 0 {
		return 100
	}
	return limit
}
