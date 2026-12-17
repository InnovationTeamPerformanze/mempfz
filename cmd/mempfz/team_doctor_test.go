package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloudconfig"
)

type doctorReport struct {
	Checks []teamCheck `json:"checks"`
}

func (r doctorReport) check(t *testing.T, id string) teamCheck {
	t.Helper()
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %s missing in %+v", id, r.Checks)
	return teamCheck{}
}

func runDoctor(t *testing.T, e *teamEnv, args ...string) (int, doctorReport) {
	t.Helper()
	code, out, errOut := e.run(runTeamDoctor, "", append([]string{"--json"}, args...)...)
	var rep doctorReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("doctor output %q (stderr %q): %v", out, errOut, err)
	}
	return code, rep
}

func fakeDaemon(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","service":"daemon"}`))
	}))
	t.Cleanup(srv.Close)
	oldBase, oldFree := teamDaemonBase, teamPortFree
	teamDaemonBase = func() string { return srv.URL }
	teamPortFree = func(int) bool { return true }
	t.Cleanup(func() { teamDaemonBase, teamPortFree = oldBase, oldFree })
}

func TestTeamDoctorHealthySetup(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	fakeDaemon(t)
	seedActiveProject(t, e, "proyecto-x")

	code, rep := runDoctor(t, e)
	for _, ch := range rep.Checks {
		if ch.Level != teamLevelOK {
			t.Fatalf("%s = %s: %s", ch.ID, ch.Level, ch.Message)
		}
	}
	if code != 0 || len(rep.Checks) != 8 {
		t.Fatalf("exit = %d, checks = %d", code, len(rep.Checks))
	}
}

func TestTeamDoctorDR4FlagsRowsOfNonActivatedProjects(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, false, c)
	e.login(c, "nelson", "admin")
	fakeDaemon(t)
	s := e.openStore()
	id := seedObservation(t, s, "legacy", "sess-legacy", "memoria suelta")

	code, rep := runDoctor(t, e)
	dr4 := rep.check(t, "DR4")
	if dr4.Level != teamLevelFail || !strings.Contains(dr4.Message, "sess-legacy") || !strings.Contains(dr4.Message, "observaciones: "+itoa(id)) {
		t.Fatalf("DR4 = %+v", dr4)
	}
	if code != 1 {
		t.Fatalf("exit = %d, want 1 when a check fails", code)
	}
}

func TestTeamDoctorDR5FlagsSecretsInActiveProjects(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	fakeDaemon(t)
	s := seedActiveProject(t, e, "proyecto-x")
	leaked := seedObservation(t, s, "proyecto-x", "sess-2", "clave "+"AKIA"+"ABCDEFGHIJKLMNOP"+" en el repo")
	pem := seedObservation(t, s, "proyecto-x", "sess-3", "-----BEGIN RSA "+"PRIVATE KEY-----")
	seedObservation(t, s, "proyecto-x", "sess-4", "nada sensible: sk-corto")

	code, rep := runDoctor(t, e)
	dr5 := rep.check(t, "DR5")
	if dr5.Level != teamLevelFail || !strings.Contains(dr5.Message, itoa(leaked)) || !strings.Contains(dr5.Message, itoa(pem)) || !strings.Contains(dr5.Message, "mem_delete") {
		t.Fatalf("DR5 = %+v", dr5)
	}
	if strings.Count(dr5.Message, ",") != 1 {
		t.Fatalf("only the two leaking observations belong in DR5: %s", dr5.Message)
	}
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
}

func TestTeamDoctorDR6PermissionsAndEnvToken(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	fakeDaemon(t)
	path := cloudconfig.Path(e.cfg.DataDir)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	code, rep := runDoctor(t, e)
	if dr6 := rep.check(t, "DR6"); dr6.Level != teamLevelWarn || !strings.Contains(dr6.Message, "644") {
		t.Fatalf("DR6 = %+v", dr6)
	}
	if code != 0 {
		t.Fatalf("a WARN must not fail the run, exit = %d", code)
	}

	_, rep = runDoctor(t, e, "--fix")
	if dr6 := rep.check(t, "DR6"); dr6.Level != teamLevelOK || !dr6.Fixed {
		t.Fatalf("DR6 after --fix = %+v", dr6)
	}
	if mode := fileMode(t, path); mode != 0o600 {
		t.Fatalf("mode after fix = %o", mode)
	}

	t.Setenv("MEMPFZ_CLOUD_TOKEN", "from-env")
	_, rep = runDoctor(t, e, "--fix")
	if dr6 := rep.check(t, "DR6"); dr6.Level != teamLevelWarn || !strings.Contains(dr6.Message, "variable de entorno") {
		t.Fatalf("DR6 env = %+v", dr6)
	}
}

func TestTeamDoctorDR3RemovesVanishedRootsOnFix(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	fakeDaemon(t)
	s := seedActiveProject(t, e, "proyecto-x")
	if err := s.RegisterActivation(e.repo+"-gone", "fantasma", "nelson"); err != nil {
		t.Fatal(err)
	}

	_, rep := runDoctor(t, e)
	if dr3 := rep.check(t, "DR3"); dr3.Level != teamLevelWarn {
		t.Fatalf("DR3 = %+v", dr3)
	}
	_, rep = runDoctor(t, e, "--fix")
	if dr3 := rep.check(t, "DR3"); dr3.Level != teamLevelOK || !dr3.Fixed {
		t.Fatalf("DR3 after fix = %+v", dr3)
	}
	if acts, _ := s.ListActivations(); len(acts) != 1 {
		t.Fatalf("activations = %+v", acts)
	}
}

func TestTeamDoctorDR2AndDR7(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	oldBase, oldFree := teamDaemonBase, teamPortFree
	t.Cleanup(func() { teamDaemonBase, teamPortFree = oldBase, oldFree })

	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	t.Cleanup(foreign.Close)
	teamDaemonBase = func() string { return foreign.URL }
	c.token = "revoked"

	_, rep := runDoctor(t, e)
	if dr7 := rep.check(t, "DR7"); dr7.Level != teamLevelFail {
		t.Fatalf("DR7 = %+v", dr7)
	}
	if dr2 := rep.check(t, "DR2"); dr2.Level != teamLevelFail || !strings.Contains(dr2.Message, "mempfz login") {
		t.Fatalf("DR2 = %+v", dr2)
	}
}

func TestTeamDoctorDR8StalePendingMutations(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	fakeDaemon(t)
	s := seedActiveProject(t, e, "proyecto-x")
	old := time.Now().Add(-time.Hour).UTC().Format("2006-01-02 15:04:05")
	if _, err := s.DB().Exec(`UPDATE sync_mutations SET occurred_at = ? WHERE project = ? AND acked_at IS NULL`, old, "proyecto-x"); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_mutations WHERE project = 'proyecto-x' AND acked_at IS NULL`); n == 0 {
		t.Skip("store did not enqueue mutations for this setup")
	}

	_, rep := runDoctor(t, e)
	if dr8 := rep.check(t, "DR8"); dr8.Level != teamLevelWarn {
		t.Fatalf("DR8 = %+v", dr8)
	}
}

func itoa(n int64) string {
	return strings.TrimSpace(strings.Replace(string(mustJSON(n)), "\n", "", -1))
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
