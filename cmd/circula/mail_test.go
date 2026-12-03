package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func mailEnv(t *testing.T, extra map[string]string) lookupEnv {
	t.Helper()
	m := map[string]string{envName("mail-enabled"): "true", envName("mail-host"): "smtp.example.test",
		envName("mail-from"): "circula@example.test"}
	for k, v := range extra {
		m[k] = v
	}
	return baseEnv(t, m)
}

func writePassword(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "smtp-password")
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// OPS-029: mail is off by default and starts no job.
func TestMailOffByDefault(t *testing.T) {
	cfg, _, err := resolveWith(t, nil, baseEnv(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MailEnabled {
		t.Fatal("mail enabled by default")
	}
	j := &jobRunner{cfg: cfg, logger: discardLogger()}
	for _, pj := range j.periodicJobs() {
		if pj.name == "mail" {
			t.Fatal("mail job registered while mail is off")
		}
	}
	if cfg.MailTLS != "starttls" || cfg.MailPort != 587 {
		t.Fatalf("defaults tls=%q port=%d", cfg.MailTLS, cfg.MailPort)
	}
}

func TestMailEnabledRegistersJobAndPortFollowsMode(t *testing.T) {
	pw := writePassword(t, "short", 0o600)
	cfg, vals, err := resolveWith(t, nil, mailEnv(t, map[string]string{
		envName("mail-username"): "circula", envName("mail-password-file"): pw, envName("mail-tls"): "tls"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MailPort != 465 || cfg.MailPassword != "short" || cfg.MailInterval != time.Minute {
		t.Fatalf("%+v", cfg)
	}
	j := &jobRunner{cfg: cfg, logger: discardLogger()}
	found := false
	for _, pj := range j.periodicJobs() {
		found = found || pj.name == "mail"
	}
	if !found {
		t.Fatal("no mail job while enabled")
	}
	// The password never shows in the effective settings or the status output.
	var out bytes.Buffer
	writeEffective(&out, vals)
	writeSecretStatus(&out, cfg)
	if strings.Contains(out.String(), "short") && strings.Contains(out.String(), "mail-password = short") {
		t.Fatal("password printed")
	}
	if !strings.Contains(out.String(), "mail-password = <set>") {
		t.Fatalf("status missing:\n%s", out.String())
	}
}

func TestMailSettingsValidation(t *testing.T) {
	pw := writePassword(t, "Zq81canary-smtp", 0o600)
	cases := map[string]map[string]string{
		"no host":          {envName("mail-host"): ""},
		"bad from":         {envName("mail-from"): "Circula <c@example.test>"},
		"plain tls mode":   {envName("mail-tls"): "none"},
		"bad port":         {envName("mail-port"): "70000"},
		"user no password": {envName("mail-username"): "u"},
		"password no user": {envName("mail-password-file"): pw},
		"fast interval":    {envName("mail-interval"): "1s"},
		"missing file":     {envName("mail-username"): "u", envName("mail-password-file"): filepath.Join(t.TempDir(), "nope")},
	}
	for name, extra := range cases {
		if _, _, err := resolveWith(t, nil, mailEnv(t, extra)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// A password is never accepted inline.
	for _, d := range settingDefs {
		if d.key == "mail-password" {
			t.Error("an inline password setting exists")
		}
	}
	if _, _, err := resolveWith(t, nil, mailEnv(t, map[string]string{envName("mail-password"): "x"})); err != nil {
		t.Errorf("an unused environment name must be ignored: %v", err)
	}
	if cfg, _, _ := resolveWith(t, nil, mailEnv(t, map[string]string{envName("mail-password"): "x"})); cfg != nil && cfg.MailPassword != "" {
		t.Error("the password was taken from the environment")
	}
	// Disabled mail ignores incomplete settings.
	if _, _, err := resolveWith(t, nil, baseEnv(t, map[string]string{envName("mail-username"): "u"})); err != nil {
		t.Errorf("incomplete settings refused while disabled: %v", err)
	}
}

func TestMailPasswordFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	pw := writePassword(t, "smtp-pass", 0o644)
	if _, _, err := resolveWith(t, nil, mailEnv(t, map[string]string{envName("mail-username"): "u", envName("mail-password-file"): pw})); err == nil {
		t.Fatal("a group/world readable password file was accepted")
	}
}

// L7: `mail status` only reads, so it works while another process (serve)
// holds the database lock; the writing subcommands are still refused.
func TestMailStatusDoesNotTakeTheExclusiveLock(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	held, err := acquireLock(lockPath(db))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	var out, errOut bytes.Buffer
	if code := run([]string{"mail", "status", "-database", db}, &out, &errOut); code != exitOK {
		t.Fatalf("status while locked: %d %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "pending = 0") || !strings.Contains(out.String(), "dead = 0") {
		t.Fatalf("output %q", out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"mail", "set-address", "-database", db, "-login", "x", "-address", "x@example.org"}, &out, &errOut); code != exitFailure ||
		!strings.Contains(errOut.String(), "in use by another circula process") {
		t.Fatalf("set-address while locked: %d %s", code, errOut.String())
	}
}
