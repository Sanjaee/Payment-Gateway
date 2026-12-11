package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const NotifyChannel = "btc_gateway_events"

type Repository struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Pool() *pgxpool.Pool {
	return r.pool
}

func (r *Repository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r *Repository) ApplyMigrations(ctx context.Context, dir string) error {
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Release()

	const migrationLockID int64 = 84001001
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLockID); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLockID) }()

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read migrations dir %q: %w", dir, err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".up.sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open migrations root %q: %w", dir, err)
	}
	defer root.Close()

	for _, fname := range files {
		var exists bool
		err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, fname).Scan(&exists)
		if err != nil {
			return err
		}
		if exists {
			continue
		}

		sqlBytes, err := root.ReadFile(fname)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", fname, err)
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("execute migration %s: %w", fname, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, fname); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) NotifyEvent(ctx context.Context, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, string(raw))
	return err
}

type AuditLogInput struct {
	UserID       *uuid.UUID
	MerchantID   *uuid.UUID
	Network      string
	ActorType    string
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	IPAddress    string
	UserAgent    string
	Metadata     map[string]any
}

func InsertAuditTx(ctx context.Context, tx pgx.Tx, in AuditLogInput) error {
	if in.Metadata == nil {
		in.Metadata = map[string]any{}
	}
	metaJSON, err := json.Marshal(in.Metadata)
	if err != nil {
		return err
	}
	if in.Network == "" {
		in.Network = "regtest"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (
			user_id, merchant_id, network, actor_type, actor_id,
			action, resource_type, resource_id, ip_address, user_agent, metadata
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
	`, in.UserID, in.MerchantID, in.Network, in.ActorType, in.ActorID,
		in.Action, in.ResourceType, in.ResourceID, in.IPAddress, in.UserAgent, metaJSON)
	return err
}

func (r *Repository) InsertAudit(ctx context.Context, in AuditLogInput) error {
	if in.Metadata == nil {
		in.Metadata = map[string]any{}
	}
	metaJSON, err := json.Marshal(in.Metadata)
	if err != nil {
		return err
	}
	if in.Network == "" {
		in.Network = "regtest"
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO audit_logs (
			user_id, merchant_id, network, actor_type, actor_id,
			action, resource_type, resource_id, ip_address, user_agent, metadata
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
	`, in.UserID, in.MerchantID, in.Network, in.ActorType, in.ActorID,
		in.Action, in.ResourceType, in.ResourceID, in.IPAddress, in.UserAgent, metaJSON)
	return err
}
