package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

type Instance struct {
	ID         int64  `bun:",pk,autoincrement"`
	PublicID   string `bun:",notnull,unique"`
	Name       string `bun:",notnull"`
	Profile    string `bun:",notnull,unique"`
	CreateKey  string `bun:",notnull,unique"`
	Desired    string `bun:",notnull,default:'STOPPED'"`
	State      string `bun:",notnull,default:'STOPPED'"`
	Boot       string `bun:",notnull,default:''"`
	Generation int    `bun:",notnull,default:0"`
	LastError  string `bun:",notnull,default:''"`
	Pending    string `bun:",notnull,default:''"`
	CreatedAt  string `bun:",notnull"`
	UpdatedAt  string `bun:",notnull"`
}

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewCreateTable().Model((*Instance)(nil)).Exec(ctx)
		return err
	}, func(ctx context.Context, db *bun.DB) error {
		_, err := db.NewDropTable().Model((*Instance)(nil)).IfExists().Exec(ctx)
		return err
	})
}
