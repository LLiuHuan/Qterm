package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"
)

var (
	ErrSchemaTooNew = errors.New("database schema is newer than this application")

	//go:embed migrations/*.sql
	migrationFiles embed.FS
)

func runMigrations(ctx context.Context, store *Store) error {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}

	var current int
	if err := store.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		slog.Error("schema version read failed",
			"event", "store.migration.failed",
			"stage", "read_version",
			"error", err)
		return fmt.Errorf("read schema version: %w", err)
	}
	if current > len(entries) {

		slog.Error("schema version is newer than application",
			"event", "store.migration.failed",
			"stage", "version_mismatch",
			"from", current,
			"to", len(entries),
			"error", ErrSchemaTooNew)
		return fmt.Errorf("schema version %d exceeds supported version %d: %w", current, len(entries), ErrSchemaTooNew)
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		slog.Error("migration transaction begin failed",
			"event", "store.migration.failed",
			"stage", "begin",
			"from", current,
			"error", err)
		return fmt.Errorf("begin migration transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	foreignKeysOffVersions := map[int]bool{52: true}

	for i := current; i < len(entries); i++ {
		entry := entries[i]
		wantVersion := i + 1
		version, err := migrationVersion(entry.Name())
		if err != nil {
			return err
		}
		if version != wantVersion {
			return fmt.Errorf("migration %q has version %d, want %d", entry.Name(), version, wantVersion)
		}

		migration, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}
		if foreignKeysOffVersions[version] {
			if err := tx.Commit(); err != nil {
				slog.Error("migration commit failed",
					"event", "store.migration.failed",
					"stage", "commit",
					"from", current,
					"to", version-1,
					"error", err)
				return fmt.Errorf("commit migrations before %q: %w", entry.Name(), err)
			}
			if err := store.applyMigrationWithForeignKeysOff(ctx, version, entry.Name(), migration); err != nil {
				return err
			}
			tx, err = store.db.BeginTx(ctx, nil)
			if err != nil {
				slog.Error("migration transaction begin failed",
					"event", "store.migration.failed",
					"stage", "begin",
					"from", version,
					"error", err)
				return fmt.Errorf("begin migration transaction after %q: %w", entry.Name(), err)
			}
			continue
		}
		if version == 11 {
			if err := repairSnippetScope(ctx, tx); err != nil {
				return err
			}
		}
		if version == 24 {
			if err := repairHostPasswordSource(ctx, tx); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, string(migration)); err != nil {

			slog.Error("migration apply failed",
				"event", "store.migration.failed",
				"stage", "apply",
				"version", version,
				"error", err)
			return fmt.Errorf("apply migration %q: %w", entry.Name(), err)
		}
		if version == 40 {
			if err := store.repairProxyNamesAfterBackfill(ctx, tx); err != nil {
				return err
			}
		}
		pragma := fmt.Sprintf("PRAGMA user_version = %d", version)
		if _, err := tx.ExecContext(ctx, pragma); err != nil {
			slog.Error("migration version record failed",
				"event", "store.migration.failed",
				"stage", "record",
				"version", version,
				"error", err)
			return fmt.Errorf("record migration %q: %w", entry.Name(), err)
		}
	}

	if err := tx.Commit(); err != nil {
		slog.Error("migration commit failed",
			"event", "store.migration.failed",
			"stage", "commit",
			"from", current,
			"to", len(entries),
			"error", err)
		return fmt.Errorf("commit migrations: %w", err)
	}
	if current < len(entries) {

		slog.Info("database schema migrated",
			"event", "store.migration.applied",
			"from", current,
			"to", len(entries),
			"count", len(entries)-current)
	}
	return nil
}

func repairHostPasswordSource(ctx context.Context, tx *sql.Tx) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('hosts') WHERE name='password_source'`).Scan(&exists); err != nil {
		return fmt.Errorf("inspect host password source: %w", err)
	}
	if exists != 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE hosts ADD COLUMN password_source TEXT NOT NULL DEFAULT 'none' CHECK (password_source IN ('none', 'prompt', 'saved'))`); err != nil {
		return fmt.Errorf("repair host password source: %w", err)
	}
	return nil
}

func repairSnippetScope(ctx context.Context, tx *sql.Tx) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('snippets') WHERE name='asset_group_id'`).Scan(&exists); err != nil {
		return fmt.Errorf("inspect snippet scope: %w", err)
	}
	if exists != 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE snippets ADD COLUMN asset_group_id TEXT REFERENCES groups(id) ON DELETE SET NULL`); err != nil {
		return fmt.Errorf("repair snippet scope: %w", err)
	}
	return nil
}

func migrationVersion(name string) (int, error) {
	prefix, _, ok := strings.Cut(name, "_")
	if !ok {
		return 0, fmt.Errorf("migration %q has no numeric prefix", name)
	}
	version, err := strconv.Atoi(prefix)
	if err != nil || version < 1 {
		return 0, fmt.Errorf("migration %q has invalid version", name)
	}
	return version, nil
}

func (s *Store) applyMigrationWithForeignKeysOff(ctx context.Context, version int, name string, migration []byte) error {
	if _, err := s.db.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		slog.Error("migration foreign keys disable failed",
			"event", "store.migration.failed",
			"stage", "foreign_keys_off",
			"version", version,
			"error", err)
		return fmt.Errorf("disable foreign keys for migration %q: %w", name, err)
	}

	var foreignKeys int
	if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return fmt.Errorf("read foreign keys pragma before migration %q: %w", name, err)
	}
	if foreignKeys != 0 {
		return fmt.Errorf("foreign keys still enabled before migration %q", name)
	}
	defer func() {
		if _, err := s.db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {

			slog.Error("migration foreign keys restore failed",
				"event", "store.migration.failed",
				"stage", "foreign_keys_on",
				"version", version,
				"error", err)
			return
		}
		var enabled int
		if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
			slog.Error("migration foreign keys restore not effective",
				"event", "store.migration.failed",
				"stage", "foreign_keys_on",
				"version", version,
				"enabled", enabled,
				"error", err)
		}
	}()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %q: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, string(migration)); err != nil {
		slog.Error("migration apply failed",
			"event", "store.migration.failed",
			"stage", "apply",
			"version", version,
			"error", err)
		return fmt.Errorf("apply migration %q: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return fmt.Errorf("record migration %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		slog.Error("migration commit failed",
			"event", "store.migration.failed",
			"stage", "commit",
			"to", version,
			"error", err)
		return fmt.Errorf("commit migration %q: %w", name, err)
	}

	if err := s.checkForeignKeyIntegrity(ctx, version); err != nil {
		return err
	}
	return nil
}

func (s *Store) checkForeignKeyIntegrity(ctx context.Context, version int) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("check foreign keys after migration %d: %w", version, err)
	}
	defer func() { _ = rows.Close() }()

	var violations []string
	for rows.Next() {
		var table, parent string
		var rowid int64
		var fk int
		if err := rows.Scan(&table, &rowid, &parent, &fk); err != nil {
			return fmt.Errorf("scan foreign key check after migration %d: %w", version, err)
		}
		violations = append(violations, fmt.Sprintf("%s#%d -> %s", table, rowid, parent))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read foreign key check after migration %d: %w", version, err)
	}
	if len(violations) > 0 {
		slog.Error("migration left dangling foreign keys",
			"event", "store.migration.failed",
			"stage", "foreign_key_check",
			"version", version,
			"count", len(violations))
		return fmt.Errorf("migration %d left %d dangling foreign key reference(s): %s",
			version, len(violations), strings.Join(violations, ", "))
	}
	return nil
}
