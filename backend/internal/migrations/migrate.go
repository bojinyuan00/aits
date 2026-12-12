package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed *.sql
var scripts embed.FS

// Expected 返回当前二进制内嵌的最高迁移版本，不连接或修改数据库。
func Expected() (int64, error) {
	names, err := fs.Glob(scripts, "*.sql")
	if err != nil || len(names) == 0 {
		return 0, errors.New("missing migrations")
	}
	var version int64
	for _, name := range names {
		n, err := goose.NumericComponent(name)
		if err != nil {
			return 0, errors.New("invalid migration filename")
		}
		version = max(version, n)
	}
	return version, nil
}

func Up(ctx context.Context, db *sql.DB) error {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return errors.New("cannot initialize migration lock")
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, scripts,
		goose.WithDisableGlobalRegistry(true), goose.WithSessionLocker(locker))
	if err != nil {
		return errors.New("cannot initialize migrations")
	}
	if _, err := provider.Up(ctx); err != nil {
		// 只披露失败版本，不输出 SQL 或驱动错误。
		var failure *goose.PartialError
		if errors.As(err, &failure) && failure.Failed != nil && failure.Failed.Source != nil {
			return fmt.Errorf("migration failed at version %d", failure.Failed.Source.Version)
		}
		return errors.New("migration failed")
	}
	return nil
}
