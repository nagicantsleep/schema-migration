package reader

import (
	"context"
	"fmt"
	"time"

	"kantok-migration-worker/internal/logger"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DataReader struct {
	pool      *pgxpool.Pool
	batchSize int
}

func NewDataReader(pool *pgxpool.Pool, batchSize int) *DataReader {
	return &DataReader{
		pool:      pool,
		batchSize: batchSize,
	}
}

type ReadResult struct {
	TableName string
	Rows      []map[string]interface{}
	Columns   []string
	HasMore   bool
}

func (dr *DataReader) ReadFull(ctx context.Context, tableName string, offset int) (*ReadResult, error) {
	query := fmt.Sprintf("SELECT * FROM %s ORDER BY 1 LIMIT $1 OFFSET $2", pgx.Identifier{tableName}.Sanitize())
	
	return dr.executeQuery(ctx, tableName, query, dr.batchSize, offset)
}

func (dr *DataReader) ReadIncremental(ctx context.Context, tableName string, lastModifiedColumn string, lastSyncTime time.Time, offset int) (*ReadResult, error) {
	query := fmt.Sprintf(
		"SELECT * FROM %s WHERE %s > $1 ORDER BY %s LIMIT $2 OFFSET $3",
		pgx.Identifier{tableName}.Sanitize(),
		pgx.Identifier{lastModifiedColumn}.Sanitize(),
		pgx.Identifier{lastModifiedColumn}.Sanitize(),
	)
	
	return dr.executeQueryWithTime(ctx, tableName, query, lastSyncTime, dr.batchSize, offset)
}

func (dr *DataReader) executeQuery(ctx context.Context, tableName, query string, args ...interface{}) (*ReadResult, error) {
	startTime := time.Now()
	
	rows, err := dr.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query table %s: %w", tableName, err)
	}
	defer rows.Close()

	columns := []string{}
	for _, fieldDesc := range rows.FieldDescriptions() {
		columns = append(columns, string(fieldDesc.Name))
	}

	var data []map[string]interface{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, fmt.Errorf("failed to scan row: %w", err)
		}

		rowData := make(map[string]interface{})
		for i, col := range columns {
			rowData[col] = values[i]
		}
		data = append(data, rowData)
	}

	if rows.Err() != nil {
		return nil, fmt.Errorf("error iterating rows: %w", rows.Err())
	}

	duration := time.Since(startTime)
	logger.Log.Debugw("Read batch from table",
		"table", tableName,
		"rows", len(data),
		"duration_ms", duration.Milliseconds(),
	)

	return &ReadResult{
		TableName: tableName,
		Rows:      data,
		Columns:   columns,
		HasMore:   len(data) == dr.batchSize,
	}, nil
}

func (dr *DataReader) executeQueryWithTime(ctx context.Context, tableName, query string, lastSyncTime time.Time, limit, offset int) (*ReadResult, error) {
	startTime := time.Now()
	
	rows, err := dr.pool.Query(ctx, query, lastSyncTime, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to query table %s: %w", tableName, err)
	}
	defer rows.Close()

	columns := []string{}
	for _, fieldDesc := range rows.FieldDescriptions() {
		columns = append(columns, string(fieldDesc.Name))
	}

	var data []map[string]interface{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, fmt.Errorf("failed to scan row: %w", err)
		}

		rowData := make(map[string]interface{})
		for i, col := range columns {
			rowData[col] = values[i]
		}
		data = append(data, rowData)
	}

	if rows.Err() != nil {
		return nil, fmt.Errorf("error iterating rows: %w", rows.Err())
	}

	duration := time.Since(startTime)
	logger.Log.Debugw("Read incremental batch from table",
		"table", tableName,
		"rows", len(data),
		"since", lastSyncTime,
		"duration_ms", duration.Milliseconds(),
	)

	return &ReadResult{
		TableName: tableName,
		Rows:      data,
		Columns:   columns,
		HasMore:   len(data) == dr.batchSize,
	}, nil
}

func (dr *DataReader) GetRowCount(ctx context.Context, tableName string) (int64, error) {
	query := fmt.Sprintf("SELECT COUNT(*) FROM %s", pgx.Identifier{tableName}.Sanitize())
	
	var count int64
	err := dr.pool.QueryRow(ctx, query).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count rows in table %s: %w", tableName, err)
	}
	
	return count, nil
}

func (dr *DataReader) HasColumn(ctx context.Context, tableName, columnName string) (bool, error) {
	query := `
		SELECT EXISTS (
			SELECT 1 
			FROM information_schema.columns 
			WHERE table_schema = 'public' 
			AND table_name = $1 
			AND column_name = $2
		)
	`
	
	var exists bool
	err := dr.pool.QueryRow(ctx, query, tableName, columnName).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check column existence: %w", err)
	}
	
	return exists, nil
}
