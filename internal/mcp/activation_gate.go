package mcp

import (
	"context"
	"os"
	"strings"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	projectpkg "github.com/InnovationTeamPerformanze/mempfz/internal/project"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

// activationGateMiddleware implements G3 and G7 for every MCP tool call.
func activationGateMiddleware(s *store.Store) server.ToolHandlerMiddleware {
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			dir := mcpOperationDirectory(s, req)
			res, err := mempfz.ResolveWithLookup(dir, s.ActivationLookup)
			if err != nil {
				return mcpgo.NewToolResultError("MemPFZ: no se pudo verificar la activación: " + err.Error()), nil
			}
			if res.State != mempfz.StateActive {
				return mcpgo.NewToolResultText(mempfz.NotActiveMessage(dir)), nil
			}
			rawProject, has := req.GetArguments()["project"].(string)
			if has && strings.TrimSpace(rawProject) != "" {
				explicit := projectpkg.CanonicalizeProjectName(rawProject)
				if explicit != res.Project {
					return mcpgo.NewToolResultError("project_mismatch: el proyecto activo en este directorio es \"" + res.Project + "\" y no se puede operar sobre \"" + rawProject + "\""), nil
				}
			}
			return next(ctx, req)
		}
	}
}

func mcpOperationDirectory(s *store.Store, req mcpgo.CallToolRequest) string {
	args := req.GetArguments()
	if dir, ok := args["directory"].(string); ok && strings.TrimSpace(dir) != "" {
		return strings.TrimSpace(dir)
	}
	if sessionID, ok := args["session_id"].(string); ok && strings.TrimSpace(sessionID) != "" {
		if session, err := s.GetSession(strings.TrimSpace(sessionID)); err == nil && session != nil && strings.TrimSpace(session.Directory) != "" {
			return strings.TrimSpace(session.Directory)
		}
	}
	if dir, ok := args["cwd"].(string); ok && strings.TrimSpace(dir) != "" {
		return strings.TrimSpace(dir)
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}
