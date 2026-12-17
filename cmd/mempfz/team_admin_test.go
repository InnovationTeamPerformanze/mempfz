package main

import (
	"strings"
	"testing"
)

func TestTeamAdminUserAddPrintsInvitationOnce(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson")
	e := newTeamEnv(t, false, c)
	e.login(c, "nelson", "admin")

	code, out, errOut := e.run(runTeamAdmin, "", "user", "add", "ana", "--email", "ana@example.com")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{
		"curl -fsSL " + c.srv.URL + "/install.sh | sh",
		"echo 'mpz_live_NEWTOKEN1' | mempfz login --server " + c.srv.URL + " --username ana --token-stdin",
		"mempfz init",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("invitation misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, teamTestToken) {
		t.Fatal("the admin's own token leaked")
	}
}

func TestTeamAdminGrantAndRevoke(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson", "ana")
	e := newTeamEnv(t, false, c)
	e.login(c, "nelson", "admin")

	if code, _, errOut := e.run(runTeamAdmin, "", "grant", "ana", "proyecto-x"); code != 0 {
		t.Fatalf("grant exit = %d, stderr = %s", code, errOut)
	}
	if !c.granted("ana", "proyecto-x") {
		t.Fatal("grant not stored")
	}
	if code, _, _ := e.run(runTeamAdmin, "", "grant", "ana", "proyecto-x"); code != 0 {
		t.Fatalf("repeated grant must be idempotent, exit = %d", code)
	}
	code, out, _ := e.run(runTeamAdmin, "", "project", "members", "proyecto-x")
	if code != 0 || !strings.Contains(out, "ana") {
		t.Fatalf("members: exit = %d, out = %q", code, out)
	}
	if code, _, _ := e.run(runTeamAdmin, "", "revoke", "ana", "proyecto-x"); code != 0 || c.granted("ana", "proyecto-x") {
		t.Fatalf("revoke: exit = %d, grants = %v", code, c.grants)
	}
}

func TestTeamAdminTokenRotateRevokesPreviousTokens(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson", "ana")
	c.tokens["p-ana"] = []teamTokenMeta{{ID: "old-1", PrincipalID: "p-ana", TokenPrefix: "a"}, {ID: "old-2", PrincipalID: "p-ana", TokenPrefix: "b"}}
	e := newTeamEnv(t, false, c)
	e.login(c, "nelson", "admin")

	code, out, errOut := e.run(runTeamAdmin, "", "token", "rotate", "ana")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "mpz_live_NEWTOKEN1") || !strings.Contains(out, "2 tokens anteriores") {
		t.Fatalf("output = %q", out)
	}
	active := 0
	for _, tok := range c.tokens["p-ana"] {
		if tok.RevokedAt == nil {
			active++
			if tok.ID == "old-1" || tok.ID == "old-2" {
				t.Fatalf("old token %s still active", tok.ID)
			}
		}
	}
	if active != 1 {
		t.Fatalf("active tokens = %d, want only the new one", active)
	}
}

func TestTeamAdminErrorMapping(t *testing.T) {
	c := newFakeCloud(t)
	c.seedUsers("nelson", "ana")
	e := newTeamEnv(t, false, c)
	e.login(c, "nelson", "admin")

	c.adminOK = false
	if code, _, _ := e.run(runTeamAdmin, "", "user", "list"); code != 5 {
		t.Fatalf("403: exit = %d, want 5", code)
	}
	c.adminOK = true
	c.token = "rotated-elsewhere"
	if code, _, _ := e.run(runTeamAdmin, "", "user", "list"); code != 4 {
		t.Fatalf("401: exit = %d, want 4", code)
	}
	c.token = teamTestToken
	if code, _, _ := e.run(runTeamAdmin, "", "grant", "ghost", "proyecto-x"); code != 2 {
		t.Fatalf("unknown user: exit = %d, want 2", code)
	}
	if code, _, _ := e.run(runTeamAdmin, "", "bogus"); code != 2 {
		t.Fatalf("usage: exit = %d, want 2", code)
	}

	c.srv.Close()
	if code, _, _ := e.run(runTeamAdmin, "", "user", "list"); code != 7 {
		t.Fatalf("network: exit = %d, want 7", code)
	}
}
