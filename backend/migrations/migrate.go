// Package migrations applies the existing SQLx migration history to PostgreSQL.
package migrations

import (
	"bytes"
	"context"
	"crypto/sha512"
	"database/sql"
	"embed"
	"fmt"
	"hash/crc32"
	"io/fs"
	"strconv"
	"strings"
	"time"
)

//go:embed *.sql
var files embed.FS

// Apply verifies previously applied files before advancing the schema.
func Apply(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Use SQLx's database-specific lock during a rolling upgrade.
	var name string
	if err = tx.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil {
		return err
	}
	lockID := int64(0x3d32ad9e) * int64(crc32.ChecksumIEEE([]byte(name)))
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS _sqlx_migrations (version BIGINT PRIMARY KEY, description TEXT NOT NULL, installed_on TIMESTAMPTZ NOT NULL DEFAULT now(), success BOOLEAN NOT NULL, checksum BYTEA NOT NULL, execution_time BIGINT NOT NULL)"); err != nil {
		return err
	}
	entries, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	recorded := map[int][]byte{}
	rows, err := tx.QueryContext(ctx, "SELECT version, checksum, success FROM _sqlx_migrations")
	if err != nil {
		return err
	}
	for rows.Next() {
		var version int
		var sum []byte
		var ok bool
		if err := rows.Scan(&version, &sum, &ok); err != nil {
			rows.Close()
			return err
		}
		if !ok {
			rows.Close()
			return fmt.Errorf("incomplete migration %d", version)
		}
		recorded[version] = sum
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, name := range entries {
		prefix, description, _ := strings.Cut(strings.TrimSuffix(name, ".sql"), "_")
		version, err := strconv.Atoi(prefix)
		if err != nil {
			return err
		}
		body, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha512.Sum384(body)
		if old, ok := recorded[version]; ok {
			delete(recorded, version)
			if bytes.Equal(old, sum[:]) {
				continue
			}
			lf := bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
			a := sha512.Sum384(lf)
			b := sha512.Sum384(bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n")))
			if !bytes.Equal(old, a[:]) && !bytes.Equal(old, b[:]) {
				return fmt.Errorf("migration %d checksum mismatch", version)
			}
			if _, err = tx.ExecContext(ctx, "UPDATE _sqlx_migrations SET checksum=$1 WHERE version=$2", sum[:], version); err != nil {
				return err
			}
			continue
		}
		start := time.Now()
		if _, err = tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO _sqlx_migrations(version,description,success,checksum,execution_time) VALUES ($1,$2,true,$3,$4)", version, strings.ReplaceAll(description, "_", " "), sum[:], time.Since(start).Nanoseconds()); err != nil {
			return err
		}
	}
	if len(recorded) > 0 {
		return fmt.Errorf("database contains unknown migrations: %v", recorded)
	}
	return tx.Commit()
}
