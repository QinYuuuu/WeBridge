package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"webridge/apps/server/common/types"
)

const schema = `
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS settings (runtime TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS instances (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, profile TEXT NOT NULL UNIQUE,
 create_key TEXT NOT NULL UNIQUE, desired TEXT NOT NULL DEFAULT 'STOPPED',
 state TEXT NOT NULL DEFAULT 'STOPPED', boot TEXT NOT NULL DEFAULT '',
 generation INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '',
 pending TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS operations (
 id TEXT PRIMARY KEY, instance TEXT NOT NULL REFERENCES instances(id), kind TEXT NOT NULL,
 request_key TEXT NOT NULL, status TEXT NOT NULL, effect TEXT NOT NULL DEFAULT 'none',
 error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 UNIQUE(instance, kind, request_key)
);`

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

type Store struct{ *sql.DB }

func Open(path, runtime string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Serialize read-modify-write transactions. Docker calls always run outside them.
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err == nil {
		var mode string
		err = db.QueryRow("SELECT runtime FROM settings").Scan(&mode)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = db.Exec("INSERT INTO settings(runtime) VALUES(?)", runtime)
		} else if err == nil && mode != runtime {
			err = errors.New("runtime does not match database, choose another -db")
		}
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

const selectInstance = `SELECT id,name,profile,desired,state,boot,generation,last_error,pending,created_at,updated_at FROM instances`
const selectOperation = `SELECT id,instance,kind,status,effect,error,created_at,updated_at FROM operations`

func scanInstance(row interface{ Scan(...any) error }) (types.Instance, error) {
	i := types.Instance{Login: "UNKNOWN", Capabilities: []string{}}
	err := row.Scan(&i.ID, &i.Name, &i.Profile, &i.Desired, &i.State, &i.Boot, &i.Generation, &i.LastError, &i.Pending, &i.Created, &i.Updated)
	return i, err
}

func scanOperation(row *sql.Row) (types.Operation, error) {
	var o types.Operation
	err := row.Scan(&o.ID, &o.Instance, &o.Kind, &o.Status, &o.Effect, &o.Error, &o.Created, &o.Updated)
	return o, err
}

func (s *Store) Get(ctx context.Context, id string) (types.Instance, error) {
	i, err := scanInstance(s.QueryRowContext(ctx, selectInstance+" WHERE id=?", id))
	return i, translate(err)
}

func (s *Store) List(ctx context.Context) ([]types.Instance, error) {
	rows, err := s.QueryContext(ctx, selectInstance+" ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []types.Instance{}
	for rows.Next() {
		i, err := scanInstance(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

func (s *Store) Create(ctx context.Context, key, name string) (types.Instance, error) {
	t := now()
	i, err := scanInstance(s.QueryRowContext(ctx, `INSERT INTO instances(id,name,profile,create_key,created_at,updated_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT(create_key) DO NOTHING RETURNING id,name,profile,desired,state,boot,generation,last_error,pending,created_at,updated_at`,
		"inst_"+uuid.NewString(), name, "webridge-"+uuid.NewString(), key, t, t))
	if errors.Is(err, sql.ErrNoRows) {
		i, err = scanInstance(s.QueryRowContext(ctx, selectInstance+" WHERE create_key=?", key))
		if err == nil && i.Name != name {
			return types.Instance{}, types.ErrConflict
		}
	}
	return i, err
}

func (s *Store) Enqueue(ctx context.Context, id, kind, key, desired, state string) (types.Operation, error) {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return types.Operation{}, err
	}
	defer tx.Rollback()
	o, err := scanOperation(tx.QueryRowContext(ctx, selectOperation+" WHERE instance=? AND kind=? AND request_key=?", id, kind, key))
	if !errors.Is(err, sql.ErrNoRows) {
		return o, err
	}
	i, err := scanInstance(tx.QueryRowContext(ctx, selectInstance+" WHERE id=?", id))
	if err != nil {
		return types.Operation{}, translate(err)
	}
	if i.Pending != "" {
		return types.Operation{}, types.ErrBusy
	}
	t := now()
	o = types.Operation{ID: "op_" + uuid.NewString(), Instance: id, Kind: kind, Status: "QUEUED", Effect: "none", Created: t, Updated: t}
	_, err = tx.ExecContext(ctx, "INSERT INTO operations(id,instance,kind,request_key,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?)", o.ID, id, kind, key, o.Status, t, t)
	if err != nil {
		return types.Operation{}, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE instances SET desired=?,state=?,pending=?,last_error='',updated_at=? WHERE id=?", desired, state, o.ID, t, id)
	if err != nil {
		return types.Operation{}, err
	}
	return o, tx.Commit()
}

// Ignore observations made before a newer operation was accepted.
func (s *Store) Finish(ctx context.Context, i types.Instance, status, effect string) error {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := now()
	res, err := tx.ExecContext(ctx, `UPDATE instances SET state=?,boot=?,generation=?,last_error=?,pending='',updated_at=?
 WHERE id=? AND pending=?`, i.State, i.Boot, i.Generation, i.LastError, t, i.ID, i.Pending)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if i.Pending != "" {
		_, err = tx.ExecContext(ctx, "UPDATE operations SET status=?,effect=?,error=?,updated_at=? WHERE id=?", status, effect, i.LastError, t, i.Pending)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func translate(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return types.ErrNotFound
	}
	return err
}

func (s *Store) Operation(ctx context.Context, id string) (types.Operation, error) {
	o, err := scanOperation(s.QueryRowContext(ctx, selectOperation+" WHERE id=?", id))
	return o, translate(err)
}

func (s *Store) MarkRunning(ctx context.Context, id string) error {
	_, err := s.ExecContext(ctx, "UPDATE operations SET status='RUNNING',updated_at=? WHERE id=?", now(), id)
	return err
}
