package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	_ "modernc.org/sqlite"

	"webridge/apps/server/builder/store/database/migrations"
	"webridge/apps/server/common/types"
)

type DatabaseDialect string

const DialectSQLite DatabaseDialect = "sqlite"

type DBConfig struct {
	Dialect DatabaseDialect
	DSN     string
}

type Operator struct {
	Core bun.IDB
}

type DB struct {
	Operator
	BunDB *bun.DB
}

// The server initializes the shared connection before creating any stores.
var defaultDB *DB

func GetDB() *DB { return defaultDB }

func SetDB(db *DB) { defaultDB = db }

func InitDB(config DBConfig) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := NewDB(ctx, config)
	if err != nil {
		return err
	}
	SetDB(db)
	return nil
}

func NewDB(ctx context.Context, config DBConfig) (*DB, error) {
	if config.Dialect != "" && config.Dialect != DialectSQLite {
		return nil, fmt.Errorf("unknown database dialect %q", config.Dialect)
	}
	if err := os.MkdirAll(filepath.Dir(config.DSN), 0700); err != nil {
		return nil, err
	}
	conn, err := sql.Open("sqlite", config.DSN)
	if err != nil {
		return nil, err
	}
	// Serialize read-modify-write transactions. Container calls run outside them.
	conn.SetMaxOpenConns(1)
	core := bun.NewDB(conn, sqlitedialect.New())
	db := &DB{Operator: Operator{Core: core}, BunDB: core}
	if err := db.initialize(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (db *DB) initialize(ctx context.Context) error {
	if _, err := db.Core.ExecContext(ctx, "PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000"); err != nil {
		return err
	}
	migrator := migrations.NewMigrator(db.BunDB)
	if err := migrator.Init(ctx); err != nil {
		return fmt.Errorf("initialize migrations: %w", err)
	}
	if _, err := migrator.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	return nil
}

func (db *DB) RunInTx(ctx context.Context, fn func(context.Context, Operator) error) error {
	return db.Core.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return fn(ctx, Operator{Core: tx})
	})
}

func (db *DB) Close() error { return db.BunDB.Close() }

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func translate(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return types.ErrNotFound
	}
	return err
}
