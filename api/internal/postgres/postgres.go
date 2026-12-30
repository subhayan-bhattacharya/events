package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

func Connect(ctx context.Context, dbURL string) (*pgxpool.Pool, error) {
	logger := logging.FromContext(ctx)
	config, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		logger.Error("postgres parse config failed", "error", err)
		return nil, fmt.Errorf("parse config: %w", err)
	}

	connCfg := config.ConnConfig
	logger.Info("connecting to postgres",
		"host", connCfg.Host,
		"port", connCfg.Port,
		"database", connCfg.Database,
		"max_conns", config.MaxConns,
		"min_conns", config.MinConns,
	)

	start := time.Now()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		logger.Error("postgres create pool failed",
			"host", connCfg.Host,
			"port", connCfg.Port,
			"database", connCfg.Database,
			"error", err,
		)
		return nil, fmt.Errorf("create pool: %w", err)
	}

	// Initial startup check
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		logger.Error("postgres initial ping failed",
			"host", connCfg.Host,
			"port", connCfg.Port,
			"database", connCfg.Database,
			"error", err,
			"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
		)
		return nil, fmt.Errorf("initial ping failed: %w", err)
	}

	logger.Info("postgres connection pool ready",
		"host", connCfg.Host,
		"port", connCfg.Port,
		"database", connCfg.Database,
		"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
	)
	return pool, nil
}
