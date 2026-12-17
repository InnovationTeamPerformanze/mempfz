package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/setup"
)

func TestTeamSyncPushesPendingAndPullsRemote(t *testing.T) {
	c := newFakeCloud(t)
	c.mutations = append(c.mutations, sessionMutation(5, "sess-remote", "proyecto-x"), observationMutation(6, "obs-remote", "sess-remote", "proyecto-x"))
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")
	s := seedActiveProject(t, e, "proyecto-x")
	pending := countRows(t, s, `SELECT COUNT(*) FROM sync_mutations WHERE project = 'proyecto-x' AND acked_at IS NULL`)
	if pending == 0 {
		t.Fatal("seed produced no pending mutations")
	}

	code, out, errOut := e.run(runTeamSync, "", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var res struct{ Uploaded, Downloaded int }
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Uploaded != pending || res.Downloaded != 2 {
		t.Fatalf("result = %q (%v), pending = %d", out, err, pending)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_mutations WHERE project = 'proyecto-x' AND acked_at IS NULL AND source = 'local'`); n != 0 {
		t.Fatalf("%d mutations left pending after sync", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE sync_id = 'obs-remote'`); n != 1 {
		t.Fatalf("remote observation not applied: %d", n)
	}
}

func TestTeamSyncExitCodes(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	if code, _, _ := e.run(runTeamSync, ""); code != 4 {
		t.Fatalf("no session: exit = %d, want 4", code)
	}
	e.login(c, "nelson", "admin")
	c.srv.Close()
	seedActiveProject(t, e, "proyecto-x")
	if code, _, _ := e.run(runTeamSync, ""); code != 7 {
		t.Fatalf("network: exit = %d, want 7", code)
	}
}

func TestTeamStatusReportsState(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, true, c)
	e.login(c, "nelson", "admin")

	code, out, _ := e.run(runTeamStatus, "", "--json")
	var inactive map[string]any
	if err := json.Unmarshal([]byte(out), &inactive); err != nil || code != 0 || inactive["state"] != "INACTIVO" {
		t.Fatalf("inactive status = %q (%v)", out, err)
	}
	seedActiveProject(t, e, "proyecto-x")
	code, out, _ = e.run(runTeamStatus, "", "--all")
	if code != 0 || !strings.Contains(out, "ACTIVO") || !strings.Contains(out, "proyecto-x") || !strings.Contains(out, "nelson (admin)") {
		t.Fatalf("active status = %q", out)
	}
}

func TestTeamInstallWritesSkillAndStaysInert(t *testing.T) {
	e := newTeamEnv(t, true, nil)
	var installed []string
	oldInstall := teamSetupInstall
	teamSetupInstall = func(name string) (*setup.Result, error) {
		installed = append(installed, name)
		return &setup.Result{Agent: name}, nil
	}
	t.Cleanup(func() { teamSetupInstall = oldInstall })
	agent := setup.SupportedAgents()[0].Name

	code, out, errOut := e.run(runTeamInstall, "", "--agents", agent, "--no-service")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if len(installed) != 1 || installed[0] != agent || !strings.Contains(out, "Todo queda inerte") {
		t.Fatalf("installed = %v, out = %q", installed, out)
	}
	skill, err := os.ReadFile(filepath.Join(e.cfg.DataDir, "skills", "mempfz", "SKILL.md"))
	if err != nil || !strings.Contains(string(skill), "mempfz init") || !strings.Contains(string(skill), "Nunca actives") {
		t.Fatalf("skill = %q (%v)", skill, err)
	}
	if _, err := os.Stat(filepath.Join(e.repo, ".mempfz")); !os.IsNotExist(err) {
		t.Fatal("install must not create any project activation")
	}
	if code, _, _ := e.run(runTeamInstall, "", "--agents", "no-such-agent", "--no-service"); code != 2 {
		t.Fatalf("unknown agent: exit = %d, want 2", code)
	}
}

func TestTeamServiceDefinitionsUsePrefixedLabel(t *testing.T) {
	plist := teamPlist("/usr/local/bin/mempfz", "/home/u/.mempfz")
	for _, want := range []string{"dev.mempfz.daemon", "<string>serve</string>", "MEMPFZ_CLOUD_AUTOSYNC", "MEMPFZ_DATA_DIR", "<key>KeepAlive</key><true/>", "<key>RunAtLoad</key><true/>"} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist misses %q", want)
		}
	}
	unit := teamSystemdUnit("/usr/local/bin/mempfz", "/home/u/.mempfz")
	for _, want := range []string{"ExecStart=/usr/local/bin/mempfz serve", "Environment=MEMPFZ_CLOUD_AUTOSYNC=1", "WantedBy=default.target"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit misses %q", want)
		}
	}
}
