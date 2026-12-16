package postgres

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"postagent/ports"
)

// Миграции лежат рядом, в этой же папке (*.sql), применяются по порядку имён файлов.
//
//go:embed *.sql
var migrationFiles embed.FS

type DB struct {
	pool *pgxpool.Pool
}

// Проверка на этапе компиляции: адаптеры реализуют интерфейсы из ports.
var (
	_ ports.DraftRepo  = (*Drafts)(nil)
	_ ports.CourseRepo = (*Courses)(nil)
	_ ports.StyleRepo  = (*Styles)(nil)
	_ ports.PostRepo   = (*Posts)(nil)
	_ ports.TopicRepo  = (*TopicRoutes)(nil)
)

func Connect(ctx context.Context, url string) (*DB, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

func (db *DB) Close() { db.pool.Close() }

func (db *DB) Drafts() *Drafts           { return &Drafts{db: db} }
func (db *DB) Courses() *Courses         { return &Courses{db: db} }
func (db *DB) Styles() *Styles           { return &Styles{db: db} }
func (db *DB) Posts() *Posts             { return &Posts{db: db} }
func (db *DB) TopicRoutes() *TopicRoutes { return &TopicRoutes{db: db} }

// Migrate применяет ещё не применённые миграции; каждая — в своей транзакции.
func (db *DB) Migrate(ctx context.Context) error {
	if _, err := db.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name       TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("schema_migrations: %w", err)
	}

	entries, err := migrationFiles.ReadDir(".")
	if err != nil {
		return err
	}
	for _, e := range entries { // ReadDir отдаёт файлы, отсортированные по имени
		name := e.Name()

		var done bool
		if err := db.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}

		body, err := migrationFiles.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := db.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("миграция %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func nullZero(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
