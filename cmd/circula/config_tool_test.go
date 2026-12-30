package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigToolShowRedactsSecretsAndReportsSources(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "never-created.db")
	encVal := "config-tool-enc-secret-value-0123456789"
	tokVal := "config-tool-metrics-token-9876543210"
	encFile := writeSecret(t, encVal, 0o600)

	cfgPath := filepath.Join(dir, "config.json")
	cfgBody := map[string]any{
		"database":                   db,
		"public-base-url":            "https://circula.example.test",
		"listen":                     "127.0.0.1:9191",
		"log-level":                  "warn",
		"backup-encryption-key-file": encFile,
	}
	b, _ := json.MarshalIndent(cfgBody, "", "  ")
	if err := os.WriteFile(cfgPath, b, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv(envName("metrics-token"), tokVal)
	t.Setenv(envName("log-format"), "text")

	var out, errOut bytes.Buffer
	code := run([]string{"config-tool", "show", "-for-serve", "-config", cfgPath, "-shutdown-grace", "15s", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("config-tool show code = %d, want 0; err=%s", code, errOut.String())
	}
	for _, secret := range []string{encVal, tokVal} {
		if strings.Contains(out.String()+errOut.String(), secret) {
			t.Fatalf("config-tool show leaked secret %q", secret)
		}
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("config-tool show touched database: %v", err)
	}

	var parsed configShowReport
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	find := func(k string) *configSettingView {
		for i := range parsed.Settings {
			if parsed.Settings[i].Key == k {
				return &parsed.Settings[i]
			}
		}
		return nil
	}
	if s := find("listen"); s == nil || s.Value != "127.0.0.1:9191" || s.Source != "file" {
		t.Errorf("listen = %+v, want file/127.0.0.1:9191", s)
	}
	if s := find("log-format"); s == nil || s.Value != "text" || s.Source != "env" {
		t.Errorf("log-format = %+v, want env/text", s)
	}
	if s := find("shutdown-grace"); s == nil || s.Value != "15s" || s.Source != "flag" {
		t.Errorf("shutdown-grace = %+v, want flag/15s", s)
	}
	if s := find("backup-dir"); s == nil || s.Source != "derived" {
		t.Errorf("backup-dir = %+v, want derived", s)
	}
	if s := find("request-timeout"); s == nil || s.Source != "default" {
		t.Errorf("request-timeout = %+v, want default", s)
	}
	if parsed.Secrets["backup-encryption-key"] != "<set>" || parsed.Secrets["metrics-token"] != "<set>" || parsed.Secrets["backup-key"] != "<unset>" {
		t.Errorf("secrets = %+v", parsed.Secrets)
	}

	// Text mode also succeeds and never leaks secrets.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "show", "-for-serve", "-config", cfgPath}, &out, &errOut); code != exitOK {
		t.Fatalf("config-tool show text code = %d, want 0; err=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), encVal) || strings.Contains(out.String(), tokVal) {
		t.Fatal("config-tool show text leaked secrets")
	}
}

func TestConfigToolValidateWithoutTouchingDB(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "untouched.db")

	var out, errOut bytes.Buffer
	code := run([]string{"config-tool", "validate", "-for-serve", "-database", db, "-public-base-url", "https://circula.example.test", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("validate valid config code = %d, want 0; out=%s err=%s", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("config-tool validate created database")
	}

	// Invalid for-serve config (missing public-base-url) -> exitUsage (2).
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "validate", "-for-serve", "-database", db, "-json"}, &out, &errOut); code != exitUsage {
		t.Fatalf("missing public-base-url code = %d, want %d", code, exitUsage)
	}

	// Invalid serve file check (tls-cert-file without tls-key-file) -> exitUsage (2).
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "validate", "-for-serve", "-database", db, "-public-base-url", "https://circula.example.test", "-tls-cert-file", filepath.Join(dir, "cert.pem")}, &out, &errOut); code != exitUsage {
		t.Fatalf("unmatched tls-cert-file code = %d, want %d", code, exitUsage)
	}
}

func TestConfigToolSetDryRunApplyAndFailClosedGuards(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "circula.db")
	cfgPath := filepath.Join(dir, "config.json")
	orig := `{
  "database": "` + filepath.ToSlash(db) + `",
  "public-base-url": "https://circula.example.test",
  "log-level": "info",
  "backup-require-encryption": false,
  "backup-allow-plaintext-synthetic": true
}
`
	if err := os.WriteFile(cfgPath, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run by default: reports before/after diff, does NOT modify file.
	var out, errOut bytes.Buffer
	code := run([]string{"config-tool", "set", "-file", cfgPath, "-key", "log-level", "-value", "debug", "-for-serve", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("dry-run set code = %d, want 0; err=%s", code, errOut.String())
	}
	var dryRes configSetReport
	if err := json.Unmarshal(out.Bytes(), &dryRes); err != nil {
		t.Fatalf("dry-run JSON: %v\n%s", err, out.String())
	}
	if dryRes.Applied || dryRes.Before != "info" || dryRes.After != "debug" {
		t.Errorf("dry-run result = %+v", dryRes)
	}
	diskAfterDry, _ := os.ReadFile(cfgPath)
	if string(diskAfterDry) != orig {
		t.Fatal("dry-run modified config file on disk")
	}

	// 2. Apply atomically with -apply.
	out.Reset()
	errOut.Reset()
	code = run([]string{"config-tool", "set", "-file", cfgPath, "-key", "log-level", "-value", "debug", "-for-serve", "-apply", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("apply set code = %d, want 0; err=%s", code, errOut.String())
	}
	var applyRes configSetReport
	if err := json.Unmarshal(out.Bytes(), &applyRes); err != nil {
		t.Fatal(err)
	}
	if !applyRes.Applied || applyRes.Before != "info" || applyRes.After != "debug" {
		t.Errorf("apply result = %+v", applyRes)
	}
	vals, err := readConfigFile(cfgPath)
	if err != nil {
		t.Fatalf("readConfigFile after apply: %v", err)
	}
	if vals["log-level"] != "debug" || vals["public-base-url"] != "https://circula.example.test" {
		t.Errorf("applied file values = %+v", vals)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(cfgPath)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("config file mode = %04o, want 0600", fi.Mode().Perm())
		}
	}

	// 3. Reject ALL secret keys (SEC-027).
	beforeSecrets := sha(t, cfgPath)
	for _, sd := range secretDefs {
		out.Reset()
		errOut.Reset()
		if code := run([]string{"config-tool", "set", "-file", cfgPath, "-key", sd.name, "-value", "should-never-be-written-123456", "-apply"}, &out, &errOut); code != exitUsage {
			t.Errorf("secret key %s: code = %d, want %d", sd.name, code, exitUsage)
		}
	}
	if sha(t, cfgPath) != beforeSecrets {
		t.Fatal("attempting to set secret key modified config file")
	}

	// 4. Reject unknown key.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "set", "-file", cfgPath, "-key", "no-such-setting", "-value", "x", "-apply"}, &out, &errOut); code != exitUsage {
		t.Errorf("unknown key code = %d, want %d", code, exitUsage)
	}

	// 5. Reject invalid setting value before writing (full validation).
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "set", "-file", cfgPath, "-key", "log-level", "-value", "verbose", "-apply"}, &out, &errOut); code != exitUsage {
		t.Errorf("invalid value code = %d, want %d; err=%s", code, exitUsage, errOut.String())
	}
	if sha(t, cfgPath) != beforeSecrets {
		t.Fatal("invalid value modified config file")
	}

	// 6. Missing file refused unless -create is passed.
	newCfg := filepath.Join(dir, "new-config.json")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "set", "-file", newCfg, "-key", "database", "-value", db, "-apply"}, &out, &errOut); code == exitOK {
		t.Fatal("missing file succeeded without -create")
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config-tool", "set", "-file", newCfg, "-key", "database", "-value", db, "-create", "-apply"}, &out, &errOut); code != exitOK {
		t.Fatalf("-create -apply code = %d, want 0; err=%s", code, errOut.String())
	}

	// 7. Reject symlinks (target file and parent directory) on Unix.
	if runtime.GOOS != "windows" {
		symFile := filepath.Join(dir, "sym.json")
		if err := os.Symlink(cfgPath, symFile); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		if code := run([]string{"config-tool", "set", "-file", symFile, "-key", "log-level", "-value", "error", "-apply"}, &out, &errOut); code == exitOK {
			t.Fatal("symlink target file was accepted")
		}

		realSub := filepath.Join(dir, "real-sub")
		if err := os.MkdirAll(realSub, 0o700); err != nil {
			t.Fatal(err)
		}
		symParent := filepath.Join(dir, "sym-parent")
		if err := os.Symlink(realSub, symParent); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		if code := run([]string{"config-tool", "set", "-file", filepath.Join(symParent, "c.json"), "-key", "database", "-value", db, "-create", "-apply"}, &out, &errOut); code == exitOK {
			t.Fatal("symlink parent directory was accepted")
		}
	}
}
