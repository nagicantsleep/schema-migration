package migration

import (
	"context"
	"fmt"
	"time"

	"kantok-migration-worker/internal/config"
	"kantok-migration-worker/internal/db"
	"kantok-migration-worker/internal/logger"
	"kantok-migration-worker/internal/masker"
	"kantok-migration-worker/internal/reader"
	"kantok-migration-worker/internal/writer"
)

type Manager struct {
	connMgr    *db.ConnectionManager
	cfg        *config.Config
	reader     *reader.DataReader
	writer     *writer.DataWriter
	masker     *masker.DataMasker
	inspector  *db.SchemaInspector
	metadata   *MetadataStore
}

type MigrationStats struct {
	TableName     string
	RowsRead      int64
	RowsWritten   int64
	StartTime     time.Time
	EndTime       time.Time
	Duration      time.Duration
	Status        string
	ErrorMessage  string
}

type MigrationResult struct {
	Success   bool
	Stats     []MigrationStats
	TotalRows int64
	Duration  time.Duration
}

func NewManager(connMgr *db.ConnectionManager, cfg *config.Config) *Manager {
	return &Manager{
		connMgr:   connMgr,
		cfg:       cfg,
		reader:    reader.NewDataReader(connMgr.Production, cfg.Migration.BatchSize),
		writer:    writer.NewDataWriter(connMgr.Staging),
		masker:    masker.NewDataMasker(cfg.Masking),
		inspector: db.NewSchemaInspector(connMgr.Production),
		metadata:  NewMetadataStore(connMgr.Staging),
	}
}

func (m *Manager) MigrateFull(ctx context.Context, tables []string) (*MigrationResult, error) {
	logger.Log.Infow("Starting full migration", "tables", tables)
	
	startTime := time.Now()
	result := &MigrationResult{
		Success: true,
		Stats:   []MigrationStats{},
	}

	if len(tables) == 0 {
		var err error
		tables, err = m.inspector.GetAllTables(ctx, m.cfg.Migration.ExcludeTables)
		if err != nil {
			return nil, fmt.Errorf("failed to get tables: %w", err)
		}
	}

	orderedTables, err := m.inspector.GetMigrationOrder(ctx, tables)
	if err != nil {
		return nil, fmt.Errorf("failed to determine migration order: %w", err)
	}

	if err := m.writer.DisableForeignKeys(ctx); err != nil {
		return nil, fmt.Errorf("failed to disable foreign keys: %w", err)
	}
	defer m.writer.EnableForeignKeys(ctx)

	for _, tableName := range orderedTables {
		stats, err := m.migrateTableFull(ctx, tableName)
		result.Stats = append(result.Stats, stats)
		result.TotalRows += stats.RowsWritten

		if err != nil {
			stats.Status = "failed"
			stats.ErrorMessage = err.Error()
			result.Success = false
			
			logger.Log.Errorw("Table migration failed",
				"table", tableName,
				"error", err,
			)

			if m.cfg.Migration.StopOnError {
				break
			}
		}
	}

	if err := m.writer.EnableForeignKeys(ctx); err != nil {
		logger.Log.Errorw("Failed to re-enable foreign keys", "error", err)
	}

	result.Duration = time.Since(startTime)
	
	logger.Log.Infow("Full migration completed",
		"success", result.Success,
		"tables", len(result.Stats),
		"total_rows", result.TotalRows,
		"duration_sec", result.Duration.Seconds(),
	)

	return result, nil
}

func (m *Manager) migrateTableFull(ctx context.Context, tableName string) (MigrationStats, error) {
	stats := MigrationStats{
		TableName: tableName,
		StartTime: time.Now(),
		Status:    "success",
	}

	logger.Log.Infow("Migrating table (full mode)", "table", tableName)

	if err := m.writer.TruncateTable(ctx, tableName); err != nil {
		return stats, fmt.Errorf("failed to truncate table: %w", err)
	}

	offset := 0
	for {
		readResult, err := m.reader.ReadFull(ctx, tableName, offset)
		if err != nil {
			return stats, fmt.Errorf("failed to read data: %w", err)
		}

		if len(readResult.Rows) == 0 {
			break
		}

		maskedRows := m.masker.MaskBatch(tableName, readResult.Rows)
		stats.RowsRead += int64(len(readResult.Rows))

		if err := m.writer.WriteBatch(ctx, tableName, maskedRows, readResult.Columns); err != nil {
			return stats, fmt.Errorf("failed to write data: %w", err)
		}

		stats.RowsWritten += int64(len(maskedRows))
		
		logger.Log.Infow("Progress",
			"table", tableName,
			"rows_written", stats.RowsWritten,
		)

		if !readResult.HasMore {
			break
		}

		offset += len(readResult.Rows)
	}

	if err := m.metadata.UpdateLastSync(ctx, tableName, time.Now()); err != nil {
		logger.Log.Warnw("Failed to update last sync time", "table", tableName, "error", err)
	}

	stats.EndTime = time.Now()
	stats.Duration = stats.EndTime.Sub(stats.StartTime)

	logger.Log.Infow("Table migration completed",
		"table", tableName,
		"rows_migrated", stats.RowsWritten,
		"duration_sec", stats.Duration.Seconds(),
	)

	return stats, nil
}

func (m *Manager) MigrateIncremental(ctx context.Context, tables []string) (*MigrationResult, error) {
	logger.Log.Infow("Starting incremental migration", "tables", tables)
	
	startTime := time.Now()
	result := &MigrationResult{
		Success: true,
		Stats:   []MigrationStats{},
	}

	if len(tables) == 0 {
		var err error
		tables, err = m.inspector.GetAllTables(ctx, m.cfg.Migration.ExcludeTables)
		if err != nil {
			return nil, fmt.Errorf("failed to get tables: %w", err)
		}
	}

	for _, tableName := range tables {
		stats, err := m.migrateTableIncremental(ctx, tableName)
		result.Stats = append(result.Stats, stats)
		result.TotalRows += stats.RowsWritten

		if err != nil {
			stats.Status = "failed"
			stats.ErrorMessage = err.Error()
			result.Success = false
			
			logger.Log.Errorw("Table incremental migration failed",
				"table", tableName,
				"error", err,
			)

			if m.cfg.Migration.StopOnError {
				break
			}
		}
	}

	result.Duration = time.Since(startTime)
	
	logger.Log.Infow("Incremental migration completed",
		"success", result.Success,
		"tables", len(result.Stats),
		"total_rows", result.TotalRows,
		"duration_sec", result.Duration.Seconds(),
	)

	return result, nil
}

func (m *Manager) migrateTableIncremental(ctx context.Context, tableName string) (MigrationStats, error) {
	stats := MigrationStats{
		TableName: tableName,
		StartTime: time.Now(),
		Status:    "success",
	}

	logger.Log.Infow("Migrating table (incremental mode)", "table", tableName)

	hasLastModified, err := m.reader.HasColumn(ctx, tableName, "last_modified_time")
	if err != nil {
		return stats, fmt.Errorf("failed to check last_modified_time column: %w", err)
	}

	if !hasLastModified {
		logger.Log.Warnw("Table does not have last_modified_time column, skipping incremental sync", "table", tableName)
		return stats, nil
	}

	tableInfo, err := m.inspector.GetTableInfo(ctx, tableName)
	if err != nil {
		return stats, fmt.Errorf("failed to get table info: %w", err)
	}

	lastSync, err := m.metadata.GetLastSync(ctx, tableName)
	if err != nil {
		logger.Log.Warnw("Failed to get last sync time, using epoch", "table", tableName, "error", err)
		lastSync = time.Unix(0, 0)
	}

	offset := 0
	for {
		readResult, err := m.reader.ReadIncremental(ctx, tableName, "last_modified_time", lastSync, offset)
		if err != nil {
			return stats, fmt.Errorf("failed to read incremental data: %w", err)
		}

		if len(readResult.Rows) == 0 {
			break
		}

		maskedRows := m.masker.MaskBatch(tableName, readResult.Rows)
		stats.RowsRead += int64(len(readResult.Rows))

		if err := m.writer.UpsertBatch(ctx, tableName, maskedRows, readResult.Columns, tableInfo.PrimaryKey); err != nil {
			return stats, fmt.Errorf("failed to upsert data: %w", err)
		}

		stats.RowsWritten += int64(len(maskedRows))
		
		logger.Log.Infow("Progress",
			"table", tableName,
			"rows_upserted", stats.RowsWritten,
		)

		if !readResult.HasMore {
			break
		}

		offset += len(readResult.Rows)
	}

	if err := m.metadata.UpdateLastSync(ctx, tableName, time.Now()); err != nil {
		logger.Log.Warnw("Failed to update last sync time", "table", tableName, "error", err)
	}

	stats.EndTime = time.Now()
	stats.Duration = stats.EndTime.Sub(stats.StartTime)

	logger.Log.Infow("Table incremental migration completed",
		"table", tableName,
		"rows_upserted", stats.RowsWritten,
		"duration_sec", stats.Duration.Seconds(),
	)

	return stats, nil
}

func (m *Manager) Validate(ctx context.Context, tables []string) error {
	logger.Log.Info("Validating migration setup")

	if err := m.connMgr.HealthCheck(ctx); err != nil {
		return fmt.Errorf("health check failed: %w", err)
	}

	if len(tables) == 0 {
		var err error
		tables, err = m.inspector.GetAllTables(ctx, m.cfg.Migration.ExcludeTables)
		if err != nil {
			return fmt.Errorf("failed to get tables: %w", err)
		}
	}

	for _, tableName := range tables {
		_, err := m.inspector.GetTableInfo(ctx, tableName)
		if err != nil {
			return fmt.Errorf("failed to validate table %s: %w", tableName, err)
		}
	}

	logger.Log.Info("Validation completed successfully")
	return nil
}
