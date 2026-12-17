package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRebrandTransformAndIdempotency(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	baseLower := mustB64("ZW5ncmFt")
	baseTitle := mustB64("RW5ncmFt")
	baseUpper := mustB64("RU5HUkFN")
	modV3 := mustB64("Z2l0aHViLmNvbS9HZW50bGVtYW4tUHJvZ3JhbW1pbmcvZW5ncmFtL3Yz")
	cloudTitle := mustB64("RW5ncmFtIENsb3Vk")

	files := map[string]string{
		"go.mod":                                 "module " + modV3 + "\n\ngo 1.26.12\n",
		"cmd/" + baseLower + "/main.go":          "package main\nimport _ \"" + modV3 + "/internal/store\"\nconst port = 7438\nconst cloud = \"" + cloudTitle + "\"\nconst other = 17437\n",
		"plugin/pi/assets/" + baseLower + "-logo-only.png": "old-png-bytes",
		"assets/branding/" + baseLower + "-banner.png":     "old-banner",
		"assets/brand/mempfz-icon-512.png":                 "new-mempfz-png",
		"README.md":                                        "![banner](assets/branding/" + baseLower + "-banner.png)\n" + baseTitle + " " + baseUpper + " " + baseLower + " :7438\n",
		"LICENSE":                                          "MIT License\nCopyright (c) Alan Buscaglia\n",
		"SPEC.md":                                          "internal spec should be skipped\n",
		"mixed_case.txt":                                   mustB64("RW5HckFt") + " should be cleaned\n",
	}

	for rel, content := range files {
		full := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := runRebrand(src, dst); err != nil {
		t.Fatalf("first runRebrand failed: %v", err)
	}

	// Verify renamed Go file and contents.
	mainGo, err := os.ReadFile(filepath.Join(dst, "cmd", "mempfz", "main.go"))
	if err != nil {
		t.Fatalf("read renamed main.go: %v", err)
	}
	gotMain := string(mainGo)
	if !strings.Contains(gotMain, "github.com/InnovationTeamPerformanze/mempfz/internal/store") {
		t.Fatalf("module path not rewritten: %s", gotMain)
	}
	if !strings.Contains(gotMain, "const port = 7438") {
		t.Fatalf("default port not rewritten: %s", gotMain)
	}
	if !strings.Contains(gotMain, "const other = 17437") {
		t.Fatalf("non-default port 17437 should not be rewritten: %s", gotMain)
	}
	if !strings.Contains(gotMain, "MemPFZ Cloud") {
		t.Fatalf("cloud title not rewritten: %s", gotMain)
	}

	// Verify skipped files and preserved LICENSE.
	if _, err := os.Stat(filepath.Join(dst, "SPEC.md")); !os.IsNotExist(err) {
		t.Fatalf("SPEC.md should be skipped")
	}
	if _, err := os.Stat(filepath.Join(dst, "assets", "branding")); !os.IsNotExist(err) {
		t.Fatalf("assets/branding should be removed")
	}
	lic, err := os.ReadFile(filepath.Join(dst, "LICENSE"))
	if err != nil || !strings.Contains(string(lic), "Alan Buscaglia") {
		t.Fatalf("LICENSE must remain untouched, got: %q err=%v", string(lic), err)
	}

	// Verify plugin asset replacement.
	piLogo, err := os.ReadFile(filepath.Join(dst, "plugin", "pi", "assets", "mempfz-logo-only.png"))
	if err != nil || string(piLogo) != "new-mempfz-png" {
		t.Fatalf("pi logo not replaced, got %q err=%v", string(piLogo), err)
	}

	// Verify zero case-insensitive matches across dst.
	err = filepath.WalkDir(dst, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.Contains(strings.ToLower(path), baseLower) {
			t.Fatalf("path still contains base name: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(bytes.ToLower(data), []byte(baseLower)) {
			t.Fatalf("file %s still contains base name", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Idempotency: run in-place on dst and verify no changes.
	readmeBefore, _ := os.ReadFile(filepath.Join(dst, "README.md"))
	if err := runRebrand(dst, dst); err != nil {
		t.Fatalf("second in-place runRebrand failed: %v", err)
	}
	readmeAfter, _ := os.ReadFile(filepath.Join(dst, "README.md"))
	if !bytes.Equal(readmeBefore, readmeAfter) {
		t.Fatalf("not idempotent:\nbefore=%s\nafter=%s", readmeBefore, readmeAfter)
	}

	// Verify in-place symlink renaming and target rewriting.
	inPlaceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inPlaceDir, "target.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(baseLower+"-target.txt", filepath.Join(inPlaceDir, baseLower+"-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := runRebrand(inPlaceDir, inPlaceDir); err != nil {
		t.Fatalf("in-place symlink runRebrand failed: %v", err)
	}
	gotTarget, err := os.Readlink(filepath.Join(inPlaceDir, "mempfz-link.txt"))
	if err != nil {
		t.Fatalf("renamed symlink missing: %v", err)
	}
	if gotTarget != "mempfz-target.txt" {
		t.Fatalf("symlink target not rewritten: got %q", gotTarget)
	}
}
