package main

import (
	"strings"
	"testing"
)

// The erasure subcommand is strict about its arguments and is listed in help.
func TestErasureProcessDeferredUsage(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	for _, args := range [][]string{
		{"erasure"},
		{"erasure", "bogus"},
		{"erasure", "process-deferred", "-database", db, "extra"},
	} {
		if code, _, _ := runCLI(args...); code != exitUsage {
			t.Errorf("%v: code %d, want usage", args, code)
		}
	}
	code, out, errOut := runCLI("erasure", "process-deferred", "-database", db, "-confirm")
	if code != exitOK {
		t.Fatalf("process-deferred on a database with nothing deferred: code %d: %s", code, errOut)
	}
	if !strings.Contains(out, "0 processed, 0 still blocked") {
		t.Errorf("output: %q", out)
	}
	if _, out, _ := runCLI("help"); !strings.Contains(out, "erasure process-deferred") {
		t.Error("help lacks the erasure command")
	}
}

// Erasure cannot be undone, so the command refuses without -confirm and does nothing.
func TestErasureProcessDeferredNeedsConfirm(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	code, out, errOut := runCLI("erasure", "process-deferred", "-database", db)
	if code != exitUsage {
		t.Fatalf("without -confirm: code %d, want usage", code)
	}
	if !strings.Contains(errOut, "-confirm") {
		t.Errorf("stderr does not ask for -confirm: %q", errOut)
	}
	if strings.Contains(out, "deferred erasures:") {
		t.Errorf("the command ran without -confirm: %q", out)
	}
}
