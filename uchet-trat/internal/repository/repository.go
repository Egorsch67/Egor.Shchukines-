package repository

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

var ErrNotFound = errors.New("запись не найдена")

type ExpenseRepository struct {
	db *sql.DB
}

func Open(ctx context.Context, path, remote, token string) (*ExpenseRepository, error) {
	driver := "sqlite"
	var dsn string
	if remote != "" {
		driver = "libsql"
		u, err := url.Parse(remote)
		if err != nil || u.Host == "" || u.User != nil {
			return nil, errors.New("некорректный TURSO_DATABASE_URL")
		}
		q := u.Query()
		q.Set("authToken", token)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		path, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			return nil, err
		}
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
		q := url.Values{"_pragma": {"foreign_keys(1)", "busy_timeout(5000)", "journal_mode(WAL)"}, "_txlock": {"immediate"}}
		u.RawQuery = q.Encode()
		dsn = u.String()
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		if remote != "" {
			return nil, errors.New("не удалось открыть подключение libSQL")
		}
		return nil, err
	}
	db.SetMaxOpenConns(1)
	repo := &ExpenseRepository{db: db}
	if err := repo.migrate(ctx); err != nil {
		_ = db.Close()
		if remote != "" {
			return nil, errors.New("не удалось инициализировать libSQL. Проверьте URL, токен и доступ к базе")
		}
		return nil, fmt.Errorf("миграции: %w", err)
	}
	return repo, nil
}

func (r *ExpenseRepository) Close() error { return r.db.Close() }

func (r *ExpenseRepository) migrate(ctx context.Context) error {
	if _, err := r.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY)"); err != nil {
		return err
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	for _, file := range files {
		var version string
		err := r.db.QueryRowContext(ctx, "SELECT version FROM schema_migrations WHERE version=?", file.Name()).Scan(&version)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := r.applyMigration(ctx, file.Name()); err != nil {
			return fmt.Errorf("%s: %w", file.Name(), err)
		}
	}
	return nil
}

func (r *ExpenseRepository) applyMigration(ctx context.Context, name string) error {
	body, err := migrations.ReadFile("migrations/" + name)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version) VALUES (?) ON CONFLICT DO NOTHING", name)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed > 0 {
		// The embedded migrations contain plain SQL statements without semicolons inside literals.
		for _, stmt := range strings.Split(string(body), ";") {
			if stmt = strings.TrimSpace(stmt); stmt != "" {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}

func requireChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrNotFound
	}
	return err
}
