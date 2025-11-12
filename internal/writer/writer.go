package writer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kantok-migration-worker/internal/logger"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DataWriter struct {
	pool *pgxpool.Pool
}

func NewDataWriter(pool *pgxpool.Pool) *DataWriter {
	return &DataWriter{pool: pool}
}

func (dw *DataWriter) TruncateTable(ctx context.Context, tableName string) error {
	query := fmt.Sprintf("TRUNCATE TABLE %s CASCADE", pgx.Identifier{tableName}.Sanitize())
	
	startTime := time.Now()
	_, err := dw.pool.Exec(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to truncate table %s: %w", tableName, err)
	}
	
	duration := time.Since(startTime)
	logger.Log.Infow("Table truncated",
		"table", tableName,
		"duration_ms", duration.Milliseconds(),
	)
	
	return nil
}

func (dw *DataWriter) WriteBatch(ctx context.Context, tableName string, rows []map[string]interface{}, columns []string) error {
	if len(rows) == 0 {
		return nil
	}

	tx, err := dw.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	startTime := time.Now()
	
	columnNames := make([]string, len(columns))
	for i, col := range columns {
		columnNames[i] = pgx.Identifier{col}.Sanitize()
	}

	placeholders := make([]string, len(columns))
	for i := range columns {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}

	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		pgx.Identifier{tableName}.Sanitize(),
		strings.Join(columnNames, ", "),
		strings.Join(placeholders, ", "),
	)

	batch := &pgx.Batch{}
	for _, row := range rows {
		values := make([]interface{}, len(columns))
		for i, col := range columns {
			values[i] = row[col]
		}
		batch.Queue(query, values...)
	}

	results := tx.SendBatch(ctx, batch)
	defer results.Close()

	for i := 0; i < len(rows); i++ {
		_, err := results.Exec()
		if err != nil {
			return fmt.Errorf("failed to insert row %d: %w", i, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	duration := time.Since(startTime)
	logger.Log.Debugw("Batch written to table",
		"table", tableName,
		"rows", len(rows),
		"duration_ms", duration.Milliseconds(),
	)

	return nil
}

func (dw *DataWriter) UpsertBatch(ctx context.Context, tableName string, rows []map[string]interface{}, columns []string, primaryKey []string) error {
	if len(rows) == 0 {
		return nil
	}

	if len(primaryKey) == 0 {
		return fmt.Errorf("primary key is required for upsert operation")
	}

	tx, err := dw.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	startTime := time.Now()

	columnNames := make([]string, len(columns))
	for i, col := range columns {
		columnNames[i] = pgx.Identifier{col}.Sanitize()
	}

	placeholders := make([]string, len(columns))
	for i := range columns {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}

	updateSet := []string{}
	for _, col := range columns {
		isInPrimaryKey := false
		for _, pk := range primaryKey {
			if col == pk {
				isInPrimaryKey = true
				break
			}
		}
		if !isInPrimaryKey {
			updateSet = append(updateSet, fmt.Sprintf("%s = EXCLUDED.%s",
				pgx.Identifier{col}.Sanitize(),
				pgx.Identifier{col}.Sanitize(),
			))
		}
	}

	conflictColumns := make([]string, len(primaryKey))
	for i, pk := range primaryKey {
		conflictColumns[i] = pgx.Identifier{pk}.Sanitize()
	}

	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s) ON CONFLICT (%s) DO UPDATE SET %s",
		pgx.Identifier{tableName}.Sanitize(),
		strings.Join(columnNames, ", "),
		strings.Join(placeholders, ", "),
		strings.Join(conflictColumns, ", "),
		strings.Join(updateSet, ", "),
	)

	batch := &pgx.Batch{}
	for _, row := range rows {
		values := make([]interface{}, len(columns))
		for i, col := range columns {
			values[i] = row[col]
		}
		batch.Queue(query, values...)
	}

	results := tx.SendBatch(ctx, batch)
	defer results.Close()

	for i := 0; i < len(rows); i++ {
		_, err := results.Exec()
		if err != nil {
			return fmt.Errorf("failed to upsert row %d: %w", i, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	duration := time.Since(startTime)
	logger.Log.Debugw("Batch upserted to table",
		"table", tableName,
		"rows", len(rows),
		"duration_ms", duration.Milliseconds(),
	)

	return nil
}

func (dw *DataWriter) DisableForeignKeys(ctx context.Context) error {
	query := "SET session_replication_role = replica"
	_, err := dw.pool.Exec(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to disable foreign key constraints: %w", err)
	}
	logger.Log.Info("Foreign key constraints disabled")
	return nil
}

func (dw *DataWriter) EnableForeignKeys(ctx context.Context) error {
	query := "SET session_replication_role = DEFAULT"
	_, err := dw.pool.Exec(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to enable foreign key constraints: %w", err)
	}
	logger.Log.Info("Foreign key constraints enabled")
	return nil
}

func (dw *DataWriter) GetRowCount(ctx context.Context, tableName string) (int64, error) {
	query := fmt.Sprintf("SELECT COUNT(*) FROM %s", pgx.Identifier{tableName}.Sanitize())
	
	var count int64
	err := dw.pool.QueryRow(ctx, query).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count rows in table %s: %w", tableName, err)
	}
	
	return count, nil
}
