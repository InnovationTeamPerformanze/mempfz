package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloud/remote"
	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
)

func TestTeamInitNewProjectAsAdmin(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson", "ana", "luis")
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")

	code, out, errOut := e.run(runTeamInit, "", "--project", "proyecto-x", "--members", "ana")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "Proyecto activo.") || !strings.Contains(out, "Commitea la carpeta .mempfz/") {
		t.Fatalf("summary = %q", out)
	}
	data, err := os.ReadFile(mempfz.ConfigPath(e.repo))
	if err != nil {
		t.Fatal(err)
	}
	pc, err := mempfz.ParseConfig(data)
	if err != nil || pc.Project != "proyecto-x" || pc.CreatedBy != "nelson" || pc.Server != c.srv.URL || pc.Language != "es" {
		t.Fatalf("config = %+v, %v", pc, err)
	}
	if _, err := os.Stat(e.repo + "/.mempfz/README.md"); err != nil {
		t.Fatalf("README.md missing: %v", err)
	}
	if !c.granted("nelson", "proyecto-x") || !c.granted("ana", "proyecto-x") || c.granted("luis", "proyecto-x") {
		t.Fatalf("grants = %v", c.grants)
	}
	s := e.openStore()
	acts, err := s.ListActivations()
	if err != nil || len(acts) != 1 || acts[0].Project != "proyecto-x" || acts[0].ActivatedBy != "nelson" || acts[0].RootPath != e.repo {
		t.Fatalf("activations = %+v, %v", acts, err)
	}
}

func TestTeamInitNewProjectAllMembersSkipsDisabled(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson", "ana", "luis")
	c.users[2].Enabled = false
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")

	if code, _, errOut := e.run(runTeamInit, "", "--project", "proyecto-y", "--all-members"); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !c.granted("ana", "proyecto-y") || c.granted("luis", "proyecto-y") {
		t.Fatalf("grants = %v", c.grants)
	}
}

func TestTeamInitNewProjectGuards(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson", "ana")
	e := newTeamEnv(t, true, c)

	if code, _, _ := e.run(runTeamInit, "", "--members", "ana"); code != 4 {
		t.Fatalf("no session: exit = %d, want 4", code)
	}

	e.login(c, "ana", "member")
	code, _, errOut := e.run(runTeamInit, "", "--members", "ana")
	if code != 5 || !strings.Contains(errOut, "pide a un admin que lo inicie") {
		t.Fatalf("member: exit = %d, stderr = %s", code, errOut)
	}

	e.login(c, "nelson", "admin")
	if code, _, _ := e.run(runTeamInit, "", "--project", "proyecto-x"); code != 2 {
		t.Fatalf("missing members: exit = %d, want 2", code)
	}
	if code, _, _ := e.run(runTeamInit, "", "--project", "Bad Name!", "--members", "ana"); code != 2 {
		t.Fatalf("invalid project: exit = %d, want 2", code)
	}
	if code, _, _ := e.run(runTeamInit, "", "--project", "proyecto-x", "--members", "ghost"); code != 2 {
		t.Fatalf("unknown member: exit = %d, want 2", code)
	}
	if _, err := os.Stat(mempfz.ConfigPath(e.repo)); !os.IsNotExist(err) {
		t.Fatalf("no config may be written when init fails: %v", err)
	}
}

func TestTeamInitClonedAccessErrors(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "ana", "member")
	e.writeProjectConfig(c.srv.URL, "proyecto-x")

	c.pullStatus = 403
	if code, _, errOut := e.run(runTeamInit, ""); code != 5 || !strings.Contains(errOut, "pide acceso al admin") {
		t.Fatalf("403: exit = %d, stderr = %s", code, errOut)
	}
	c.pullStatus = 401
	if code, _, _ := e.run(runTeamInit, ""); code != 4 {
		t.Fatalf("401: exit = %d, want 4", code)
	}
	s := e.openStore()
	if acts, _ := s.ListActivations(); len(acts) != 0 {
		t.Fatalf("a failed init must not activate: %+v", acts)
	}
}

func TestTeamInitClonedConfigErrors(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "ana", "member")

	e.writeProjectConfig("https://other.example.com", "proyecto-x")
	if code, _, errOut := e.run(runTeamInit, ""); code != 8 || !strings.Contains(errOut, "other.example.com") {
		t.Fatalf("server mismatch: exit = %d, stderr = %s", code, errOut)
	}

	if err := os.WriteFile(mempfz.ConfigPath(e.repo), []byte(`{"version":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := e.run(runTeamInit, ""); code != 8 || !strings.Contains(errOut, "E_CONFIG_") {
		t.Fatalf("bad config: exit = %d, stderr = %s", code, errOut)
	}
}

func TestTeamInitClonedInitialDownloadIsPagedAndIdempotent(t *testing.T) {
	c := newFakeCloud(t)
	const observations = 120
	seq := int64(1)
	c.mutations = append(c.mutations, sessionMutation(seq, "sess-1", "proyecto-x"))
	for i := 0; i < observations; i++ {
		seq++
		c.mutations = append(c.mutations, observationMutation(seq, fmt.Sprintf("obs-%03d", i), "sess-1", "proyecto-x"))
		if i == 10 {
			seq++
			c.mutations = append(c.mutations, sessionMutation(seq, "sess-other", "otro"))
		}
	}
	e := newTeamEnv(t, true, c)
	e.login(c, "ana", "member")
	e.writeProjectConfig(c.srv.URL, "proyecto-x")

	code, out, errOut := e.run(runTeamInit, "")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "120 memorias descargadas de 1 personas. Proyecto activo.") {
		t.Fatalf("summary = %q", out)
	}
	if !strings.Contains(errOut, "Descargando…") || !strings.Contains(errOut, "(100 %)") {
		t.Fatalf("progress = %q", errOut)
	}
	if c.pages < 2 {
		t.Fatalf("expected paged download, pages = %d", c.pages)
	}
	s := e.openStore()
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE project = ?`, "proyecto-x"); n != observations {
		t.Fatalf("observations = %d, want %d", n, observations)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sessions WHERE project = ?`, "otro"); n != 0 {
		t.Fatalf("non-activated project leaked: %d sessions", n)
	}

	if code, _, errOut := e.run(runTeamInit, ""); code != 0 {
		t.Fatalf("re-run exit = %d, stderr = %s", code, errOut)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE project = ?`, "proyecto-x"); n != observations {
		t.Fatalf("re-run duplicated data: %d observations", n)
	}
}

func TestTeamInitJSONOutput(t *testing.T) {
	c := newFakeCloud(t)
	c.mutations = []remote.PulledMutation{sessionMutation(1, "sess-1", "proyecto-x"), observationMutation(2, "obs-1", "sess-1", "proyecto-x")}
	e := newTeamEnv(t, true, c)
	e.login(c, "ana", "member")
	e.writeProjectConfig(c.srv.URL, "proyecto-x")

	code, out, errOut := e.run(runTeamInit, "", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var res struct {
		Downloaded int    `json:"downloaded"`
		Project    string `json:"project"`
		Active     bool   `json:"active"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Downloaded != 1 || res.Project != "proyecto-x" || !res.Active {
		t.Fatalf("json = %q (%v)", out, err)
	}
}
