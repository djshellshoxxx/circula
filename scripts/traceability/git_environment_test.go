package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitOutputUsesExplicitRootDespiteInheritedRepository(t *testing.T) {
	// Both repositories are disposable: the red control cannot touch a checkout.
	plain := func(root string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("fixture git %v: %v %s", args, err, b)
		}
		return b
	}
	root, decoy := t.TempDir(), t.TempDir()
	for _, dir := range []string{root, decoy} {
		plain(dir, "init", "-q")
	}
	writeFiles(t, root, map[string]string{"tracked.txt": "target\n"})
	writeFiles(t, decoy, map[string]string{"sentinel.txt": "preserve\n"})
	plain(decoy, "config", "user.name", "preserved decoy")
	plain(decoy, "add", ".")
	config := mustRead(t, filepath.Join(decoy, ".git", "config"))
	index := mustRead(t, filepath.Join(decoy, ".git", "index"))
	writeFiles(t, decoy, map[string]string{"untracked.txt": "must stay untracked\n"})
	for key, value := range map[string]string{
		"GIT_DIR": filepath.Join(decoy, ".git"), "GIT_WORK_TREE": decoy,
		"GIT_COMMON_DIR": filepath.Join(decoy, ".git"), "GIT_INDEX_FILE": filepath.Join(decoy, ".git", "index"),
	} {
		t.Setenv(key, value)
	}
	for _, args := range [][]string{{"config", "user.name", "target fixture"}, {"add", "."}} {
		if b, err := gitOutput(root, args...); err != nil {
			t.Fatalf("gitOutput %v: %v %s", args, err, b)
		}
	}
	if got := strings.TrimSpace(string(plain(root, "ls-files"))); got != "tracked.txt" {
		t.Errorf("explicit root index = %q", got)
	}
	if got := strings.TrimSpace(string(plain(root, "config", "user.name"))); got != "target fixture" {
		t.Errorf("explicit root identity = %q", got)
	}
	if !bytes.Equal(config, mustRead(t, filepath.Join(decoy, ".git", "config"))) {
		t.Error("inherited repository configuration changed")
	}
	if !bytes.Equal(index, mustRead(t, filepath.Join(decoy, ".git", "index"))) {
		t.Error("inherited repository index changed")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
