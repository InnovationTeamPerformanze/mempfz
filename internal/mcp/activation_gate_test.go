package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

func newGateTestStore(t *testing.T) *store.Store {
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
	return s
}

func writeGateProject(t *testing.T, dir, project string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := mempfz.WriteConfig(dir, &mempfz.Config{
		Version: 1, Server: "https://mempfz.example.com", Project: project,
		Language: "es", CreatedBy: "tester", CreatedAt: "2026-12-16T20:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
}

func gateCall(t *testing.T, s *store.Store, args map[string]any) *mcpgo.CallToolResult {
	t.Helper()
	middleware := activationGateMiddleware(s)
	next := server.ToolHandlerFunc(func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return mcpgo.NewToolResultText("OK"), nil
	})
	result, err := middleware(next)(context.Background(), mcpgo.CallToolRequest{
		Params: mcpgo.CallToolParams{Name: "mem_save", Arguments: args},
	})
	if err != nil {
		t.Fatalf("middleware error: %v", err)
	}
	return result
}

func resultText(result *mcpgo.CallToolResult) string {
	var b strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(mcpgo.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

func TestMCPGateTruthTable(t *testing.T) {
	s := newGateTestStore(t)
	base := t.TempDir()
	inactive := filepath.Join(base, "inactive")
	cloned := filepath.Join(base, "cloned")
	active := filepath.Join(base, "active")
	_ = os.MkdirAll(inactive, 0o755)
	writeGateProject(t, cloned, "cloned-proj")
	writeGateProject(t, active, "active-proj")

	// INACTIVE: no-op message, not an error.
	res := gateCall(t, s, map[string]any{"directory": inactive})
	if res.IsError || !strings.Contains(resultText(res), "no está activo") {
		t.Fatalf("inactive result: isError=%v text=%q", res.IsError, resultText(res))
	}
	// CLONED: no-op message.
	res = gateCall(t, s, map[string]any{"directory": cloned})
	if res.IsError || !strings.Contains(resultText(res), "no está activo") {
		t.Fatalf("cloned result: isError=%v text=%q", res.IsError, resultText(res))
	}
	// ACTIVO: reaches the handler.
	canonical, _ := mempfz.CanonicalPath(active)
	if err := s.RegisterActivation(canonical, "active-proj", "tester"); err != nil {
		t.Fatal(err)
	}
	res = gateCall(t, s, map[string]any{"directory": active})
	if res.IsError || resultText(res) != "OK" {
		t.Fatalf("active result: isError=%v text=%q", res.IsError, resultText(res))
	}
	// ACTIVO + matching explicit project passes.
	res = gateCall(t, s, map[string]any{"directory": active, "project": "active-proj"})
	if res.IsError || resultText(res) != "OK" {
		t.Fatalf("matching project result: isError=%v text=%q", res.IsError, resultText(res))
	}
	// ACTIVO + different explicit project => project_mismatch (G7).
	res = gateCall(t, s, map[string]any{"directory": active, "project": "otro-proyecto"})
	if !res.IsError || !strings.Contains(resultText(res), "project_mismatch") {
		t.Fatalf("mismatch result: isError=%v text=%q", res.IsError, resultText(res))
	}
	// Session operation directory is used when args.directory is absent.
	if err := s.CreateSession("sess-1", "active-proj", active); err != nil {
		t.Fatal(err)
	}
	res = gateCall(t, s, map[string]any{"session_id": "sess-1"})
	if res.IsError || resultText(res) != "OK" {
		t.Fatalf("session directory result: isError=%v text=%q", res.IsError, resultText(res))
	}
}
