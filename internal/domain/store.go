package domain

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"hop.top/kit/go/runtime/domain"
	domsql "hop.top/kit/go/runtime/domain/sqlite"
	"hop.top/kit/go/storage/sqlstore"
)

const podMigrateSQL = `CREATE TABLE IF NOT EXISTS pods (
	id           TEXT PRIMARY KEY,
	name         TEXT NOT NULL,
	provider     TEXT NOT NULL,
	status       TEXT NOT NULL,
	active       INTEGER NOT NULL DEFAULT 0,
	spec_json    TEXT NOT NULL DEFAULT '{}',
	metadata_json TEXT NOT NULL DEFAULT '{}',
	created_at   TEXT NOT NULL,
	updated_at   TEXT NOT NULL,
	destroyed_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_pods_provider ON pods(provider);
CREATE INDEX IF NOT EXISTS idx_pods_status ON pods(status);`

// Compile-time check.
var _ PodRepository = (*SQLitePodRepository)(nil)

// SQLitePodRepository implements PodRepository using kit/domain
// SQLiteRepository[Pod] for CRUD, adding pod-specific queries.
type SQLitePodRepository struct {
	*domsql.SQLiteRepository[Pod]
	db *sql.DB
}

// OpenPodStore opens (or creates) a SQLite database and returns
// a ready-to-use PodRepository.
func OpenPodStore(path string) (*SQLitePodRepository, error) {
	store, err := sqlstore.Open(path, sqlstore.Options{
		MigrateSQL: podMigrateSQL,
	})
	if err != nil {
		return nil, fmt.Errorf("open pod store: %w", err)
	}

	repo := domsql.NewSQLiteRepository[Pod](
		store, "pods", scanPod, scanPodRows, bindPod,
	)

	return &SQLitePodRepository{
		SQLiteRepository: repo,
		db:               store.DB(),
	}, nil
}

// ListByProvider returns pods matching the given provider.
func (r *SQLitePodRepository) ListByProvider(
	ctx context.Context, p PodProvider,
) ([]Pod, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, name, provider, status, active,
		 spec_json, metadata_json, created_at, updated_at,
		 destroyed_at FROM pods WHERE provider = ?`,
		p.String(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pods []Pod
	for rows.Next() {
		pod, err := scanPodRows(rows)
		if err != nil {
			return nil, err
		}
		pods = append(pods, pod)
	}
	return pods, rows.Err()
}

// SetActive clears all active flags then sets the given pod.
func (r *SQLitePodRepository) SetActive(
	ctx context.Context, id string,
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err := tx.ExecContext(ctx,
		`UPDATE pods SET active = 0 WHERE active = 1`,
	); err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE pods SET active = 1 WHERE id = ? AND status != ?`,
		id, StatusDestroyed.String(),
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit()
}

// GetActive returns the currently active pod, or ErrNotFound.
func (r *SQLitePodRepository) GetActive(
	ctx context.Context,
) (*Pod, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT id, name, provider, status, active,
		 spec_json, metadata_json, created_at, updated_at,
		 destroyed_at FROM pods WHERE active = 1`,
	)
	pod, err := scanPod(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &pod, nil
}

// --- scan/bind helpers ---

func scanPod(row *sql.Row) (Pod, error) {
	var p Pod
	var provider, status, specJSON, metaJSON, createdAt, updatedAt string
	var destroyedAt sql.NullString

	err := row.Scan(
		&p.ID, &p.Name, &provider, &status, &p.Active,
		&specJSON, &metaJSON, &createdAt, &updatedAt,
		&destroyedAt,
	)
	if err != nil {
		return p, err
	}
	return hydratePod(p, provider, status, specJSON, metaJSON,
		createdAt, updatedAt, destroyedAt)
}

func scanPodRows(rows *sql.Rows) (Pod, error) {
	var p Pod
	var provider, status, specJSON, metaJSON, createdAt, updatedAt string
	var destroyedAt sql.NullString

	err := rows.Scan(
		&p.ID, &p.Name, &provider, &status, &p.Active,
		&specJSON, &metaJSON, &createdAt, &updatedAt,
		&destroyedAt,
	)
	if err != nil {
		return p, err
	}
	return hydratePod(p, provider, status, specJSON, metaJSON,
		createdAt, updatedAt, destroyedAt)
}

func hydratePod(
	p Pod,
	provider, status, specJSON, metaJSON string,
	createdAt, updatedAt string,
	destroyedAt sql.NullString,
) (Pod, error) {
	// Unmarshal JSON first, then override provider/status from
	// indexed columns (authoritative over JSON blob).
	if err := json.Unmarshal([]byte(specJSON), &p.Spec); err != nil {
		return p, fmt.Errorf("unmarshal spec: %w", err)
	}

	if err := json.Unmarshal([]byte(metaJSON), &p.Metadata); err != nil {
		return p, fmt.Errorf("unmarshal metadata: %w", err)
	}

	prov, err := ParsePodProvider(provider)
	if err != nil {
		return p, err
	}
	p.Spec.Provider = prov

	st, err := ParsePodStatus(status)
	if err != nil {
		return p, err
	}
	p.Status = st

	p.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return p, fmt.Errorf("parse created_at: %w", err)
	}

	p.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return p, fmt.Errorf("parse updated_at: %w", err)
	}

	if destroyedAt.Valid {
		t, err := time.Parse(time.RFC3339, destroyedAt.String)
		if err != nil {
			return p, fmt.Errorf("parse destroyed_at: %w", err)
		}
		p.DestroyedAt = &t
	}

	return p, nil
}

func bindPod(p Pod) ([]string, []any) {
	specJSON, err := json.Marshal(p.Spec)
	if err != nil {
		panic(fmt.Sprintf("marshal pod spec: %v", err))
	}
	metaJSON, err := json.Marshal(p.Metadata)
	if err != nil {
		panic(fmt.Sprintf("marshal pod metadata: %v", err))
	}

	var destroyedAt *string
	if p.DestroyedAt != nil {
		s := p.DestroyedAt.Format(time.RFC3339)
		destroyedAt = &s
	}

	cols := []string{
		"id", "name", "provider", "status", "active",
		"spec_json", "metadata_json",
		"created_at", "updated_at", "destroyed_at",
	}
	vals := []any{
		p.ID, p.Name, p.Spec.Provider.String(), p.Status.String(),
		p.Active, string(specJSON), string(metaJSON),
		p.CreatedAt.Format(time.RFC3339),
		p.UpdatedAt.Format(time.RFC3339),
		destroyedAt,
	}
	return cols, vals
}
