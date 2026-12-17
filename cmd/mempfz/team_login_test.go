package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloudconfig"
)

func TestTeamLoginStoresSessionAndMasksToken(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, false, c)

	code, out, errOut := e.run(runTeamLogin, teamTestToken+"\n", "--server", c.srv.URL, "--username", "nelson", "--token-stdin")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if strings.Contains(out+errOut, teamTestToken) {
		t.Fatalf("full token leaked in output: %s %s", out, errOut)
	}
	if !strings.Contains(out, "mpz_…stuv") {
		t.Fatalf("masked token missing in %q", out)
	}
	cc, err := cloudconfig.Load(e.cfg.DataDir)
	if err != nil || cc.Token != teamTestToken || cc.ServerURL != c.srv.URL {
		t.Fatalf("cloud.json = %+v, %v", cc, err)
	}
	if mode := fileMode(t, cloudconfig.Path(e.cfg.DataDir)); mode != 0o600 {
		t.Fatalf("cloud.json mode = %o", mode)
	}
	if mode := fileMode(t, filepath.Join(e.cfg.DataDir, teamStateFile)); mode != 0o600 {
		t.Fatalf("state.json mode = %o", mode)
	}
	if mode := fileMode(t, e.cfg.DataDir); mode != 0o700 {
		t.Fatalf("data dir mode = %o", mode)
	}
	st, _ := teamReadState(e.cfg.DataDir)
	if st.Username != "nelson" || st.Role != "admin" || st.Version != 1 {
		t.Fatalf("state = %+v", st)
	}
}

func TestTeamLoginMemberRole(t *testing.T) {
	c := newFakeCloud(t)
	c.adminOK = false
	c.probeStatus = 403
	e := newTeamEnv(t, false, c)

	code, _, errOut := e.run(runTeamLogin, teamTestToken, "--server", c.srv.URL, "--username", "ana", "--token-stdin")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if st, _ := teamReadState(e.cfg.DataDir); st.Role != "member" {
		t.Fatalf("role = %q", st.Role)
	}
}

func TestTeamLoginRejectsBadTokenWithoutWriting(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, false, c)

	code, _, _ := e.run(runTeamLogin, "wrong-token", "--server", c.srv.URL, "--username", "nelson", "--token-stdin")
	if code != 4 {
		t.Fatalf("exit = %d, want 4", code)
	}
	if _, err := os.Stat(cloudconfig.Path(e.cfg.DataDir)); !os.IsNotExist(err) {
		t.Fatalf("cloud.json must not exist after a rejected login: %v", err)
	}
}

func TestTeamLoginUnhealthyServerExits7(t *testing.T) {
	c := newFakeCloud(t)
	c.healthStatus = 503
	e := newTeamEnv(t, false, c)

	if code, _, _ := e.run(runTeamLogin, teamTestToken, "--server", c.srv.URL, "--username", "nelson", "--token-stdin"); code != 7 {
		t.Fatalf("exit = %d, want 7", code)
	}
}

func TestTeamLoginUsageErrors(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, false, c)

	cases := map[string][]string{
		"token in argv rejected": {"--server", c.srv.URL, "--username", "nelson", "--token", teamTestToken},
		"http server rejected":   {"--server", "http://example.com", "--username", "nelson", "--token-stdin"},
		"missing username":       {"--server", c.srv.URL, "--token-stdin"},
	}
	for name, args := range cases {
		if code, _, _ := e.run(runTeamLogin, teamTestToken, args...); code != 2 {
			t.Fatalf("%s: exit = %d, want 2", name, code)
		}
	}
}

func TestTeamLogoutClearsTokenKeepsServer(t *testing.T) {
	c := newFakeCloud(t)
	e := newTeamEnv(t, false, c)
	e.login(c, "nelson", "admin")

	if code, _, errOut := e.run(runTeamLogout, ""); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	cc, _ := cloudconfig.Load(e.cfg.DataDir)
	if cc.Token != "" || cc.ServerURL != c.srv.URL {
		t.Fatalf("cloud.json after logout = %+v", cc)
	}
}
