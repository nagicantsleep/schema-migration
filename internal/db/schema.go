package db

import (
	"context"
	"fmt"
	"sort"

	"kantok-migration-worker/internal/logger"

	"github.com/jackc/pgx/v5/pgxpool"
)

type TableInfo struct {
	Name       string
	Columns    []ColumnInfo
	PrimaryKey []string
	ForeignKeys []ForeignKeyInfo
}

type ColumnInfo struct {
	Name         string
	DataType     string
	IsNullable   bool
	DefaultValue *string
}

type ForeignKeyInfo struct {
	ConstraintName   string
	ColumnName       string
	ReferencedTable  string
	ReferencedColumn string
}

type SchemaInspector struct {
	pool *pgxpool.Pool
}

func NewSchemaInspector(pool *pgxpool.Pool) *SchemaInspector {
	return &SchemaInspector{pool: pool}
}

func (si *SchemaInspector) GetAllTables(ctx context.Context, excludeTables []string) ([]string, error) {
	query := `
		SELECT tablename 
		FROM pg_catalog.pg_tables 
		WHERE schemaname = 'public'
		ORDER BY tablename
	`

	rows, err := si.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query tables: %w", err)
	}
	defer rows.Close()

	excludeMap := make(map[string]bool)
	for _, table := range excludeTables {
		excludeMap[table] = true
	}

	var tables []string
	for rows.Next() {
		var tableName string
		if err := rows.Scan(&tableName); err != nil {
			return nil, fmt.Errorf("failed to scan table name: %w", err)
		}
		if !excludeMap[tableName] {
			tables = append(tables, tableName)
		}
	}

	logger.Log.Infow("Discovered tables", "count", len(tables), "tables", tables)
	return tables, nil
}

func (si *SchemaInspector) GetTableInfo(ctx context.Context, tableName string) (*TableInfo, error) {
	info := &TableInfo{Name: tableName}

	columns, err := si.getColumns(ctx, tableName)
	if err != nil {
		return nil, err
	}
	info.Columns = columns

	primaryKey, err := si.getPrimaryKey(ctx, tableName)
	if err != nil {
		return nil, err
	}
	info.PrimaryKey = primaryKey

	foreignKeys, err := si.getForeignKeys(ctx, tableName)
	if err != nil {
		return nil, err
	}
	info.ForeignKeys = foreignKeys

	return info, nil
}

func (si *SchemaInspector) getColumns(ctx context.Context, tableName string) ([]ColumnInfo, error) {
	query := `
		SELECT 
			column_name, 
			data_type, 
			is_nullable,
			column_default
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1
		ORDER BY ordinal_position
	`

	rows, err := si.pool.Query(ctx, query, tableName)
	if err != nil {
		return nil, fmt.Errorf("failed to query columns for table %s: %w", tableName, err)
	}
	defer rows.Close()

	var columns []ColumnInfo
	for rows.Next() {
		var col ColumnInfo
		var isNullable string
		if err := rows.Scan(&col.Name, &col.DataType, &isNullable, &col.DefaultValue); err != nil {
			return nil, fmt.Errorf("failed to scan column info: %w", err)
		}
		col.IsNullable = isNullable == "YES"
		columns = append(columns, col)
	}

	return columns, nil
}

func (si *SchemaInspector) getPrimaryKey(ctx context.Context, tableName string) ([]string, error) {
	query := `
		SELECT a.attname
		FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = $1::regclass AND i.indisprimary
		ORDER BY a.attnum
	`

	rows, err := si.pool.Query(ctx, query, tableName)
	if err != nil {
		return nil, fmt.Errorf("failed to query primary key for table %s: %w", tableName, err)
	}
	defer rows.Close()

	var primaryKey []string
	for rows.Next() {
		var colName string
		if err := rows.Scan(&colName); err != nil {
			return nil, fmt.Errorf("failed to scan primary key column: %w", err)
		}
		primaryKey = append(primaryKey, colName)
	}

	return primaryKey, nil
}

func (si *SchemaInspector) getForeignKeys(ctx context.Context, tableName string) ([]ForeignKeyInfo, error) {
	query := `
		SELECT
			tc.constraint_name,
			kcu.column_name,
			ccu.table_name AS referenced_table,
			ccu.column_name AS referenced_column
		FROM information_schema.table_constraints AS tc
		JOIN information_schema.key_column_usage AS kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		JOIN information_schema.constraint_column_usage AS ccu
			ON ccu.constraint_name = tc.constraint_name
			AND ccu.table_schema = tc.table_schema
		WHERE tc.constraint_type = 'FOREIGN KEY'
			AND tc.table_name = $1
			AND tc.table_schema = 'public'
	`

	rows, err := si.pool.Query(ctx, query, tableName)
	if err != nil {
		return nil, fmt.Errorf("failed to query foreign keys for table %s: %w", tableName, err)
	}
	defer rows.Close()

	var foreignKeys []ForeignKeyInfo
	for rows.Next() {
		var fk ForeignKeyInfo
		if err := rows.Scan(&fk.ConstraintName, &fk.ColumnName, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, fmt.Errorf("failed to scan foreign key info: %w", err)
		}
		foreignKeys = append(foreignKeys, fk)
	}

	return foreignKeys, nil
}

func (si *SchemaInspector) GetMigrationOrder(ctx context.Context, tables []string) ([]string, error) {
	dependencies := make(map[string][]string)
	
	for _, table := range tables {
		info, err := si.GetTableInfo(ctx, table)
		if err != nil {
			return nil, err
		}
		
		for _, fk := range info.ForeignKeys {
			if contains(tables, fk.ReferencedTable) {
				dependencies[table] = append(dependencies[table], fk.ReferencedTable)
			}
		}
	}

	ordered, err := topologicalSort(tables, dependencies)
	if err != nil {
		return nil, fmt.Errorf("failed to determine migration order: %w", err)
	}

	logger.Log.Infow("Migration order determined", "order", ordered)
	return ordered, nil
}

func topologicalSort(tables []string, dependencies map[string][]string) ([]string, error) {
	inDegree := make(map[string]int)
	for _, table := range tables {
		inDegree[table] = 0
	}

	for _, deps := range dependencies {
		for _, dep := range deps {
			inDegree[dep]++
		}
	}

	var queue []string
	for _, table := range tables {
		if inDegree[table] == 0 {
			queue = append(queue, table)
		}
	}

	sort.Strings(queue)

	var result []string
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		result = append(result, current)

		for dependent, deps := range dependencies {
			if contains(deps, current) {
				inDegree[dependent]--
				if inDegree[dependent] == 0 {
					queue = append(queue, dependent)
					sort.Strings(queue)
				}
			}
		}
	}

	if len(result) != len(tables) {
		return nil, fmt.Errorf("circular dependency detected in tables")
	}

	return result, nil
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}
