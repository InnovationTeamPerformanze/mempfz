package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
)

// RegisterActivation records a project root as activated on this machine.
func (s *Store) RegisterActivation(rootPath, project, activatedBy string) error {
	rootPath = strings.TrimSpace(rootPath)
	project, _ = NormalizeProject(project)
	if rootPath == "" || project == "" {
		return fmt.Errorf("activation requires root_path and project")
	}
	_, err := s.db.Exec(`
		INSERT INTO mempfz_activations (root_path, project, activated_at, activated_by)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(root_path) DO UPDATE SET
			project = excluded.project,
			activated_at = excluded.activated_at,
			activated_by = excluded.activated_by
	`, rootPath, project, mempfz.NowRFC3339(), strings.TrimSpace(activatedBy))
	if err != nil {
		return fmt.Errorf("register activation: %w", err)
	}
	return nil
}

// UnregisterActivation removes a root from the activation registry.
func (s *Store) UnregisterActivation(rootPath string) (string, bool, error) {
	rootPath = strings.TrimSpace(rootPath)
	var project string
	err := s.db.QueryRow(`SELECT project FROM mempfz_activations WHERE root_path = ?`, rootPath).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("lookup activation: %w", err)
	}
	if _, err := s.db.Exec(`DELETE FROM mempfz_activations WHERE root_path = ?`, rootPath); err != nil {
		return "", false, fmt.Errorf("unregister activation: %w", err)
	}
	return project, true, nil
}

// ListActivations returns every registered activation ordered by root_path.
func (s *Store) ListActivations() ([]mempfz.Activation, error) {
	rows, err := s.db.Query(`SELECT root_path, project, activated_at, activated_by FROM mempfz_activations ORDER BY root_path`)
	if err != nil {
		return nil, fmt.Errorf("list activations: %w", err)
	}
	defer rows.Close()
	var out []mempfz.Activation
	for rows.Next() {
		var a mempfz.Activation
		if err := rows.Scan(&a.RootPath, &a.Project, &a.ActivatedAt, &a.ActivatedBy); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ActivationLookup reports whether root+project are activated (for gate resolution).
func (s *Store) ActivationLookup(root, project string) (bool, error) {
	project, _ = NormalizeProject(project)
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM mempfz_activations WHERE root_path = ? AND project = ? LIMIT 1`, root, project).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// IsProjectActivated reports whether any activation exists for project.
func (s *Store) IsProjectActivated(project string) (bool, error) {
	project, _ = NormalizeProject(project)
	if project == "" {
		return false, nil
	}
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM mempfz_activations WHERE project = ? LIMIT 1`, project).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ActivatedProjects returns the distinct activated project names.
func (s *Store) ActivatedProjects() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT project FROM mempfz_activations ORDER BY project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RefreshActivationCache rewrites ~/.mempfz/activations.cache from the registry.
func (s *Store) RefreshActivationCache() error {
	activations, err := s.ListActivations()
	if err != nil {
		return err
	}
	return mempfz.WriteCache(s.cfg.DataDir, activations)
}

// InitialProjectCursor returns the last applied seq for the resumable initial
// download of a project (0 when none).
func (s *Store) InitialProjectCursor(project string) (int64, error) {
	project, _ = NormalizeProject(project)
	var seq int64
	err := s.db.QueryRow(`SELECT last_seq FROM mempfz_initial_cursors WHERE project = ?`, project).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

// SetInitialProjectCursor persists the resumable initial-download progress.
func (s *Store) SetInitialProjectCursor(project string, seq int64) error {
	project, _ = NormalizeProject(project)
	if project == "" {
		return fmt.Errorf("project is required")
	}
	_, err := s.db.Exec(`
		INSERT INTO mempfz_initial_cursors (project, last_seq) VALUES (?, ?)
		ON CONFLICT(project) DO UPDATE SET last_seq = MAX(last_seq, excluded.last_seq)
	`, project, seq)
	return err
}

// ApplyInitialProjectPulledMutation applies one remote mutation during the
// resumable initial download without reading or advancing the global pull
// cursor. It is idempotent and leaves the daemon's sync_state untouched.
func (s *Store) ApplyInitialProjectPulledMutation(targetKey string, mutation SyncMutation) error {
	targetKey = normalizeSyncTargetKey(targetKey)
	return s.withTx(func(tx *sql.Tx) error {
		if s.cfg.EnforceActivation {
			project, _ := NormalizeProject(mutation.Project)
			if project == "" {
				var probe struct {
					Project string `json:"project"`
				}
				if json.Unmarshal([]byte(mutation.Payload), &probe) == nil {
					project, _ = NormalizeProject(probe.Project)
				}
			}
			var active int
			err := tx.QueryRow(`SELECT 1 FROM mempfz_activations WHERE project = ? LIMIT 1`, project).Scan(&active)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			} else if err != nil {
				return err
			}
		}
		applyErr := s.applyCloudPulledMutationTx(tx, targetKey, mutation)
		if applyErr == nil {
			return nil
		}
		if handled, err := s.recordRelationApplyFailureTx(tx, targetKey, mutation, applyErr); err != nil {
			return err
		} else if handled {
			return nil
		}
		if handled, err := s.recordPulledParentSessionFailureTx(tx, targetKey, mutation, applyErr); err != nil {
			return err
		} else if handled {
			return nil
		}
		if reasonCode, quarantined := pulledIdentityInvalidReasonCode(applyErr); quarantined {
			return s.deadLetterPulledIdentityTx(tx, targetKey, mutation, reasonCode)
		}
		return applyErr
	})
}

// ensureProjectActivated is the G2 store barrier. It is a no-op unless the
// product entrypoints enabled EnforceActivation in Config.
// IsActivationEnforced reports whether this store was opened with the
// product-level activation gate enabled.
func (s *Store) IsActivationEnforced() bool {
	return s != nil && s.cfg.EnforceActivation
}

func (s *Store) ensureProjectActivated(project string) error {
	if s == nil || !s.cfg.EnforceActivation {
		return nil
	}
	ok, err := s.IsProjectActivated(project)
	if err != nil {
		return fmt.Errorf("activation gate: %w", err)
	}
	if !ok {
		return &mempfz.ErrNotActivated{State: mempfz.StateInactive, Dir: ""}
	}
	return nil
}

func (s *Store) ensureObservationProjectActivated(id int64) error {
	if s == nil || !s.cfg.EnforceActivation {
		return nil
	}
	var project sql.NullString
	err := s.db.QueryRow(`SELECT project FROM observations WHERE id = ?`, id).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.ensureProjectActivated(project.String)
}

func (s *Store) ensureObservationSyncProjectActivated(syncID string) error {
	if s == nil || !s.cfg.EnforceActivation {
		return nil
	}
	var project sql.NullString
	err := s.db.QueryRow(`SELECT project FROM observations WHERE sync_id = ? LIMIT 1`, syncID).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.ensureProjectActivated(project.String)
}

func (s *Store) ensureRelationProjectActivated(syncID string) error {
	if s == nil || !s.cfg.EnforceActivation {
		return nil
	}
	var project sql.NullString
	err := s.db.QueryRow(`
		SELECT o.project FROM memory_relations r
		LEFT JOIN observations o ON o.sync_id = r.source_id
		WHERE r.sync_id = ? LIMIT 1`, syncID).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.ensureProjectActivated(project.String)
}
