package database

import (
	"context"
	"database/sql"
	"errors"

	"webridge/apps/server/common/types"
)

type Operation struct {
	ID         int64 `bun:",pk,autoincrement"`
	PublicID   string
	InstanceID int64
	Instance   *Instance `bun:"rel:belongs-to,join:instance_id=id"`
	Kind       string
	RequestKey string `json:"-"`
	Status     string
	Effect     string
	Error      string
	CreatedAt  string
	UpdatedAt  string
}

type OperationStore interface {
	Enqueue(ctx context.Context, instancePublicID string, op *Operation, desired, state string) (*Operation, error)
	FindByPublicID(ctx context.Context, publicID string) (*Operation, error)
	MarkRunning(ctx context.Context, publicID string) error
}

type operationStoreImpl struct {
	db *DB
}

func NewOperationStore() OperationStore {
	return NewOperationStoreWithDB(defaultDB)
}

func NewOperationStoreWithDB(db *DB) OperationStore {
	return &operationStoreImpl{db: db}
}

func (s *operationStoreImpl) FindByPublicID(ctx context.Context, publicID string) (*Operation, error) {
	var op Operation
	if err := s.db.Core.NewSelect().Model(&op).Relation("Instance").
		Where("operation.public_id = ?", publicID).Scan(ctx); err != nil {
		return nil, translate(err)
	}
	return &op, nil
}

func (s *operationStoreImpl) MarkRunning(ctx context.Context, publicID string) error {
	_, err := s.db.Core.NewUpdate().Model((*Operation)(nil)).
		Set("status = 'RUNNING'").Set("updated_at = ?", now()).
		Where("public_id = ? AND status = 'QUEUED'", publicID).Exec(ctx)
	return err
}

func (s *operationStoreImpl) Enqueue(ctx context.Context, instancePublicID string, op *Operation, desired, state string) (*Operation, error) {
	err := s.db.RunInTx(ctx, func(ctx context.Context, tx Operator) error {
		var instance Instance
		if err := tx.Core.NewSelect().Model(&instance).Where("public_id = ?", instancePublicID).Scan(ctx); err != nil {
			return translate(err)
		}
		if instance.State == "DELETED" && op.Kind != "delete" {
			return types.ErrNotFound
		}

		// A retry must return the original operation even when the instance is busy.
		var existing Operation
		err := tx.Core.NewSelect().Model(&existing).
			Where("instance_id = ? AND kind = ? AND request_key = ?", instance.ID, op.Kind, op.RequestKey).
			Scan(ctx)
		if err == nil {
			existing.Instance = &instance
			op = &existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if instance.State == "DELETED" {
			return types.ErrNotFound
		}
		if instance.Pending != "" {
			return types.ErrBusy
		}

		t := now()
		op.InstanceID, op.Instance = instance.ID, &instance
		op.Status, op.Effect = "QUEUED", "none"
		op.CreatedAt, op.UpdatedAt = t, t
		if err := tx.Core.NewInsert().Model(op).Returning("id").Scan(ctx); err != nil {
			return err
		}
		return tx.Core.NewUpdate().Model(&instance).
			Set("desired = ?", desired).Set("state = ?", state).Set("pending = ?", op.PublicID).
			Set("last_error = ''").Set("updated_at = ?", t).
			WherePK().Returning("*").Scan(ctx)
	})
	if err != nil {
		return nil, err
	}
	return op, nil
}
