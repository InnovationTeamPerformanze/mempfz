package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
)

// cmdHookState prints INACTIVE, CLONED or ACTIVE for a directory using only
// filesystem stats and activations.cache (no database open).
func cmdHookState(args []string) {
	dir := ""
	if len(args) > 0 {
		dir = strings.TrimSpace(args[0])
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}
	res, err := mempfz.ResolveFast(dir, mempfzDataDir())
	if err != nil {
		fmt.Println("INACTIVE")
		return
	}
	fmt.Println(string(res.State))
}

func mempfzDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("MEMPFZ_DATA_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, mempfz.DirName)
}

// gateHookInvocation implements G4: when the hook cwd is not ACTIVE, every
// hook exits 0 without starting the daemon or touching the database.
// The cleanup restores os.Stdin so in-process tests keep working.
func gateHookInvocation(args []string) (blocked bool, cleanup func()) {
	action := ""
	if len(args) > 0 {
		action = args[0]
	}
	input := []byte{}
	if stdin := os.Stdin; stdin != nil {
		if info, err := stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice == 0 {
			if data, readErr := io.ReadAll(io.LimitReader(stdin, 1<<20)); readErr == nil {
				input = data
			}
		}
	}
	cwd := hookInputCWD(input)
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	res, err := mempfz.ResolveFast(cwd, mempfzDataDir())
	restore := replaceHookStdin(input)
	if err != nil {
		return true, restore
	}
	if res.State == mempfz.StateActive {
		return false, restore
	}
	if res.State == mempfz.StateCloned && action == "claude-bind-session" {
		fmt.Println(mempfz.ClonedNotice())
	}
	return true, restore
}

func hookInputCWD(input []byte) string {
	if len(input) == 0 {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal(input, &payload) != nil {
		first, _, _ := strings.Cut(string(input), "\n")
		if json.Unmarshal([]byte(first), &payload) != nil {
			return ""
		}
	}
	if cwd, ok := payload["cwd"].(string); ok {
		return strings.TrimSpace(cwd)
	}
	return ""
}

func replaceHookStdin(input []byte) func() {
	original := os.Stdin
	reader, writer, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	os.Stdin = reader
	done := make(chan struct{})
	go func() {
		defer close(done)
		if len(input) > 0 {
			_, _ = writer.Write(input)
		}
		_ = writer.Close()
	}()
	return func() {
		_ = reader.Close()
		os.Stdin = original
		select {
		case <-done:
		default:
		}
	}
}
