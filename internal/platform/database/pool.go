package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrConnectionConfig = errors.New("database connection configuration invalid")
	ErrUnavailable      = errors.New("database unavailable")
	ErrNotReady         = errors.New("database transaction probe not ready")
)

// Open never includes the DSN or raw driver error in its returned startup error.
// Runtime role owns Close and must join users before releasing the pool.
func Open(ctx context.Context, url, applicationName string, maxConns int32) (*pgxpool.Pool, error) {
	if url == "" || applicationName == "" || maxConns < 1 {
		return nil, ErrConnectionConfig
	}

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, ErrConnectionConfig
	}

	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	cfg.ConnConfig.RuntimeParams["application_name"] = applicationName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, ErrConnectionConfig
	}

	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		if cause := ctx.Err(); cause != nil {
			return nil, errors.Join(ErrUnavailable, cause)
		}

		return nil, ErrUnavailable
	}

	return pool, nil
}

// Readiness verifies a usable read-write READ COMMITTED transaction without
// accessing business tables. It does not prove schema/auth/module readiness.
func Readiness(ctx context.Context, pool *pgxpool.Pool, runner *Runner) error {
	return runner.Run(ctx, func(ctx context.Context, scope *Scope) error {
		var ready bool
		if err := scope.Scan(ctx, pool, `SELECT current_setting('transaction_isolation')='read committed'
AND current_setting('transaction_read_only')='off'`, nil, &ready); err != nil {
			return err
		}

		if !ready {
			return ErrNotReady
		}

		return nil
	})
}
