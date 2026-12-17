package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestMCPOnlyFileRegistrations(t *testing.T) {
	command := filepath.Join(t.TempDir(), "directory with spaces", "mempfz.exe")
	quoted, _ := json.Marshal(command)
	local := func(profile string) string {
		return `{"type":"local","enabled":true,"command":[` + string(quoted) + `,"mcp","--tools=` + profile + `"]}`
	}
	for _, host := range []struct {
		name                                                                string
		ensure                                                              func(string, string) (string, error)
		unrelated, agent, custom, malformed, conflict, disabled, disabledV2 string
	}{
		{"codex", ensureCodexMCPOnly, "\ufeff# keep\nmodel_instructions_file = 'keep.md'\n", formatCodexMemPFZBlock(command, "--tools=agent"), formatCodexMemPFZBlock(command, "--tools=mem_save,mem_search"), "bad = bare\n", "[mcp_servers.mempfz]\nurl = 'https://example.test'\n", formatCodexMemPFZBlock(command, "--tools=agent") + "\nenabled = false\n", ""},
		{"opencode", ensureOpenCodeMCPOnly, "\ufeff{\n// keep this comment\n\"mcp\":{\"servers\":{\"other\":{\"type\":\"remote\"}}},\n\"plugin\":[\"keep\"]\n}", "{\"mcp\":{\"mempfz\":" + local("agent") + "}}", "{\"mcp\":{\"servers\":{\"mempfz\":" + local("mem_save,mem_search") + "}}}", "{\"mcp\":{", "{\"mcp\":{\"mempfz\":{\"type\":\"remote\"}}}", "{\"mcp\":{\"mempfz\":" + strings.Replace(local("agent"), "true", "false", 1) + "}}", "{\"mcp\":{\"servers\":{\"mempfz\":{\"type\":\"local\",\"command\":[" + string(quoted) + ",\"mcp\",\"--tools=core\"],\"disabled\":true}}}}"},
	} {
		for _, tc := range []struct {
			name, input, want string
			fail              bool
		}{
			{"absent", "", "core", false}, {"unrelated", host.unrelated, "core", false},
			{"agent", host.agent, "agent", false}, {"custom", host.custom, "mem_save,mem_search", false},
			{"malformed", host.malformed, "", true}, {"conflict", host.conflict, "", true}, {"disabled", host.disabled, "", true}, {"disabled v2", host.disabledV2, "", true},
		} {
			if tc.name == "disabled v2" && host.name != "opencode" {
				continue
			}
			t.Run(host.name+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "config")
				if tc.input != "" {
					if err := os.WriteFile(path, []byte(tc.input), 0600); err != nil {
						t.Fatal(err)
					}
				}
				message, err := host.ensure(path, command)
				if (err != nil) != tc.fail || !strings.Contains(message, tc.want) {
					t.Fatalf("message=%q err=%v", message, err)
				}
				first, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if tc.fail || tc.name == "agent" || tc.name == "custom" {
					if string(first) != tc.input {
						t.Fatal("existing entry changed")
					}
				} else if !strings.Contains(string(first), "--tools=core") {
					t.Fatalf("missing core entry: %s", first)
				}
				if tc.name == "unrelated" && (!strings.HasPrefix(string(first), "\ufeff") || !strings.Contains(string(first), "keep")) {
					t.Fatalf("unrelated settings lost: %s", first)
				}
				if !tc.fail {
					if msg, err := host.ensure(path, command); err != nil || !strings.Contains(msg, "Retained") {
						t.Fatalf("repeat: %q %v", msg, err)
					}
					second, err := os.ReadFile(path)
					if err != nil || string(first) != string(second) {
						t.Fatalf("second run wrote config: %v", err)
					}
				}
				files, err := os.ReadDir(dir)
				if err != nil || len(files) != 1 {
					t.Fatalf("unexpected config files: %v %v", files, err)
				}
			})
		}
	}
}

func TestCodexMCPOnlyIgnoresNestedMCPServersAssignments(t *testing.T) {
	command := filepath.Join(t.TempDir(), "mempfz")
	for name, nestedValue := range map[string]string{
		"scalar":       `"KEEP"`,
		"inline table": `{ other = "KEEP" }`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			original := "[mcp_servers.other]\ncommand = \"other\"\n[mcp_servers.other.env]\nmcp_servers = " + nestedValue + "\n"
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := ensureCodexMCPOnly(path, command); err != nil {
				t.Fatalf("register root MemPFZ entry: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var config struct {
				Servers map[string]map[string]any `toml:"mcp_servers"`
			}
			if err := toml.Unmarshal(data, &config); err != nil {
				t.Fatalf("updated TOML is invalid: %v\n%s", err, data)
			}
			if config.Servers["mempfz"]["command"] != command || config.Servers["other"]["command"] != "other" {
				t.Fatalf("root or unrelated MCP entry missing: %#v", config.Servers)
			}
		})
	}
}

func TestMCPOnlyNewConfigKeepsRestrictiveMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new-config")
	if _, err := writeMCPOnly(path, []byte("config")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("new config mode = %04o, want 0600", info.Mode().Perm())
	}
}

func TestMCPOnlyRejectsSymlinkConfig(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "config")
	original := []byte("model = \"keep\"\n")
	if err := os.WriteFile(target, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := ensureCodexMCPOnly(link, filepath.Join(dir, "mempfz")); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink refusal, got %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(original) {
		t.Fatalf("symlink target changed: %q %v", got, err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced: info=%v err=%v", info, err)
	}
}

func TestRetainedMCPCodexInlineTable(t *testing.T) {
	command := filepath.Join(t.TempDir(), "mempfz")
	path := filepath.Join(t.TempDir(), "config.toml")
	original := `mcp_servers = { other = { command = "other", args = [] } }` + "\nmodel = \"keep\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureCodexMCPOnly(path, command); err != nil {
		t.Fatalf("register into inline table: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Servers map[string]map[string]any `toml:"mcp_servers"`
		Model   string                    `toml:"model"`
	}
	if err := toml.Unmarshal(data, &config); err != nil {
		t.Fatalf("updated TOML is invalid: %v\n%s", err, data)
	}
	if config.Model != "keep" || config.Servers["other"]["command"] != "other" {
		t.Fatalf("unrelated Codex config changed: %#v", config)
	}
	fields := config.Servers["mempfz"]
	if fields["command"] != command {
		t.Fatalf("MemPFZ command = %#v, want %q", fields["command"], command)
	}
	args, err := stringMCPArgs(fields["args"])
	if err != nil || !slices.Equal(args, []string{"mcp", coreMCPFlag}) {
		t.Fatalf("MemPFZ args = %#v, %v", args, err)
	}
}

func TestRetainedMCPRejectsUnknownTool(t *testing.T) {
	for _, selection := range []string{"cor", "mem_save,mem_serach", "core,missing_tool", "standalone defaults"} {
		t.Run(selection, func(t *testing.T) {
			if message, err := retainedMCP("mempfz", "mempfz", []string{"mcp", "--tools=" + selection}); err == nil || !strings.Contains(err.Error(), "unknown") || message != "" {
				t.Fatalf("retained unknown selection: message=%q err=%v", message, err)
			}
		})
	}
	for _, selection := range []string{"all", "core", "agent", "admin", "mem_save,mem_search"} {
		t.Run("valid/"+selection, func(t *testing.T) {
			if message, err := retainedMCP("mempfz", "mempfz", []string{"mcp", "--tools=" + selection}); err != nil || !strings.Contains(message, selection) {
				t.Fatalf("retained valid selection: message=%q err=%v", message, err)
			}
		})
	}
	for name, args := range map[string][]string{
		"omitted":        {"mcp"},
		"explicit empty": {"mcp", "--tools="},
		"whitespace":     {"mcp", "--tools= "},
	} {
		t.Run("defaults/"+name, func(t *testing.T) {
			if message, err := retainedMCP("mempfz", "mempfz", args); err != nil || !strings.Contains(message, "standalone defaults") {
				t.Fatalf("retained defaults: message=%q err=%v", message, err)
			}
		})
	}
}

func TestMCPOnlyFailedWritePreservesExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	original := "model = \"keep\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	oldWriter := writeMCPOnlyTemp
	t.Cleanup(func() { writeMCPOnlyTemp = oldWriter })
	writeMCPOnlyTemp = func(file *os.File, data []byte) (int, error) {
		_, _ = file.Write(data[:len(data)/2])
		return 0, fmt.Errorf("disk full")
	}
	if _, err := ensureCodexMCPOnly(path, filepath.Join(t.TempDir(), "mempfz")); err == nil {
		t.Fatal("expected staged write failure")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != original {
		t.Fatalf("failed write changed original config: %q %v", after, err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatalf("temporary file leaked: files=%v err=%v", files, err)
	}
}

func TestClaudeMCPOnlyRegistration(t *testing.T) {
	for _, name := range []string{"absent", "unrelated", "agent", "custom", "malformed", "duplicate", "remote", "unrecognized", "disabled", "unverified add"} {
		t.Run(name, func(t *testing.T) {
			resetSetupSeams(t)
			home := useTestHome(t)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			path := filepath.Join(home, ".claude.json")
			command := filepath.Join(home, "bin with spaces", "mempfz.exe")
			osExecutable = func() (string, error) { return command, nil }
			lookPathFn = func(string) (string, error) { return "claude", nil }
			entry := func(flag string) string {
				return fmt.Sprintf(`{"type":"stdio","command":%q,"args":["mcp",%q]}`, command, flag)
			}
			config := func(server string) string {
				return `{"preserve":true,"mcpServers":{"other":{"type":"sse","url":"https://example.test"},"mempfz":` + server + `}}`
			}
			cases := map[string]string{
				"unrelated": `{"preserve":true,"mcpServers":{"other":{"type":"sse","url":"https://example.test"}}}`,
				"agent":     config(entry("--tools=agent")), "custom": config(entry("--tools=mem_save,mem_search")),
				"malformed": `{"mcpServers":`, "duplicate": `{"mcpServers":{},"mcpServers":{}}`,
				"remote":       config(`{"type":"sse","url":"https://example.test"}`),
				"unrecognized": config(`{"command":"unknown","args":["mcp","--tools=core"]}`),
				"disabled":     strings.Replace(config(entry("--tools=agent")), `"preserve":true`, `"disabledMcpServers":["mempfz"]`, 1),
			}
			original := cases[name]
			if original != "" {
				if err := os.WriteFile(path, []byte(original), 0600); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			runner := func(bin string, args ...string) ([]byte, error) {
				calls++
				if bin != "claude" || !slices.Equal(args, []string{"mcp", "add", "--transport", "stdio", "--scope", "user", "mempfz", "--", command, "mcp", "--tools=core"}) {
					t.Fatalf("unexpected command: %s %v", bin, args)
				}
				if name == "unverified add" {
					return nil, nil
				}
				return nil, os.WriteFile(path, []byte(config(entry("--tools=core"))), 0600)
			}
			msg, err := ensureClaudeCodeMCPOnly(runner)
			switch name {
			case "absent", "unrelated":
				if err != nil || calls != 1 || !strings.Contains(msg, "core") {
					t.Fatalf("%q %v calls=%d", msg, err, calls)
				}
				first, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(first), `"other"`) {
					t.Fatalf("missing other server: %v", err)
				}
				if _, err := ensureClaudeCodeMCPOnly(runner); err != nil || calls != 1 {
					t.Fatalf("repeat: %v calls=%d", err, calls)
				}
				second, err := os.ReadFile(path)
				if err != nil || string(first) != string(second) {
					t.Fatalf("repeat changed file: %v", err)
				}
			case "agent", "custom":
				if err != nil || calls != 0 || !strings.Contains(msg, "Retained") {
					t.Fatalf("%q %v calls=%d", msg, err, calls)
				}
			case "unverified add":
				if err == nil || calls != 1 {
					t.Fatalf("unverified add: %v calls=%d", err, calls)
				}
			default:
				if err == nil || calls != 0 {
					t.Fatalf("expected refusal: %v calls=%d", err, calls)
				}
			}
			if original != "" && name != "unrelated" {
				after, err := os.ReadFile(path)
				if err != nil || string(after) != original {
					t.Fatalf("existing file changed: %v", err)
				}
			}
		})
	}
}
