package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"hop.top/kit/domain"
	"hop.top/kit/sqlstore"
)

// sortPattern validates Sort values: column name optionally followed by
// ASC or DESC. Only letters and underscores are allowed for column names.
var sortPattern = regexp.MustCompile(`^[a-zA-Z_]+( (?i:ASC|DESC))?$`)

// ScanFunc converts a sql.Row into an entity of type T.
type ScanFunc[T domain.Entity] func(*sql.Row) (T, error)

// ScanRowsFunc converts a sql.Rows cursor into an entity of type T.
type ScanRowsFunc[T domain.Entity] func(*sql.Rows) (T, error)

// BindFunc returns ordered column names and their values for an entity,
// suitable for INSERT or UPDATE statements.
type BindFunc[T domain.Entity] func(T) (cols []string, vals []any)

// SQLiteRepository is a generic Repository backed by a sqlstore.Store.
type SQLiteRepository[T domain.Entity] struct {
	db       *sql.DB
	table    string
	scan     ScanFunc[T]
	scanRows ScanRowsFunc[T]
	bind     BindFunc[T]
}

// NewSQLiteRepository creates a repository for the given table.
//
// The store's DB() is used for all queries. The caller must provide:
//   - scan: converts a single *sql.Row to T
//   - scanRows: converts a *sql.Rows cursor to T
//   - bind: extracts column names + values from T for INSERT/UPDATE
func NewSQLiteRepository[T domain.Entity](
	store *sqlstore.Store,
	table string,
	scan ScanFunc[T],
	scanRows ScanRowsFunc[T],
	bind BindFunc[T],
) *SQLiteRepository[T] {
	return &SQLiteRepository[T]{
		db:       store.DB(),
		table:    table,
		scan:     scan,
		scanRows: scanRows,
		bind:     bind,
	}
}

// Create inserts a new entity. Returns ErrConflict on primary key collision.
func (r *SQLiteRepository[T]) Create(ctx context.Context, entity *T) error {
	cols, vals := r.bind(*entity)
	placeholders := make([]string, len(cols))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		r.table,
		strings.Join(cols, ", "),
		strings.Join(placeholders, ", "),
	)
	_, err := r.db.ExecContext(ctx, q, vals...)
	if err != nil && isUniqueViolation(err) {
		return fmt.Errorf("%w: %s", domain.ErrConflict, err)
	}
	return err
}

// Get retrieves an entity by primary key (first bind column = "id").
func (r *SQLiteRepository[T]) Get(ctx context.Context, id string) (*T, error) {
	q := fmt.Sprintf("SELECT * FROM %s WHERE id = ?", r.table)
	row := r.db.QueryRowContext(ctx, q, id)
	entity, err := r.scan(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &entity, nil
}

// List queries entities with optional pagination, sorting, and search.
func (r *SQLiteRepository[T]) List(ctx context.Context, qp domain.Query) ([]T, error) {
	var (
		where string
		args  []any
		parts []string
	)
	base := fmt.Sprintf("SELECT * FROM %s", r.table)

	if qp.Search != "" {
		where = " WHERE id LIKE ?"
		args = append(args, "%"+qp.Search+"%")
	}

	parts = append(parts, base+where)

	if qp.Sort != "" {
		if !sortPattern.MatchString(qp.Sort) {
			return nil, fmt.Errorf(
				"%w: invalid sort %q (must be column_name [ASC|DESC])",
				domain.ErrValidation, qp.Sort,
			)
		}
		parts = append(parts, fmt.Sprintf("ORDER BY %s", qp.Sort))
	}
	if qp.Limit > 0 {
		parts = append(parts, fmt.Sprintf("LIMIT %d", qp.Limit))
	}
	if qp.Offset > 0 {
		parts = append(parts, fmt.Sprintf("OFFSET %d", qp.Offset))
	}

	q := strings.Join(parts, " ")
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []T
	for rows.Next() {
		entity, err := r.scanRows(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, entity)
	}
	return result, rows.Err()
}

// Update replaces an existing entity. Returns ErrNotFound if absent.
func (r *SQLiteRepository[T]) Update(ctx context.Context, entity *T) error {
	cols, vals := r.bind(*entity)
	sets := make([]string, 0, len(cols))
	var id string
	var idFound bool
	var updateVals []any
	for i, col := range cols {
		if col == "id" {
			v, ok := vals[i].(string)
			if !ok {
				return fmt.Errorf(
					"%w: id column must be a string, got %T",
					domain.ErrValidation, vals[i],
				)
			}
			id = v
			idFound = true
			continue
		}
		sets = append(sets, fmt.Sprintf("%s = ?", col))
		updateVals = append(updateVals, vals[i])
	}
	if !idFound {
		return fmt.Errorf("%w: bind did not return an id column", domain.ErrValidation)
	}
	updateVals = append(updateVals, id)
	q := fmt.Sprintf("UPDATE %s SET %s WHERE id = ?",
		r.table, strings.Join(sets, ", "))

	res, err := r.db.ExecContext(ctx, q, updateVals...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Delete removes an entity by ID. Returns ErrNotFound if absent.
func (r *SQLiteRepository[T]) Delete(ctx context.Context, id string) error {
	q := fmt.Sprintf("DELETE FROM %s WHERE id = ?", r.table)
	res, err := r.db.ExecContext(ctx, q, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// isUniqueViolation checks if the error is a SQLite UNIQUE constraint failure.
func isUniqueViolation(err error) bool {
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}
