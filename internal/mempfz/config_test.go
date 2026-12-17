package mempfz

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validConfig() *Config {
	return &Config{
		Version: 1, Server: "https://mempfz.example.com", Project: "proyecto-x",
		Language: "es", CreatedBy: "nelson", CreatedAt: "2026-12-16T20:00:00Z",
	}
}

func TestParseConfigRejectsInvalidContracts(t *testing.T) {
	data, _ := json.Marshal(validConfig())
	if _, err := ParseConfig(data); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	cases := []struct {
		name string
		raw  string
		code string
	}{
		{"unknown field", `{"version":1,"server":"https://x.example","project":"abc","language":"es","unknown":1}`, CodeConfigParse},
		{"bad json", `{`, CodeConfigParse},
		{"too large", `{"version":1,"server":"https://x.example","project":"abc","language":"es","padding":"` + strings.Repeat("a", 5000) + `"}`, CodeConfigParse},
		{"version", `{"version":2,"server":"https://x.example","project":"abc","language":"es"}`, CodeConfigVersion},
		{"http server", `{"version":1,"server":"http://x.example","project":"abc","language":"es"}`, CodeConfigServer},
		{"path server", `{"version":1,"server":"https://x.example/path","project":"abc","language":"es"}`, CodeConfigServer},
		{"trailing slash", `{"version":1,"server":"https://x.example/","project":"abc","language":"es"}`, CodeConfigServer},
		{"project", `{"version":1,"server":"https://x.example","project":"A B","language":"es"}`, CodeConfigProject},
		{"language", `{"version":1,"server":"https://x.example","project":"abc","language":"spa"}`, CodeConfigLanguage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig([]byte(tc.raw))
			var cfgErr *ConfigError
			if !errors.As(err, &cfgErr) || cfgErr.Code != tc.code {
				t.Fatalf("err=%v, want code %s", err, tc.code)
			}
		})
	}
}

func TestResolveFastStatesAndCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "work", "project")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(home, ".mempfz")

	res, err := ResolveFast(filepath.Join(root, "sub"), dataDir)
	if err != nil || res.State != StateInactive {
		t.Fatalf("no config state=%v err=%v, want INACTIVE", res.State, err)
	}
	cfg := validConfig()
	if err := WriteConfig(root, cfg); err != nil {
		t.Fatal(err)
	}
	res, err = ResolveFast(filepath.Join(root, "sub"), dataDir)
	if err != nil || res.State != StateCloned || res.Project != cfg.Project {
		t.Fatalf("cloned state=%v project=%q err=%v", res.State, res.Project, err)
	}
	canonicalRoot, err := CanonicalPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteCache(dataDir, []Activation{{RootPath: canonicalRoot, Project: cfg.Project}}); err != nil {
		t.Fatal(err)
	}
	res, err = ResolveFast(filepath.Join(root, "sub"), dataDir)
	if err != nil || res.State != StateActive {
		t.Fatalf("active state=%v err=%v", res.State, err)
	}
	// A different project in the cache must not activate this root.
	if err := WriteCache(dataDir, []Activation{{RootPath: canonicalRoot, Project: "otro"}}); err != nil {
		t.Fatal(err)
	}
	res, err = ResolveFast(root, dataDir)
	if err != nil || res.State != StateCloned {
		t.Fatalf("wrong-project cache state=%v err=%v, want CLONED", res.State, err)
	}
}

func TestResolveWithLookupAndNotActiveMessage(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "repo")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteConfig(root, validConfig()); err != nil {
		t.Fatal(err)
	}
	canonicalRoot, _ := CanonicalPath(root)
	res, err := ResolveWithLookup(root, func(r, p string) (bool, error) {
		return r == canonicalRoot && p == "proyecto-x", nil
	})
	if err != nil || res.State != StateActive {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if msg := NotActiveMessage(root); !strings.Contains(msg, "mempfz init") || !strings.Contains(msg, root) {
		t.Fatalf("unexpected message: %q", msg)
	}
	if !IsNotActivated(&ErrNotActivated{State: StateCloned, Dir: root}) {
		t.Fatal("IsNotActivated failed")
	}
}
