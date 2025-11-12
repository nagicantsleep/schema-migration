package db

import (
	"context"
	"fmt"
	"time"

	"kantok-migration-worker/internal/config"
	"kantok-migration-worker/internal/logger"

	"github.com/jackc/pgx/v5/pgxpool"
)

type ConnectionManager struct {
	Production *pgxpool.Pool
	Staging    *pgxpool.Pool
}

func NewConnectionManager(cfg *config.Config) (*ConnectionManager, error) {
	prodPool, err := createPool(cfg.Database.Production, "production")
	if err != nil {
		return nil, fmt.Errorf("failed to connect to production database: %w", err)
	}

	stagingPool, err := createPool(cfg.Database.Staging, "staging")
	if err != nil {
		prodPool.Close()
		return nil, fmt.Errorf("failed to connect to staging database: %w", err)
	}

	logger.Log.Infow("Database connections established",
		"production", cfg.Database.Production.Host,
		"staging", cfg.Database.Staging.Host,
	)

	return &ConnectionManager{
		Production: prodPool,
		Staging:    stagingPool,
	}, nil
}

func createPool(dbConfig config.DatabaseConnectionConfig, name string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	poolConfig, err := pgxpool.ParseConfig(dbConfig.ConnectionString())
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection string: %w", err)
	}

	poolConfig.MaxConns = int32(dbConfig.MaxConnections)
	poolConfig.MinConns = 1
	poolConfig.MaxConnLifetime = time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute
	poolConfig.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	logger.Log.Infow("Database pool created",
		"name", name,
		"host", dbConfig.Host,
		"database", dbConfig.Database,
		"max_connections", dbConfig.MaxConnections,
	)

	return pool, nil
}

func (cm *ConnectionManager) Close() {
	if cm.Production != nil {
		cm.Production.Close()
		logger.Log.Info("Production database connection closed")
	}
	if cm.Staging != nil {
		cm.Staging.Close()
		logger.Log.Info("Staging database connection closed")
	}
}

func (cm *ConnectionManager) HealthCheck(ctx context.Context) error {
	if err := cm.Production.Ping(ctx); err != nil {
		return fmt.Errorf("production database health check failed: %w", err)
	}
	if err := cm.Staging.Ping(ctx); err != nil {
		return fmt.Errorf("staging database health check failed: %w", err)
	}
	return nil
}
