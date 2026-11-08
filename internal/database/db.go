package database

import (
	"cmp"
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

// migrations : les fichiers NNN_*.sql, appliqués dans l'ordre de leur nom
//
//go:embed migrations/*.sql
var migrations embed.FS

type DB struct {
	*sql.DB
}

// EnvDSN : la base décrite par les variables DB_HOST, DB_PORT, DB_NAME,
// DB_USER et DB_PASSWORD (défauts : la base locale de développement)
func EnvDSN() string {
	env := func(key, def string) string { return cmp.Or(os.Getenv(key), def) }
	return fmt.Sprintf("host=%s port=%s dbname=%s user=%s password=%s sslmode=disable",
		env("DB_HOST", "localhost"), env("DB_PORT", "5432"), env("DB_NAME", "symphony"),
		env("DB_USER", "symphony"), env("DB_PASSWORD", "symphony123"))
}

// Connect ouvre la base dsn
func Connect(dsn string) (*DB, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	// La base peut démarrer en même temps que Symphony (Kubernetes, compose) :
	// on l'attend une minute avant d'abandonner
	deadline := time.Now().Add(time.Minute)
	for {
		err := db.Ping()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("ping: %w", err)
		}
		slog.Warn("PostgreSQL pas encore joignable, nouvel essai dans 2 s", "error", err)
		time.Sleep(2 * time.Second)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	slog.Info("PostgreSQL connecté")
	return &DB{db}, nil
}

func (db *DB) Migrate() error {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	sort.Strings(files)

	// Une seule migration à la fois : deux instances (ou deux tests) qui
	// démarrent ensemble sur une base neuve créeraient les mêmes tables en
	// même temps. Verrou consultatif PostgreSQL, tenu par une connexion dédiée.
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationLock); err != nil {
		return fmt.Errorf("migrations: verrou: %w", err)
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, migrationLock)

	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(50) PRIMARY KEY, applied_at TIMESTAMPTZ DEFAULT NOW())`); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	for _, file := range files {
		version, _, _ := strings.Cut(path.Base(file), "_")
		var exists bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&exists); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if exists {
			continue
		}
		sql, err := migrations.ReadFile(file)
		if err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := conn.ExecContext(ctx, string(sql)); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES($1) ON CONFLICT DO NOTHING`, version); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		slog.Info("migration appliquée", "version", version)
	}
	return nil
}

// migrationLock : clé du verrou consultatif des migrations
const migrationLock = 7_171_100
