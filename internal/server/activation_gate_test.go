package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

func newGateServer(t *testing.T) (*Server, *store.Store, string) {
	t.Helper()
	cfg, err := store.DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir = t.TempDir()
	cfg.EnforceActivation = true
	s, err := store.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	srv := New(s, 0)
	srv.SetActivationGate(true)
	root := t.TempDir()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := mempfz.WriteConfig(root, &mempfz.Config{
		Version: 1, Server: "https://mempfz.example.com", Project: "proj-a",
		Language: "es", CreatedBy: "tester", CreatedAt: "2026-12-16T20:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	return srv, s, root
}

func postGateSession(t *testing.T, srv *Server, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestHTTPGateInactiveReturns409NotActivated(t *testing.T) {
	srv, s, root := newGateServer(t)
	rec := postGateSession(t, srv, map[string]any{"id": "sess-1", "project": "proj-a", "directory": root})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["code"] != "not_activated" {
		t.Fatalf("code=%q body=%s", payload["code"], rec.Body.String())
	}

	canonical, _ := mempfz.CanonicalPath(root)
	if err := s.RegisterActivation(canonical, "proj-a", "tester"); err != nil {
		t.Fatal(err)
	}
	rec = postGateSession(t, srv, map[string]any{"id": "sess-1", "project": "proj-a", "directory": root})
	if rec.Code == http.StatusConflict {
		t.Fatalf("active write still blocked: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPGateProjectMismatch(t *testing.T) {
	srv, s, rootA := newGateServer(t)
	rootB := t.TempDir()
	if err := mempfz.WriteConfig(rootB, &mempfz.Config{
		Version: 1, Server: "https://mempfz.example.com", Project: "proj-b",
		Language: "es", CreatedBy: "tester", CreatedAt: "2026-12-16T20:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	canonicalA, _ := mempfz.CanonicalPath(rootA)
	canonicalB, _ := mempfz.CanonicalPath(rootB)
	if err := s.RegisterActivation(canonicalA, "proj-a", "tester"); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterActivation(canonicalB, "proj-b", "tester"); err != nil {
		t.Fatal(err)
	}
	rec := postGateSession(t, srv, map[string]any{"id": "sess-x", "project": "proj-b", "directory": rootA})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
	var payload map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &payload)
	if payload["code"] != "project_mismatch" {
		t.Fatalf("code=%q body=%s", payload["code"], rec.Body.String())
	}
}
