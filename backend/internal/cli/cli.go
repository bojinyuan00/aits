package cli

import (
	"context"
	"errors"
	"slices"

	"github.com/bojinyuan00/aits/backend/internal/app"
	"github.com/bojinyuan00/aits/backend/internal/config"
)

func runService(ctx context.Context, args []string) error {
	switch {
	case slices.Equal(args, []string{"healthcheck"}):
		return app.Healthcheck(ctx)
	case slices.Equal(args, []string{"migrate", "up"}):
		dsn, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		return app.Migrate(ctx, dsn)
	case slices.Equal(args, []string{"serve"}):
		dsn, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return app.Serve(ctx, dsn, cfg)
	default:
		return errors.New("expected serve, migrate up or healthcheck")
	}
}
