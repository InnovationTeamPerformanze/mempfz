package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WipeForDisabledAccount removes all local MemPFZ memory, activation state and
// credentials after the server confirms the account was disabled/revoked.
// It is best-effort remote wipe: it runs when the client next reaches the
// server. The database file itself is scrubbed with VACUUM after deleting rows.
func (s *Store) WipeForDisabledAccount() error {
	if s == nil || s.db == nil {
		return fmt.Errorf("wipe: store not initialized")
	}
	if _, err := s.db.Exec(`PRAGMA secure_delete = ON`); err != nil {
		return fmt.Errorf("wipe: enable secure_delete: %w", err)
	}
	err := s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%_fts%'`)
		if err != nil {
			return err
		}
		var tables []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				_ = rows.Close()
				return err
			}
			tables = append(tables, name)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, table := range tables {
			if strings.TrimSpace(table) == "" {
				continue
			}
			if _, err := tx.Exec(`DELETE FROM "` + strings.ReplaceAll(table, `"`, `""`) + `"`); err != nil {
				return fmt.Errorf("wipe table %s: %w", table, err)
			}
		}
		for _, fts := range []string{"observations_fts", "prompts_fts"} {
			var exists int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, fts).Scan(&exists); err == nil && exists > 0 {
				if _, err := tx.Exec(`INSERT INTO "` + fts + `"("` + fts + `") VALUES('delete-all')`); err != nil {
					return fmt.Errorf("wipe fts %s: %w", fts, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("wipe: %w", err)
	}
	if _, err := s.db.Exec(`VACUUM`); err != nil {
		return fmt.Errorf("wipe: vacuum: %w", err)
	}
	if dir := strings.TrimSpace(s.cfg.DataDir); dir != "" {
		for _, name := range []string{"cloud.json", "state.json", "activations.cache"} {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("wipe: remove %s: %w", name, err)
			}
		}
	}
	return nil
}
