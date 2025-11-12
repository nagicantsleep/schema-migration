package migration

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type MetadataStore struct {
	pool *pgxpool.Pool
}

func NewMetadataStore(pool *pgxpool.Pool) *MetadataStore {
	return &MetadataStore{pool: pool}
}

func (ms *MetadataStore) Init(ctx context.Context) error {
	query := `
		CREATE TABLE IF NOT EXISTS migration_metadata (
			table_name TEXT PRIMARY KEY,
			last_sync_time TIMESTAMP WITH TIME ZONE NOT NULL,
			last_migration_time TIMESTAMP WITH TIME ZONE NOT NULL,
			total_rows_migrated BIGINT DEFAULT 0,
			status TEXT,
			error_message TEXT,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
			updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
		)
	`
	
	_, err := ms.pool.Exec(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to create migration_metadata table: %w", err)
	}
	
	return nil
}

func (ms *MetadataStore) GetLastSync(ctx context.Context, tableName string) (time.Time, error) {
	query := `SELECT last_sync_time FROM migration_metadata WHERE table_name = $1`
	
	var lastSync time.Time
	err := ms.pool.QueryRow(ctx, query, tableName).Scan(&lastSync)
	if err != nil {
		return time.Unix(0, 0), nil
	}
	
	return lastSync, nil
}

func (ms *MetadataStore) UpdateLastSync(ctx context.Context, tableName string, syncTime time.Time) error {
	query := `
		INSERT INTO migration_metadata (table_name, last_sync_time, last_migration_time, updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (table_name) 
		DO UPDATE SET 
			last_sync_time = EXCLUDED.last_sync_time,
			last_migration_time = EXCLUDED.last_migration_time,
			updated_at = NOW()
	`
	
	_, err := ms.pool.Exec(ctx, query, tableName, syncTime, syncTime)
	if err != nil {
		return fmt.Errorf("failed to update last sync time: %w", err)
	}
	
	return nil
}

func (ms *MetadataStore) RecordMigration(ctx context.Context, stats MigrationStats) error {
	query := `
		INSERT INTO migration_metadata (
			table_name, 
			last_sync_time, 
			last_migration_time, 
			total_rows_migrated,
			status,
			error_message,
			updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		ON CONFLICT (table_name) 
		DO UPDATE SET 
			last_migration_time = EXCLUDED.last_migration_time,
			total_rows_migrated = migration_metadata.total_rows_migrated + EXCLUDED.total_rows_migrated,
			status = EXCLUDED.status,
			error_message = EXCLUDED.error_message,
			updated_at = NOW()
	`
	
	_, err := ms.pool.Exec(ctx, query, 
		stats.TableName, 
		stats.EndTime, 
		stats.EndTime,
		stats.RowsWritten,
		stats.Status,
		stats.ErrorMessage,
	)
	if err != nil {
		return fmt.Errorf("failed to record migration: %w", err)
	}
	
	return nil
}
