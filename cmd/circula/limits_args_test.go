package main

import (
	"strings"
	"testing"
)

// A word after a flag value ends flag parsing, so an unquoted audit reason
// ("-reason fraud suspected") would be stored as "fraud". The limit commands
// refuse leftover words instead, before they open the database.
func TestLimitCommandsRefuseStrayArguments(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	for _, args := range [][]string{
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "founder01", "-limit-minor", "500000", "-reason", "fraud", "suspected"},
		{"network-limits", "-database", db, "-network", "test-net", "-default-limit-minor", "500000", "-reason", "ticket", "12"},
	} {
		code, out, errOut := runCLI(args...)
		if code != exitUsage || out != "" || !strings.Contains(errOut, "unexpected arguments") {
			t.Errorf("%s with a stray word: %d %q %s", args[0], code, out, errOut)
		}
	}
}

// The same protection holds for every other audited operator command: a
// leftover word must be refused, not silently dropped from the reason.
func TestAuditedOperatorCommandsRefuseStrayArguments(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	for _, args := range [][]string{
		{"break-glass", "open", "-database", db, "-network", "test-net", "-reason", "fraud", "suspected"},
		{"dual-control", "-database", db, "-network", "test-net", "-reason", "fraud", "suspected"},
		{"erase-member", "-database", db, "-network", "test-net", "-reason", "fraud", "suspected"},
		{"reset-password", "-database", db, "-login", "founder01", "-reason", "fraud", "suspected"},
		{"reset-mfa", "-database", db, "-login", "founder01", "-reason", "fraud", "suspected"},
		{"setup-reset", "-database", db, "stray"},
	} {
		code, out, errOut := runCLI(args...)
		if code != exitUsage || out != "" || !strings.Contains(errOut, "unexpected arguments") {
			t.Errorf("%s with a stray word: %d %q %s", args[0], code, out, errOut)
		}
	}
}
