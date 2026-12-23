package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

type Operation struct {
	ID         int64     `bun:",pk,autoincrement"`
	PublicID   string    `bun:",notnull,unique"`
	InstanceID int64     `bun:",notnull,unique:operation_request"`
	Instance   *Instance `bun:"rel:belongs-to,join:instance_id=id"`
	Kind       string    `bun:",notnull,unique:operation_request"`
	RequestKey string    `bun:",notnull,unique:operation_request"`
	Status     string    `bun:",notnull"`
	Effect     string    `bun:",notnull,default:'none'"`
	Error      string    `bun:",notnull,default:''"`
	CreatedAt  string    `bun:",notnull"`
	UpdatedAt  string    `bun:",notnull"`
}

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewCreateTable().Model((*Operation)(nil)).WithForeignKeys().Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*Operation)(nil)).IfExists().Exec(ctx)
		return err
	})
}
