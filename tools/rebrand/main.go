package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type rule struct {
	old string
	new string
}

type transformer struct {
	orderedRules []rule
	ciBaseRe     *regexp.Regexp
	portRe       *regexp.Regexp
	assetMap     []rule
}

func mustB64(s string) string {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(fmt.Sprintf("invalid base64 %q: %v", s, err))
	}
	return string(b)
}

func newTransformer() *transformer {
	baseLower := mustB64("ZW5ncmFt")
	baseTitle := mustB64("RW5ncmFt")
	baseUpper := mustB64("RU5HUkFN")
	modV3 := mustB64("Z2l0aHViLmNvbS9HZW50bGVtYW4tUHJvZ3JhbW1pbmcvZW5ncmFtL3Yz")
	repoURL := mustB64("Z2l0aHViLmNvbS9HZW50bGVtYW4tUHJvZ3JhbW1pbmcvZW5ncmFt")
	cloudTitle := mustB64("RW5ncmFtIENsb3Vk")
	cloudUpper := mustB64("RU5HUkFNIENMT1VE")
	cloudSlug := mustB64("ZW5ncmFtLWNsb3Vk")
	mempfzPkg := mustB64("Z2VudGxlLWVuZ3JhbQ==")
	mempfzPkgConst := mustB64("R2VudGxlRW5ncmFtUGFja2FnZQ==")

	return &transformer{
		orderedRules: []rule{
			{old: modV3, new: "github.com/InnovationTeamPerformanze/mempfz"},
			{old: repoURL, new: "github.com/InnovationTeamPerformanze/mempfz"},
			{old: "InnovationTeamPerformanze", new: "InnovationTeamPerformanze"},
			{old: "InnovationTeamPerformanze", new: "InnovationTeamPerformanze"},
			{old: "InnovationTeamPerformanze", new: "InnovationTeamPerformanze"},
			{old: "InnovationTeamPerformanze", new: "InnovationTeamPerformanze"},
			{old: mempfzPkgConst, new: "MempfzPackage"},
			{old: mempfzPkg, new: "mempfz"},
			{old: "MEMPFZ_", new: "MEMPFZ_"},
			{old: "MEMPFZ", new: "MEMPFZ"},
			{old: "mempfz", new: "mempfz"},
			{old: "mempfz-pi", new: "mempfz-pi"},
			{old: "mempfz", new: "mempfz"},
			{old: "mempfz-shell", new: "mempfz-shell"},
			{old: "mempfz-agents", new: "mempfz-agents"},
			{old: "mempfz-agent-state", new: "mempfz-agent-state"},
			{old: cloudTitle, new: "MemPFZ Cloud"},
			{old: cloudUpper, new: "MEMPFZ CLOUD"},
			{old: cloudSlug, new: "mempfz-cloud"},
			{old: baseTitle, new: "MemPFZ"},
			{old: baseUpper, new: "MEMPFZ"},
			{old: baseLower, new: "mempfz"},
		},
		ciBaseRe: regexp.MustCompile("(?i)" + regexp.QuoteMeta(baseLower)),
		portRe:   regexp.MustCompile(`\b7437\b`),
		assetMap: []rule{
			{old: "assets/brand/mempfz-logo.svg", new: "assets/brand/mempfz-logo.svg"},
			{old: "assets/brand/mempfz-logo.svg", new: "assets/brand/mempfz-logo.svg"},
			{old: "assets/brand/mempfz-logo.svg", new: "assets/brand/mempfz-logo.svg"},
			{old: "assets/brand/mempfz-icon-512.png", new: "assets/brand/mempfz-icon-512.png"},
			{old: "assets/brand/mempfz-icon-512.png", new: "assets/brand/mempfz-icon-512.png"},
			{old: "assets/brand/mempfz-icon-512.png", new: "assets/brand/mempfz-icon-512.png"},
			{old: "assets/brand/mempfz-logo.svg", new: "assets/brand/mempfz-logo.svg"},
		},
	}
}

func (t *transformer) replaceIdentifiers(s string) string {
	for _, r := range t.orderedRules {
		s = strings.ReplaceAll(s, r.old, r.new)
	}
	s = t.ciBaseRe.ReplaceAllString(s, "mempfz")
	s = strings.ReplaceAll(s, "MemPFZ", "MemPFZ")
	s = strings.ReplaceAll(s, "mempfz", "mempfz")
	s = strings.ReplaceAll(s, "MemPFZ", "MemPFZ")
	s = strings.ReplaceAll(s, "mempfz", "mempfz")
	return s
}

func (t *transformer) transformText(relSlash string, data []byte) []byte {
	if isPreservedVerbatim(relSlash) {
		return data
	}
	s := t.replaceIdentifiers(string(data))
	s = t.portRe.ReplaceAllString(s, "7438")
	for _, r := range t.assetMap {
		s = strings.ReplaceAll(s, r.old, r.new)
	}
	return []byte(s)
}

func (t *transformer) transformRelPath(relSlash string) string {
	parts := strings.Split(relSlash, "/")
	for i, p := range parts {
		parts[i] = t.replaceIdentifiers(p)
	}
	return strings.Join(parts, "/")
}

func isPreservedVerbatim(relSlash string) bool {
	return relSlash == "LICENSE" || relSlash == "NOTICE" || relSlash == "go.sum"
}

func shouldSkipRelPath(relSlash string) bool {
	if relSlash == "." || relSlash == "" {
		return false
	}
	top := relSlash
	if idx := strings.IndexByte(relSlash, '/'); idx >= 0 {
		top = relSlash[:idx]
	}
	switch top {
	case ".git", ".atl", "SPEC.md", "PLAN.md", "NOTES-WORKERS.md":
		return true
	}
	return relSlash == "assets/branding" || strings.HasPrefix(relSlash, "assets/branding/")
}

var binaryExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".ico": true, ".webp": true, ".gz": true, ".zip": true,
	".tar": true, ".woff": true, ".woff2": true, ".ttf": true,
	".otf": true, ".pdf": true, ".db": true, ".sqlite": true,
	".exe": true, ".dll": true, ".so": true, ".dylib": true,
}

func isBinary(relSlash string, data []byte) bool {
	ext := strings.ToLower(filepath.Ext(relSlash))
	if binaryExts[ext] {
		return true
	}
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	return bytes.IndexByte(head, 0) >= 0
}

func writeIfChanged(path string, data []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	existing, err := os.ReadFile(path)
	if err == nil && bytes.Equal(existing, data) {
		return os.Chmod(path, perm)
	}
	return os.WriteFile(path, data, perm)
}

func runRebrand(srcDir, dstDir string) error {
	srcAbs, err := filepath.Abs(srcDir)
	if err != nil {
		return fmt.Errorf("resolve srcDir: %w", err)
	}
	dstAbs, err := filepath.Abs(dstDir)
	if err != nil {
		return fmt.Errorf("resolve dstDir: %w", err)
	}

	info, err := os.Stat(srcAbs)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("srcDir %q is not an accessible directory", srcDir)
	}

	t := newTransformer()
	inPlace := srcAbs == dstAbs

	if inPlace {
		return runInPlace(srcAbs, t)
	}
	return runCopyTransform(srcAbs, dstAbs, t)
}

func runCopyTransform(srcAbs, dstAbs string, t *transformer) error {
	if err := os.MkdirAll(dstAbs, 0o755); err != nil {
		return err
	}

	err := filepath.WalkDir(srcAbs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcAbs, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if shouldSkipRelPath(relSlash) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if relSlash == "." {
			return nil
		}

		dstRel := t.transformRelPath(relSlash)
		dstPath := filepath.Join(dstAbs, filepath.FromSlash(dstRel))

		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_ = os.Remove(dstPath)
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return err
			}
			return os.Symlink(t.replaceIdentifiers(target), dstPath)
		}

		if d.IsDir() {
			return os.MkdirAll(dstPath, 0o755)
		}

		finfo, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !isBinary(relSlash, data) {
			data = t.transformText(relSlash, data)
		}
		return writeIfChanged(dstPath, data, finfo.Mode().Perm())
	})
	if err != nil {
		return err
	}

	return syncBrandAssets(dstAbs)
}

func runInPlace(root string, t *transformer) error {
	var files []string
	var symlinks []string
	var dirs []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == ".git" || relSlash == ".atl" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if relSlash == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			symlinks = append(symlinks, relSlash)
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, relSlash)
			return nil
		}
		files = append(files, relSlash)
		return nil
	})
	if err != nil {
		return err
	}

	for _, relSlash := range files {
		if shouldSkipRelPath(relSlash) {
			continue
		}
		fullPath := filepath.Join(root, filepath.FromSlash(relSlash))
		finfo, err := os.Stat(fullPath)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return err
		}
		if !isBinary(relSlash, data) {
			newData := t.transformText(relSlash, data)
			if !bytes.Equal(newData, data) {
				if err := os.WriteFile(fullPath, newData, finfo.Mode().Perm()); err != nil {
					return err
				}
			}
		}
	}

	for _, relSlash := range symlinks {
		if shouldSkipRelPath(relSlash) {
			continue
		}
		fullPath := filepath.Join(root, filepath.FromSlash(relSlash))
		target, err := os.Readlink(fullPath)
		if err != nil {
			return err
		}
		newTarget := t.replaceIdentifiers(target)
		if newTarget != target {
			if err := os.Remove(fullPath); err != nil {
				return err
			}
			if err := os.Symlink(newTarget, fullPath); err != nil {
				return err
			}
		}
		dir := filepath.Dir(relSlash)
		base := filepath.Base(relSlash)
		newBase := t.replaceIdentifiers(base)
		if newBase != base {
			newP := filepath.Join(root, filepath.FromSlash(dir), newBase)
			if err := os.Rename(fullPath, newP); err != nil {
				return err
			}
		}
	}

	for _, relSlash := range files {
		if shouldSkipRelPath(relSlash) {
			continue
		}
		dir := filepath.Dir(relSlash)
		base := filepath.Base(relSlash)
		newBase := t.replaceIdentifiers(base)
		if newBase != base {
			oldP := filepath.Join(root, filepath.FromSlash(relSlash))
			newP := filepath.Join(root, filepath.FromSlash(dir), newBase)
			if err := os.Rename(oldP, newP); err != nil {
				return err
			}
		}
	}

	sort.Slice(dirs, func(i, j int) bool {
		return strings.Count(dirs[i], "/") > strings.Count(dirs[j], "/")
	})
	for _, relSlash := range dirs {
		if shouldSkipRelPath(relSlash) {
			continue
		}
		parent := filepath.Dir(relSlash)
		base := filepath.Base(relSlash)
		newBase := t.replaceIdentifiers(base)
		if newBase != base {
			oldP := filepath.Join(root, filepath.FromSlash(relSlash))
			newP := filepath.Join(root, filepath.FromSlash(parent), newBase)
			if err := renameOrMergeDir(oldP, newP); err != nil {
				return err
			}
		}
	}

	return syncBrandAssets(root)
}

func renameOrMergeDir(oldP, newP string) error {
	if _, err := os.Stat(newP); errors.Is(err, os.ErrNotExist) {
		return os.Rename(oldP, newP)
	}
	entries, err := os.ReadDir(oldP)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src := filepath.Join(oldP, e.Name())
		dst := filepath.Join(newP, e.Name())
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	return os.Remove(oldP)
}

func syncBrandAssets(root string) error {
	oldBranding := filepath.Join(root, "assets", "branding")
	if err := os.RemoveAll(oldBranding); err != nil {
		return err
	}

	iconSrc := filepath.Join(root, "assets", "brand", "mempfz-icon-512.png")
	iconBytes, err := os.ReadFile(iconSrc)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	piAssets := filepath.Join(root, "plugin", "pi", "assets")
	if info, err := os.Stat(piAssets); err == nil && info.IsDir() {
		dst := filepath.Join(piAssets, "mempfz-logo-only.png")
		if err := writeIfChanged(dst, iconBytes, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s <srcDir> <dstDir>\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	if err := runRebrand(flag.Arg(0), flag.Arg(1)); err != nil {
		fmt.Fprintf(os.Stderr, "rebrand: %v\n", err)
		os.Exit(1)
	}
}
