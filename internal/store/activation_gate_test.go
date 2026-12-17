package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
)

func newActivationTestStore(t *testing.T) *Store {
	t.Helper()
	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	cfg.DataDir = t.TempDir()
	cfg.EnforceActivation = true
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestG2StoreRejectsWritesForNonActivatedProject(t *testing.T) {
	s := newActivationTestStore(t)
	if err := s.CreateSession("s1", "alpha", "/tmp/alpha"); !errors.Is(err, errNotActivatedSentinel()) {
		t.Fatalf("CreateSession on inactive project: err=%v, want ErrNotActivated", err)
	}
	if err := s.CreateSession("s2", "beta", "/tmp/beta"); !mempfz.IsNotActivated(err) {
		t.Fatalf("CreateSession on inactive project: err=%v", err)
	}
	if _, err := s.AddObservationWithResult(AddObservationParams{SessionID: "s2", Type: "manual", Title: "t", Content: "c", Project: "beta"}); !mempfz.IsNotActivated(err) {
		t.Fatalf("AddObservation on inactive project: err=%v", err)
	}
	if _, _, err := s.AddPromptWithResult(AddPromptParams{SessionID: "s2", Content: "prompt", Project: "beta"}); !mempfz.IsNotActivated(err) {
		t.Fatalf("AddPrompt on inactive project: err=%v", err)
	}

	if err := s.RegisterActivation("/tmp/alpha", "alpha", "tester"); err != nil {
		t.Fatalf("register activation: %v", err)
	}
	if err := s.RefreshActivationCache(); err != nil {
		t.Fatalf("refresh cache: %v", err)
	}
	if err := s.CreateSession("s1", "alpha", "/tmp/alpha"); err != nil {
		t.Fatalf("CreateSession on active project: %v", err)
	}
	obs, err := s.AddObservationWithResult(AddObservationParams{SessionID: "s1", Type: "manual", Title: "ok", Content: "contenido", Project: "alpha"})
	if err != nil || obs.ID == 0 {
		t.Fatalf("AddObservation on active project: id=%d err=%v", obs.ID, err)
	}
	if _, _, err := s.AddPromptWithResult(AddPromptParams{SessionID: "s1", Content: "prompt", Project: "alpha"}); err != nil {
		t.Fatalf("AddPrompt on active project: %v", err)
	}
	second, err := s.AddObservationWithResult(AddObservationParams{SessionID: "s1", Type: "manual", Title: "ok2", Content: "contenido", Project: "alpha"})
	if err != nil {
		t.Fatalf("second observation: %v", err)
	}
	obsSyncID, secondSyncID := testObservationSyncID(t, s, obs.ID), testObservationSyncID(t, s, second.ID)
	if _, err := s.SaveRelation(SaveRelationParams{SyncID: "rel-1", SourceID: obsSyncID, TargetID: secondSyncID}); err != nil {
		t.Fatalf("SaveRelation on active project: %v", err)
	}

	if _, _, err := s.UnregisterActivation("/tmp/alpha"); err != nil {
		t.Fatalf("unregister activation: %v", err)
	}
	if _, err := s.SaveRelation(SaveRelationParams{SyncID: "rel-2", SourceID: obsSyncID, TargetID: secondSyncID}); !mempfz.IsNotActivated(err) {
		t.Fatalf("SaveRelation after unregister: err=%v, want ErrNotActivated", err)
	}
}

func testObservationSyncID(t *testing.T, s *Store, id int64) string {
	t.Helper()
	var syncID string
	if err := s.db.QueryRow(`SELECT sync_id FROM observations WHERE id = ?`, id).Scan(&syncID); err != nil {
		t.Fatalf("observation sync_id: %v", err)
	}
	return syncID
}

func errNotActivatedSentinel() error { return &mempfz.ErrNotActivated{} }

func TestPrivacyFilterExcludesPromptsAndPersonalUpsertsButExportsDeletes(t *testing.T) {
	s := newActivationTestStore(t)
	if err := s.RegisterActivation("/tmp/alpha", "alpha", "tester"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnrollProject("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession("s1", "alpha", "/tmp/alpha"); err != nil {
		t.Fatal(err)
	}
	personal, err := s.AddObservationWithResult(AddObservationParams{SessionID: "s1", Type: "manual", Title: "personal", Content: "nota privada", Project: "alpha", Scope: "personal"})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := s.AddObservationWithResult(AddObservationParams{SessionID: "s1", Type: "manual", Title: "shared", Content: "nota equipo", Project: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddPromptWithResult(AddPromptParams{SessionID: "s1", Content: "prompt secreto", Project: "alpha"}); err != nil {
		t.Fatal(err)
	}

	countRows := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := s.db.QueryRow(query, args...).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	if got := countRows(`SELECT COUNT(*) FROM sync_mutations WHERE entity = ? AND op = ?`, SyncEntityPrompt, SyncOpUpsert); got != 0 {
		t.Fatalf("prompt upserts exported = %d, want 0", got)
	}
	personalSyncID, sharedSyncID := testObservationSyncID(t, s, personal.ID), testObservationSyncID(t, s, shared.ID)
	if got := countRows(`SELECT COUNT(*) FROM sync_mutations WHERE entity = ? AND op = ? AND entity_key = ?`, SyncEntityObservation, SyncOpUpsert, personalSyncID); got != 0 {
		t.Fatalf("personal observation upserts exported = %d, want 0", got)
	}
	if got := countRows(`SELECT COUNT(*) FROM sync_mutations WHERE entity = ? AND op = ? AND entity_key = ?`, SyncEntityObservation, SyncOpUpsert, sharedSyncID); got != 1 {
		t.Fatalf("project observation upserts exported = %d, want 1", got)
	}

	if err := s.DeleteObservation(personal.ID, false); err != nil {
		t.Fatalf("delete personal observation: %v", err)
	}
	if got := countRows(`SELECT COUNT(*) FROM sync_mutations WHERE entity = ? AND op = ? AND entity_key = ?`, SyncEntityObservation, SyncOpDelete, personalSyncID); got != 1 {
		t.Fatalf("personal observation delete exported = %d, want 1", got)
	}
	var payload string
	if err := s.db.QueryRow(`SELECT payload FROM sync_mutations WHERE entity = ? AND op = ? AND entity_key = ?`, SyncEntityObservation, SyncOpDelete, personalSyncID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if payloadContains(payload, "nota privada") {
		t.Fatalf("personal delete payload leaked content: %s", payload)
	}
}

func payloadContains(payload, needle string) bool {
	var decoded map[string]any
	if json.Unmarshal([]byte(payload), &decoded) != nil {
		return false
	}
	for _, v := range decoded {
		if s, ok := v.(string); ok && s == needle {
			return true
		}
	}
	return false
}

func TestG2bDiscardsNonActivatedProjectsAndAdvancesCursor(t *testing.T) {
	s := newActivationTestStore(t)
	if err := s.RegisterActivation("/tmp/alpha", "alpha", "tester"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession("local-alpha", "alpha", "/tmp/alpha"); err != nil {
		t.Fatal(err)
	}
	payloadFor := func(sessionID, project, key, title string) string {
		raw, err := json.Marshal(map[string]any{
			"sync_id": key, "session_id": sessionID, "project": project, "type": "manual",
			"scope": "project", "title": title, "content": "contenido remoto",
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	apply := func(seq int64, project, key, payload string) {
		t.Helper()
		if err := s.ApplyPulledMutation(DefaultSyncTargetKey, SyncMutation{
			Seq: seq, Entity: SyncEntityObservation, EntityKey: key, Project: project, Op: SyncOpUpsert,
			Payload: payload, Source: SyncSourceRemote,
		}); err != nil {
			t.Fatalf("apply seq %d: %v", seq, err)
		}
	}
	apply(1, "beta", "obs-beta", payloadFor("remote-beta", "beta", "obs-beta", "Beta"))
	apply(2, "alpha", "obs-alpha", payloadFor("local-alpha", "alpha", "obs-alpha", "Alpha"))
	apply(2, "alpha", "obs-alpha", payloadFor("local-alpha", "alpha", "obs-alpha", "Alpha"))

	state, err := s.GetSyncState(DefaultSyncTargetKey)
	if err != nil {
		t.Fatal(err)
	}
	if state.LastPulledSeq != 2 {
		t.Fatalf("last_pulled_seq = %d, want 2", state.LastPulledSeq)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM observations WHERE deleted_at IS NULL`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("applied observations = %d, want 1 (non-activated project must be discarded)", total)
	}
	var betaCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM observations WHERE project = 'beta'`).Scan(&betaCount); err != nil {
		t.Fatal(err)
	}
	if betaCount != 0 {
		t.Fatalf("beta rows received = %d, want 0", betaCount)
	}
}

func TestWipeForDisabledAccountRemovesMemoryActivationsAndCredentials(t *testing.T) {
	s := newActivationTestStore(t)
	if err := s.RegisterActivation("/tmp/alpha", "alpha", "tester"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession("s1", "alpha", "/tmp/alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddObservationWithResult(AddObservationParams{SessionID: "s1", Type: "manual", Title: "borrame", Content: "contenido sensible", Project: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddPromptWithResult(AddPromptParams{SessionID: "s1", Content: "prompt secreto", Project: "alpha"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cloud.json", "state.json"} {
		if err := os.WriteFile(filepath.Join(s.DataDir(), name), []byte(`{"token":"x"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.WipeForDisabledAccount(); err != nil {
		t.Fatalf("wipe: %v", err)
	}
	for _, table := range []string{"observations", "sessions", "user_prompts", "mempfz_activations", "sync_mutations", "sync_state"} {
		var count int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s rows after wipe = %d, want 0", table, count)
		}
	}
	for _, name := range []string{"cloud.json", "state.json", "activations.cache"} {
		if _, err := os.Stat(filepath.Join(s.DataDir(), name)); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed after wipe (err=%v)", name, err)
		}
	}
	if err := s.CreateSession("s2", "alpha", "/tmp/alpha"); !mempfz.IsNotActivated(err) {
		t.Fatalf("writes after wipe should be blocked by gate, err=%v", err)
	}
}
