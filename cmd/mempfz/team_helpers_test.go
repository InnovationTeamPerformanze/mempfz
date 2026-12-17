package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloud/remote"
	"github.com/InnovationTeamPerformanze/mempfz/internal/cloudconfig"
	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

const teamTestToken = "mpz_live_abcdefghijklmnopqrstuv"

// fakeCloud is an in-memory stand-in for the cloud REST API.
type fakeCloud struct {
	srv *httptest.Server
	mu  sync.Mutex

	token        string
	healthStatus int
	adminOK      bool
	probeStatus  int
	pullStatus   int
	users        []teamHumanUser
	grants       map[string][]string
	tokens       map[string][]teamTokenMeta
	mutations    []remote.PulledMutation
	pages        int
	nextToken    int
	pushed       int
}

func newFakeCloud(t *testing.T) *fakeCloud {
	t.Helper()
	c := &fakeCloud{
		token: teamTestToken, healthStatus: 200, adminOK: true, probeStatus: 200, pullStatus: 200,
		grants: map[string][]string{}, tokens: map[string][]teamTokenMeta{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(c.healthStatus)
		_, _ = io.WriteString(w, `{"status":"ok","service":"mempfz-cloud"}`)
	})
	mux.HandleFunc("GET /sync/pull", c.auth(func(w http.ResponseWriter, r *http.Request) {
		status := c.pullStatus
		if r.URL.Query().Get("project") == "__mempfz_probe__" {
			status = c.probeStatus
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{}`)
	}))
	mux.HandleFunc("GET /admin/users", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, c.users)
	})))
	mux.HandleFunc("POST /admin/users", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Username, Email, Role string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		u := teamHumanUser{PrincipalID: "p-" + req.Username, Username: req.Username, Email: req.Email, Role: req.Role, Enabled: true}
		c.users = append(c.users, u)
		writeJSON(w, 201, u)
	})))
	mux.HandleFunc("POST /admin/users/{id}/grants", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Project string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		id := r.PathValue("id")
		for _, p := range c.grants[id] {
			if p == req.Project {
				writeJSON(w, 409, map[string]string{"error": "grant already exists"})
				return
			}
		}
		c.grants[id] = append(c.grants[id], req.Project)
		writeJSON(w, 201, map[string]string{"principal_id": id, "project": req.Project})
	})))
	mux.HandleFunc("GET /admin/users/{id}/grants", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		var rows []teamGrantRow
		for _, p := range c.grants[r.PathValue("id")] {
			rows = append(rows, teamGrantRow{PrincipalID: r.PathValue("id"), Project: p})
		}
		writeJSON(w, 200, rows)
	})))
	mux.HandleFunc("POST /admin/users/{id}/grants/{project}/revoke", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		id, project := r.PathValue("id"), r.PathValue("project")
		kept := c.grants[id][:0]
		for _, p := range c.grants[id] {
			if p != project {
				kept = append(kept, p)
			}
		}
		c.grants[id] = kept
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})))
	mux.HandleFunc("POST /admin/users/{id}/tokens", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		c.nextToken++
		meta := teamTokenMeta{ID: "tok-" + strconv.Itoa(c.nextToken), PrincipalID: id, TokenPrefix: "mpz_live_" + strconv.Itoa(c.nextToken)}
		c.tokens[id] = append(c.tokens[id], meta)
		writeJSON(w, 201, map[string]any{"raw_token": "mpz_live_NEWTOKEN" + strconv.Itoa(c.nextToken), "token": meta})
	})))
	mux.HandleFunc("GET /admin/users/{id}/tokens", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, c.tokens[r.PathValue("id")])
	})))
	mux.HandleFunc("POST /admin/tokens/{id}/revoke", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		for pid, list := range c.tokens {
			for i := range list {
				if list[i].ID == r.PathValue("id") {
					c.tokens[pid][i].RevokedAt = &now
				}
			}
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})))
	mux.HandleFunc("POST /admin/users/{id}/disable", c.auth(c.admin(func(w http.ResponseWriter, r *http.Request) {
		for i := range c.users {
			if c.users[i].PrincipalID == r.PathValue("id") {
				c.users[i].Enabled = false
			}
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})))
	mux.HandleFunc("POST /sync/mutations/push", c.auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Entries []remote.MutationEntry `json:"entries"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		seqs := make([]int64, len(req.Entries))
		for i := range seqs {
			c.pushed++
			seqs[i] = int64(1000 + c.pushed)
		}
		writeJSON(w, 200, map[string]any{"accepted_seqs": seqs})
	}))
	mux.HandleFunc("GET /sync/mutations/pull", c.auth(func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since_seq"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		c.pages++
		page := remote.PullMutationsResponse{Mutations: []remote.PulledMutation{}}
		for _, m := range c.mutations {
			if m.Seq > since {
				if len(page.Mutations) == limit {
					page.HasMore = true
					break
				}
				page.Mutations = append(page.Mutations, m)
			}
			page.LatestSeq = m.Seq
		}
		writeJSON(w, 200, page)
	}))

	c.srv = httptest.NewTLSServer(mux)
	t.Cleanup(c.srv.Close)
	return c
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (c *fakeCloud) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+c.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (c *fakeCloud) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !c.adminOK {
			http.Error(w, `{"message":"forbidden: managed admin principal is required"}`, http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (c *fakeCloud) seedUsers(names ...string) {
	for _, n := range names {
		role := "member"
		if n == "nelson" {
			role = "admin"
		}
		c.users = append(c.users, teamHumanUser{PrincipalID: "p-" + n, Username: n, Role: role, Enabled: true})
	}
}

func (c *fakeCloud) granted(user, project string) bool {
	for _, p := range c.grants["p-"+user] {
		if p == project {
			return true
		}
	}
	return false
}

// teamEnv wires the package seams to temp dirs and captured output.
type teamEnv struct {
	t      *testing.T
	cfg    store.Config
	repo   string
	stdout *bytes.Buffer
	stderr *bytes.Buffer
}

func newTeamEnv(t *testing.T, enforceActivation bool, c *fakeCloud) *teamEnv {
	t.Helper()
	cfg := testConfig(t)
	cfg.EnforceActivation = enforceActivation
	repo, err := mempfzCanonical(testTempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	e := &teamEnv{t: t, cfg: cfg, repo: repo, stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}

	oldClient, oldRestart, oldWait, oldGetwd, oldStdin, oldOut, oldErr := teamHTTPClient, teamRestartDaemon, teamWaitDaemon, teamGetwd, teamStdin, teamStdout, teamStderr
	teamRestartDaemon = func(store.Config) error { return nil }
	teamWaitDaemon = func(int, time.Duration) bool { return true }
	teamGetwd = func() (string, error) { return e.repo, nil }
	teamStdout, teamStderr = e.stdout, e.stderr
	if c != nil {
		client := c.srv.Client()
		client.Timeout = 5 * time.Second
		teamHTTPClient = client
	}
	t.Setenv("MEMPFZ_CLOUD_TOKEN", "")
	t.Setenv(cloudconfig.EnvCloudToken, "")
	t.Cleanup(func() {
		teamHTTPClient, teamRestartDaemon, teamWaitDaemon, teamGetwd, teamStdin, teamStdout, teamStderr = oldClient, oldRestart, oldWait, oldGetwd, oldStdin, oldOut, oldErr
	})
	return e
}

func mempfzCanonical(p string) (string, error) { return mempfz.CanonicalPath(p) }

// login stores a session for the fake cloud.
func (e *teamEnv) login(c *fakeCloud, username, role string) {
	e.t.Helper()
	if err := teamWriteCloud(e.cfg.DataDir, c.srv.URL, c.token); err != nil {
		e.t.Fatal(err)
	}
	if err := teamWriteJSON(filepath.Join(e.cfg.DataDir, teamStateFile), teamState{Version: 1, Username: username, Role: role}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *teamEnv) run(fn func(store.Config, []string) int, stdin string, args ...string) (int, string, string) {
	e.t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	teamStdin = strings.NewReader(stdin)
	code := fn(e.cfg, args)
	return code, e.stdout.String(), e.stderr.String()
}

func (e *teamEnv) openStore() *store.Store {
	e.t.Helper()
	s, err := teamOpenStore(e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = s.Close() })
	return s
}

func (e *teamEnv) writeProjectConfig(server, project string) {
	e.t.Helper()
	cfg := &mempfz.Config{Version: 1, Server: server, Project: project, Language: "es", CreatedBy: "nelson", CreatedAt: mempfz.NowRFC3339()}
	if err := mempfz.WriteConfig(e.repo, cfg); err != nil {
		e.t.Fatal(err)
	}
}

func countRows(t *testing.T, s *store.Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func sessionMutation(seq int64, id, project string) remote.PulledMutation {
	payload := fmt.Sprintf(`{"id":%q,"project":%q,"directory":"/tmp/x","started_at":"2026-01-01T00:00:00Z"}`, id, project)
	return remote.PulledMutation{Seq: seq, Project: project, Entity: "session", EntityKey: id, Op: "upsert", Payload: json.RawMessage(payload), OccurredAt: "2026-01-01T00:00:00Z"}
}

func observationMutation(seq int64, syncID, session, project string) remote.PulledMutation {
	payload := fmt.Sprintf(`{"sync_id":%q,"session_id":%q,"type":"decision","title":"title %s","content":"content %s","project":%q,"scope":"project","revision_count":1,"duplicate_count":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`, syncID, session, syncID, syncID, project)
	return remote.PulledMutation{Seq: seq, Project: project, Entity: "observation", EntityKey: syncID, Op: "upsert", Payload: json.RawMessage(payload), OccurredAt: "2026-01-01T00:00:00Z"}
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}
