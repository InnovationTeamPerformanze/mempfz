package main

import (
	"strings"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

// seedActiveProject activates project in e.repo and stores one observation.
func seedActiveProject(t *testing.T, e *teamEnv, project string) *store.Store {
	t.Helper()
	e.writeProjectConfig("https://mempfz.example.com", project)
	s := e.openStore()
	if err := s.RegisterActivation(e.repo, project, "nelson"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnrollProject(project); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshActivationCache(); err != nil {
		t.Fatal(err)
	}
	seedObservation(t, s, project, "sess-"+project, "nota de "+project)
	return s
}

func seedObservation(t *testing.T, s *store.Store, project, session, content string) int64 {
	t.Helper()
	if err := s.CreateSession(session, project, "/tmp/"+project); err != nil {
		t.Fatal(err)
	}
	id, err := s.AddObservation(store.AddObservationParams{SessionID: session, Type: "decision", Title: "t " + content, Content: content, Project: project, Scope: "project"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTeamLeaveOutsideProjectExits3(t *testing.T) {
	e := newTeamEnv(t, true, nil)
	if code, _, _ := e.run(runTeamLeave, ""); code != 3 {
		t.Fatalf("inactive: exit = %d, want 3", code)
	}
	e.writeProjectConfig("https://mempfz.example.com", "proyecto-x")
	if code, _, _ := e.run(runTeamLeave, ""); code != 3 {
		t.Fatalf("cloned: exit = %d, want 3", code)
	}
}

func TestTeamLeaveKeepsLocalMemory(t *testing.T) {
	e := newTeamEnv(t, true, nil)
	s := seedActiveProject(t, e, "proyecto-x")

	code, out, errOut := e.run(runTeamLeave, "")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "se conserva") {
		t.Fatalf("summary = %q", out)
	}
	if acts, _ := s.ListActivations(); len(acts) != 0 {
		t.Fatalf("activation not removed: %+v", acts)
	}
	if enrolled, _ := s.IsProjectEnrolled("proyecto-x"); enrolled {
		t.Fatal("project still enrolled")
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE project = ?`, "proyecto-x"); n != 1 {
		t.Fatalf("observations = %d, want 1", n)
	}
}

func TestTeamLeavePurgeDeletesOnlyThisProjectLocally(t *testing.T) {
	e := newTeamEnv(t, true, nil)
	s := seedActiveProject(t, e, "proyecto-x")
	if err := s.RegisterActivation(e.repo+"-otro", "otro", "nelson"); err != nil {
		t.Fatal(err)
	}
	seedObservation(t, s, "otro", "sess-otro", "se queda")

	code, out, errOut := e.run(runTeamLeave, "", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "memoria local borrada") {
		t.Fatalf("summary = %q", out)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE project = ?`, "proyecto-x"); n != 0 {
		t.Fatalf("observations left = %d", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sessions WHERE project = ?`, "proyecto-x"); n != 0 {
		t.Fatalf("sessions left = %d", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_mutations WHERE project = ? AND acked_at IS NULL`, "proyecto-x"); n != 0 {
		t.Fatalf("pending mutations left = %d (a purge must not push anything)", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations_fts WHERE observations_fts MATCH 'proyecto'`); n != 0 {
		t.Fatalf("purged project still indexed in FTS: %d rows", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations_fts WHERE observations_fts MATCH 'queda'`); n != 1 {
		t.Fatalf("other project lost its FTS row: %d", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE project = ?`, "otro"); n != 1 {
		t.Fatalf("other project observations = %d, want 1", n)
	}
}

func TestTeamLeavePurgeRequiresConfirmation(t *testing.T) {
	e := newTeamEnv(t, true, nil)
	s := seedActiveProject(t, e, "proyecto-x")

	if code, _, _ := e.run(runTeamLeave, "n\n", "--purge"); code != 2 {
		t.Fatalf("declined: exit = %d, want 2", code)
	}
	if acts, _ := s.ListActivations(); len(acts) != 1 {
		t.Fatalf("declined purge must keep the activation: %+v", acts)
	}
	if code, _, errOut := e.run(runTeamLeave, "y\n", "--purge"); code != 0 {
		t.Fatalf("confirmed: exit = %d, stderr = %s", code, errOut)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM observations WHERE project = ?`, "proyecto-x"); n != 0 {
		t.Fatalf("observations left = %d", n)
	}
}
