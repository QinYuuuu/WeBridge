package database

import (
	"context"
	"database/sql"
	"errors"

	"webridge/apps/server/common/types"
)

type Instance struct {
	ID          int64 `bun:",pk,autoincrement"`
	PublicID    string
	Name        string
	Environment map[string]string `bun:"type:json" json:"-"`
	CreateKey   string            `json:"-"`
	Desired     string
	State       string
	Boot        string
	Generation  int
	LastError   string
	Pending     string
	CreatedAt   string
	UpdatedAt   string
}

type InstanceStore interface {
	Create(ctx context.Context, instance *Instance) (*Instance, error)
	FindByID(ctx context.Context, id int64) (*Instance, error)
	FindByPublicID(ctx context.Context, publicID string) (*Instance, error)
	List(ctx context.Context) ([]Instance, error)
	Finish(ctx context.Context, instance *Instance, status, effect string) error
}

type instanceStoreImpl struct {
	db *DB
}

// Keep deleted rows for operation history and idempotency only.
const notDeleted = "state <> 'DELETED'"

func NewInstanceStore() InstanceStore {
	return NewInstanceStoreWithDB(defaultDB)
}

func NewInstanceStoreWithDB(db *DB) InstanceStore {
	return &instanceStoreImpl{db: db}
}

func (s *instanceStoreImpl) Create(ctx context.Context, instance *Instance) (*Instance, error) {
	t := now()
	instance.CreatedAt, instance.UpdatedAt = t, t
	err := s.db.Core.NewInsert().Model(instance).
		Column("public_id", "name", "environment", "create_key", "created_at", "updated_at").
		On("CONFLICT (create_key) DO NOTHING").Returning("*").Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		var existing Instance
		if err := s.db.Core.NewSelect().Model(&existing).Where("create_key = ?", instance.CreateKey).Scan(ctx); err != nil {
			return nil, err
		}
		if existing.State == "DELETED" || existing.Name != instance.Name ||
			(existing.Environment["WMPF_DEBUG_MAIN"] == "true") != (instance.Environment["WMPF_DEBUG_MAIN"] == "true") {
			return nil, types.ErrConflict
		}
		return &existing, nil
	}
	if err != nil {
		return nil, err
	}
	return instance, nil
}

func (s *instanceStoreImpl) FindByPublicID(ctx context.Context, publicID string) (*Instance, error) {
	var instance Instance
	if err := s.db.Core.NewSelect().Model(&instance).Where(notDeleted).Where("public_id = ?", publicID).Scan(ctx); err != nil {
		return nil, translate(err)
	}
	return &instance, nil
}

func (s *instanceStoreImpl) FindByID(ctx context.Context, id int64) (*Instance, error) {
	var instance Instance
	if err := s.db.Core.NewSelect().Model(&instance).Where(notDeleted).Where("id = ?", id).Scan(ctx); err != nil {
		return nil, translate(err)
	}
	return &instance, nil
}

func (s *instanceStoreImpl) List(ctx context.Context) ([]Instance, error) {
	instances := []Instance{}
	err := s.db.Core.NewSelect().Model(&instances).Where(notDeleted).Order("id DESC").Scan(ctx)
	return instances, err
}

func (s *instanceStoreImpl) Finish(ctx context.Context, instance *Instance, status, effect string) error {
	return s.db.RunInTx(ctx, func(ctx context.Context, tx Operator) error {
		t := now()
		res, err := tx.Core.NewUpdate().Model(instance).
			Set("state = ?", instance.State).Set("boot = ?", instance.Boot).
			Set("generation = ?", instance.Generation).Set("last_error = ?", instance.LastError).
			Set("pending = ''").Set("updated_at = ?", t).
			WherePK().Where(notDeleted).Where("pending = ?", instance.Pending).Exec(ctx)
		if err != nil {
			return err
		}
		// Ignore observations made before a newer operation was accepted.
		n, err := res.RowsAffected()
		if err != nil || n == 0 || instance.Pending == "" {
			return err
		}
		res, err = tx.Core.NewUpdate().Model((*Operation)(nil)).
			Set("status = ?", status).Set("effect = ?", effect).
			Set("error = ?", instance.LastError).Set("updated_at = ?", t).
			Where("public_id = ? AND instance_id = ?", instance.Pending, instance.ID).Exec(ctx)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		if err == nil && n == 0 {
			return types.ErrNotFound
		}
		return err
	})
}
