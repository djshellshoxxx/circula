package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

func TestCLIHelpDeterministicAndComplete(t *testing.T) {
	var helpOut, helpErr bytes.Buffer
	if code := run([]string{"help"}, &helpOut, &helpErr); code != exitOK {
		t.Fatalf("help exit code = %d, want %d (stderr: %s)", code, exitOK, helpErr.String())
	}
	if helpErr.Len() != 0 {
		t.Errorf("help wrote unexpected stderr: %q", helpErr.String())
	}
	want := helpOut.String()

	for _, arg := range []string{"-h", "--help"} {
		var out, errOut bytes.Buffer
		if code := run([]string{arg}, &out, &errOut); code != exitOK {
			t.Errorf("%s exit code = %d, want %d (stderr: %s)", arg, code, exitOK, errOut.String())
		}
		if errOut.Len() != 0 {
			t.Errorf("%s wrote unexpected stderr: %q", arg, errOut.String())
		}
		if out.String() != want {
			t.Errorf("%s output differs from help output", arg)
		}
	}

	// Permuting extraUsage must not change usage() output or mutate extraUsage.
	orig := append([]string(nil), extraUsage...)
	t.Cleanup(func() { extraUsage = orig })
	reversed := append([]string(nil), orig...)
	slices.Reverse(reversed)
	extraUsage = reversed
	beforeCall := append([]string(nil), extraUsage...)

	var permuted bytes.Buffer
	usage(&permuted)
	if permuted.String() != want {
		t.Errorf("usage() output depends on extraUsage registration order:\ngot:\n%s\nwant:\n%s", permuted.String(), want)
	}
	if !slices.Equal(extraUsage, beforeCall) {
		t.Error("usage() mutated extraUsage in place instead of sorting a copy")
	}

	// Verify the extra-command lines printed after "version" are sorted.
	lines := strings.Split(want, "\n")
	versionIdx := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "  version ") {
			versionIdx = i
			break
		}
	}
	if versionIdx < 0 {
		t.Fatalf("help output missing built-in version line:\n%s", want)
	}
	var printedExtra []string
	for _, line := range lines[versionIdx+1:] {
		if line == "" {
			break
		}
		printedExtra = append(printedExtra, line)
	}
	if len(printedExtra) != len(orig) {
		t.Fatalf("printed %d extra usage lines, want %d", len(printedExtra), len(orig))
	}
	if !sort.StringsAreSorted(printedExtra) {
		t.Errorf("extra usage lines are not sorted alphabetically:\n%s", strings.Join(printedExtra, "\n"))
	}

	// Verify every built-in command and every registered extra command is listed.
	listed := map[string]bool{}
	for _, line := range lines {
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			listed[fields[0]] = true
		}
	}
	builtins := []string{
		"serve", "migrate", "backup", "restore", "verify-ledger",
		"maintenance", "setup-reset", "keygen", "admin",
		"reset-password", "reset-mfa", "version",
	}
	for _, cmd := range builtins {
		if !listed[cmd] {
			t.Errorf("help output does not list built-in command %q", cmd)
		}
	}
	extraNames := make([]string, 0, len(extraCommands))
	for name := range extraCommands {
		extraNames = append(extraNames, name)
	}
	sort.Strings(extraNames)
	for _, cmd := range extraNames {
		if !listed[cmd] {
			t.Errorf("help output does not list extra command %q", cmd)
		}
	}

	// Flag spelling hygiene: admin create-operator uses -login, not --login.
	if strings.Contains(want, "--login") {
		t.Errorf("help output still contains --login mismatch:\n%s", want)
	}
	foundCreateOp := false
	for _, line := range lines {
		if strings.HasPrefix(line, "  admin create-operator ") {
			foundCreateOp = true
			if !strings.Contains(line, "-login") {
				t.Errorf("admin create-operator help line missing -login: %q", line)
			}
		}
	}
	if !foundCreateOp {
		t.Error("help output missing admin create-operator line")
	}
}

func TestCLIHelpAdminRecoveryAlignment(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"admin-recovery"}, &out, &errOut)
	if code != exitUsage {
		t.Fatalf("admin-recovery exit code = %d, want %d", code, exitUsage)
	}
	usageText := errOut.String()
	wantSubs := map[string]bool{
		"list":     false,
		"approve":  false,
		"refuse":   false,
		"finalize": false,
		"expire":   false,
	}
	for _, line := range strings.Split(usageText, "\n") {
		if !strings.Contains(line, "circula admin-recovery ") {
			continue
		}
		if !strings.HasPrefix(line, "  circula admin-recovery ") {
			t.Errorf("misaligned admin-recovery usage line: %q", line)
		}
		if strings.Contains(line, "refuse  -network") {
			t.Errorf("extra space after refuse in usage line: %q", line)
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			if _, ok := wantSubs[fields[2]]; ok {
				wantSubs[fields[2]] = true
			}
		}
	}
	for sub, seen := range wantSubs {
		if !seen {
			t.Errorf("admin-recovery usage missing subcommand %q:\n%s", sub, usageText)
		}
	}
}

func TestCLIHelpAllCommandsHandleHelpFlagWithoutDB(t *testing.T) {
	dir := t.TempDir()
	missingDB := filepath.Join(dir, "never-created.db")

	topLevel := []string{
		"serve", "migrate", "backup", "restore", "verify-ledger",
		"maintenance", "keygen", "setup-reset", "admin",
		"reset-mfa", "reset-password", "version", "help",
	}
	extraNames := make([]string, 0, len(extraCommands))
	for name := range extraCommands {
		extraNames = append(extraNames, name)
	}
	sort.Strings(extraNames)
	topLevel = append(topLevel, extraNames...)

	// Test every top-level command with both -h and --help under two env states:
	// (a) CIRCULA_DATABASE set to a non-existent path + synthetic plaintext opt-in,
	// (b) CIRCULA_DATABASE unset. Neither may crash or open/create the database.
	envCases := []struct {
		name string
		db   string
	}{
		{name: "with_db_env", db: missingDB},
		{name: "without_db_env", db: ""},
	}
	for _, ec := range envCases {
		t.Run(ec.name, func(t *testing.T) {
			t.Setenv(envName("database"), ec.db)
			t.Setenv(envName("public-base-url"), "")
			t.Setenv(envName("backup-require-encryption"), "false")
			t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")

			for _, cmd := range topLevel {
				for _, helpFlag := range []string{"-h", "--help"} {
					var out, errOut bytes.Buffer
					code := run([]string{cmd, helpFlag}, &out, &errOut)
					if code != exitOK && code != exitUsage {
						t.Errorf("circula %s %s: exit code = %d, want %d or %d (stdout=%q stderr=%q)",
							cmd, helpFlag, code, exitOK, exitUsage, out.String(), errOut.String())
					}
					if out.Len() == 0 && errOut.Len() == 0 {
						t.Errorf("circula %s %s: produced no output", cmd, helpFlag)
					}
					if _, err := os.Stat(missingDB); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("circula %s %s created or touched database %s (stat err: %v)", cmd, helpFlag, missingDB, err)
					}
				}
			}
		})
	}

	// Commands with subcommands must also handle <subcmd> -h / --help cleanly with exitOK.
	subcommandHelps := [][]string{
		{"admin", "create-operator"},
		{"admin-recovery", "list"},
		{"audit-anchor", "write"},
		{"break-glass", "open"},
		{"erasure", "process-deferred"},
		{"suspend", "start"},
	}
	t.Run("subcommands", func(t *testing.T) {
		t.Setenv(envName("database"), missingDB)
		t.Setenv(envName("backup-require-encryption"), "false")
		t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")

		for _, prefix := range subcommandHelps {
			for _, helpFlag := range []string{"-h", "--help"} {
				args := append(append([]string(nil), prefix...), helpFlag)
				var out, errOut bytes.Buffer
				code := run(args, &out, &errOut)
				if code != exitOK {
					t.Errorf("circula %s: exit code = %d, want %d (stderr=%q)",
						strings.Join(args, " "), code, exitOK, errOut.String())
				}
				if out.Len() == 0 && errOut.Len() == 0 {
					t.Errorf("circula %s: produced no output", strings.Join(args, " "))
				}
				if _, err := os.Stat(missingDB); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("circula %s created or touched database %s (stat err: %v)",
						strings.Join(args, " "), missingDB, err)
				}
			}
		}
	})
}
