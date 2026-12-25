package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
)

// SA2-20: db-synchronous defaults to normal, accepts full and rejects anything else.
func TestDBSynchronousSetting(t *testing.T) {
	get := func(args ...string) (*Config, error) {
		c, _, err := resolveWith(t, args, baseEnv(t, nil))
		return c, err
	}
	if c, err := get(); err != nil || c.Synchronous != store.SyncNormal {
		t.Fatalf("default: %v %+v", err, c)
	}
	if c, err := get("-db-synchronous", "FULL"); err != nil || c.Synchronous != store.SyncFull {
		t.Fatalf("full: %v %+v", err, c)
	}
	if _, err := get("-db-synchronous", "off"); err == nil {
		t.Error("db-synchronous=off accepted")
	}
}

// sampleValues gives every setting a valid non-default value. TestEverySettingAcceptedByEverySource
// fails when a setting is added without one.
var sampleValues = map[string]string{
	"listen":                "127.0.0.1:9090",
	"public-base-url":       "https://circula.example.test",
	"database":              "", // filled per test: a file in a temp dir
	"backup-dir":            "", // filled per test
	"backup-interval":       "12h",
	"backup-retain-hourly":  "24",
	"backup-retain-daily":   "7",
	"backup-retain-weekly":  "4",
	"backup-retain-monthly": "3",
	"migrate-mode":          "auto",
	"session-idle":          "1h",
	"session-max":           "1000h",
	"session-idle-admin":    "1h",
	"session-max-admin":     "12h",
	"session-idle-reviewer": "90m",
	"session-max-reviewer":  "24h",
	"rate-signin-address":   "40/2m",
	"rate-signin-account":   "3/1m",
	"rate-password-check":   "4/15m",
	"rate-register":         "5/1m",
	"rate-setup":            "5/1h",
	"rate-join":             "20/10m",
	"api-rate-principal":    "300",
	"api-rate-address":      "2400",
	"network-join-limit":    "50/24h",
	"signup-grant-cap":      "100000",
	"shutdown-grace":        "5s",
	"idempotency-ttl":       "48h",
	"min-password-length":   "14",
	"require-mfa-admins":    "true",
	"max-body-bytes":        "2048",
	"request-timeout":       "5s",
	"db-synchronous":        "full",
	"log-level":             "debug",
	"log-format":            "text",
	"log-retention":         "48h",
	"cookie-secure":         "false",
	"maintenance":           "true",
	"metrics-allow":         "10.0.0.0/8",
	"trusted-proxies":       "10.0.0.0/8, 192.168.1.1",
	"allow-insecure-http":   "true",
	"setup-secret-file":     "", // filled per test: a 0600 file
	"metrics-token-file":    "",
	"backup-key-file":       "",
	"mfa-secret-file":       "",
	// Without a key, require-encryption=false needs the synthetic opt-in (SEC-028), which baseEnv supplies.
	"backup-require-encryption":        "f",
	"backup-allow-plaintext-synthetic": "t",
	"backup-encryption-key-file":       "",
	"password-denylist-file":           "", // filled per test: a valid sorted digest list
	"state-dir":                        "", // filled per test
	"export-spool-dir":                 "", // filled per test
	"audit-anchor-key-file":            "",
	"audit-anchor-with-backups":        "false",
	"tls-cert-file":                    "",
	"tls-key-file":                     "",
	"audit-mirror-file":                "",

	"auth-throttle-attempts":        "4",
	"auth-throttle-global-attempts": "20",
	"auth-throttle-lock":            "30m",

	"operator-auth-required": "3",
	"operator-auth-total":    "5",
	// single-operator-mode=true requires operator-auth-required=1 (enforced by Validate).
	"single-operator-mode": "true",
}

// baseEnv returns a lookup that supplies the two required settings and the
// synthetic development opt-in, so a configuration without a backup key loads
// (SEC-028). Tests of the keyless default use productionBaseEnv.
func baseEnv(t *testing.T, extra map[string]string) lookupEnv {
	t.Helper()
	return envWithBase(t, extra, map[string]string{
		envName("backup-require-encryption"):        "false",
		envName("backup-allow-plaintext-synthetic"): "true",
	})
}

// productionBaseEnv supplies only the two required settings: no key and no
// synthetic opt-in, so the default encryption requirement applies.
func productionBaseEnv(t *testing.T, extra map[string]string) lookupEnv {
	t.Helper()
	return envWithBase(t, extra, nil)
}

func envWithBase(t *testing.T, extra, base map[string]string) lookupEnv {
	t.Helper()
	dir := t.TempDir()
	env := map[string]string{
		envName("public-base-url"): "https://circula.example.test",
		envName("database"):        filepath.Join(dir, "circula.db"),
	}
	for k, v := range base {
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func resolveWith(t *testing.T, args []string, env lookupEnv) (*Config, map[string]resolved, error) {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	sf := bindSettingFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return sf.Resolve(env, true)
}

func TestDefaultsAndDerivedBackupDir(t *testing.T) {
	env := baseEnv(t, nil)
	cfg, vals, err := resolveWith(t, nil, env)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if cfg.Listen != "127.0.0.1:8080" {
		t.Errorf("listen default = %q", cfg.Listen)
	}
	if cfg.BackupDir != filepath.Join(filepath.Dir(cfg.Database), "backups") {
		t.Errorf("backup dir = %q", cfg.BackupDir)
	}
	if cfg.MigrateMode != "explicit" || cfg.LogFormat != "json" || cfg.BackupRetainDaily != 30 || cfg.BackupRetainMonthly != 12 {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if vals["listen"].source != "default" {
		t.Errorf("listen source = %q", vals["listen"].source)
	}
}

// TestPrecedence checks flags > env > file > defaults for one setting.
func TestPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "circula.json")
	if err := os.WriteFile(cfgFile, []byte(`{"listen": "127.0.0.1:1111", "request-timeout": "10s",
		"database": "`+filepath.ToSlash(filepath.Join(dir, "a.db"))+`", "public-base-url": "https://x.test"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// File only.
	cfg, vals, err := resolveWith(t, []string{"-config", cfgFile}, baseEnv(t, nil))
	if err != nil {
		t.Fatalf("file only: %v", err)
	}
	_ = cfg
	if vals["listen"].value != "127.0.0.1:1111" || vals["listen"].source != "file" {
		t.Errorf("file value not applied: %+v", vals["listen"])
	}

	// File and env: env wins.
	env := func(k string) (string, bool) {
		switch k {
		case envName("listen"):
			return "127.0.0.1:2222", true
		case envName("backup-require-encryption"):
			return "false", true // keyless synthetic development opt-in (SEC-028)
		case envName("backup-allow-plaintext-synthetic"):
			return "true", true
		}
		return "", false
	}
	_, vals, err = resolveWith(t, []string{"-config", cfgFile}, env)
	if err != nil {
		t.Fatalf("file+env: %v", err)
	}
	if vals["listen"].value != "127.0.0.1:2222" || vals["listen"].source != "env" {
		t.Errorf("env did not override file: %+v", vals["listen"])
	}

	// File, env and flag: flag wins.
	cfg, vals, err = resolveWith(t, []string{"-config", cfgFile, "-listen", "127.0.0.1:3333"}, env)
	if err != nil {
		t.Fatalf("all three: %v", err)
	}
	if cfg.Listen != "127.0.0.1:3333" || vals["listen"].source != "flag" {
		t.Errorf("flag did not override: %+v", vals["listen"])
	}
}

// TestEverySettingAcceptedByEverySource proves each documented setting works
// through the flag, environment and file sources (OPS-006).
func TestEverySettingAcceptedByEverySource(t *testing.T) {
	dir := t.TempDir()
	for _, d := range settingDefs {
		v, ok := sampleValues[d.key]
		if !ok {
			t.Fatalf("sampleValues has no entry for setting %q", d.key)
		}
		if d.key == "database" {
			v = filepath.Join(dir, "x.db")
		}
		if d.key == "state-dir" {
			v = dir
		}
		if d.key == "export-spool-dir" {
			v = filepath.Join(dir, "spool")
		}
		if d.key == "backup-dir" {
			v = filepath.Join(dir, "bk")
		}
		if strings.HasSuffix(d.key, "-file") {
			v = filepath.Join(dir, d.key+".secret")
			content := "0123456789abcdef-secret\n"
			if d.key == "password-denylist-file" {
				content = strings.Repeat("A", 40) + ":1\n"
			}
			if err := os.WriteFile(v, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		base := baseEnv(t, map[string]string{envName(d.key): ""})
		extraFlags := []string{}
		fileExtra := ""
		if d.key == "single-operator-mode" {
			base = baseEnv(t, map[string]string{
				envName(d.key):                    "",
				envName("operator-auth-required"): "1",
				envName("operator-auth-total"):    "1",
			})
			extraFlags = []string{"-operator-auth-required", "1", "-operator-auth-total", "1"}
			fileExtra = `, "operator-auth-required": "1", "operator-auth-total": "1"`
		}
		// Environment source.
		env := func(k string) (string, bool) {
			if k == envName(d.key) {
				return v, true
			}
			return base(k)
		}
		if _, _, err := resolveWith(t, nil, env); err != nil {
			t.Errorf("env %s: %v", d.key, err)
		}
		// Flag source.
		if _, _, err := resolveWith(t, append([]string{"-" + d.key, v}, extraFlags...), base); err != nil {
			t.Errorf("flag %s: %v", d.key, err)
		}
		// File source.
		fp := filepath.Join(dir, "f-"+d.key+".json")
		body := `{"` + d.key + `": "` + strings.ReplaceAll(v, `\`, `/`) + `"` + fileExtra + `}`
		if err := os.WriteFile(fp, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := resolveWith(t, []string{"-config", fp}, base); err != nil {
			t.Errorf("file %s: %v", d.key, err)
		}
	}
}

func TestRequiredSettingsAreNamed(t *testing.T) {
	_, _, err := resolveWith(t, nil, func(string) (string, bool) { return "", false })
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"public-base-url", "database"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
	// Commands other than serve need only the database path.
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	sf := bindSettingFlags(fs)
	if err := fs.Parse(nil); err != nil {
		t.Fatal(err)
	}
	_, _, err = sf.Resolve(baseEnv(t, map[string]string{envName("public-base-url"): ""}), false)
	if err != nil {
		t.Errorf("non-serve command needs public-base-url: %v", err)
	}
}

func TestInvalidValuesNameEachSetting(t *testing.T) {
	env := baseEnv(t, map[string]string{
		envName("request-timeout"):     "forever",
		envName("migrate-mode"):        "sometimes",
		envName("min-password-length"): "8",
		envName("listen"):              "no-port",
	})
	_, _, err := resolveWith(t, nil, env)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"request-timeout", "migrate-mode", "min-password-length", "listen"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %s: %v", want, err)
		}
	}
}

func TestUnknownFileKeyRejected(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "c.json")
	if err := os.WriteFile(fp, []byte(`{"lisen": ":8080"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := resolveWith(t, []string{"-config", fp}, baseEnv(t, nil))
	if err == nil || !strings.Contains(err.Error(), "lisen") {
		t.Fatalf("expected unknown key error naming lisen, got %v", err)
	}
}

func TestEmptyEnvIsUnset(t *testing.T) {
	cfg, vals, err := resolveWith(t, nil, baseEnv(t, map[string]string{envName("listen"): ""}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:8080" || vals["listen"].source != "default" {
		t.Errorf("empty env should be ignored: %+v", vals["listen"])
	}
}

func TestSessionOrderingAndPasswordFloor(t *testing.T) {
	_, _, err := resolveWith(t, nil, baseEnv(t, map[string]string{
		envName("session-idle"): "10h",
		envName("session-max"):  "1h",
	}))
	if err == nil || !strings.Contains(err.Error(), "session-max") {
		t.Errorf("session-max shorter than idle accepted: %v", err)
	}
	_, _, err = resolveWith(t, nil, baseEnv(t, map[string]string{envName("min-password-length"): "11"}))
	if err == nil || !strings.Contains(err.Error(), "min-password-length") {
		t.Errorf("password floor below 12 accepted: %v", err)
	}
}

func TestMetricsAllowParsing(t *testing.T) {
	cfg, _, err := resolveWith(t, nil, baseEnv(t, map[string]string{envName("metrics-allow"): "none"}))
	if err != nil || len(cfg.MetricsAllow) != 0 {
		t.Fatalf("none: %v %v", cfg.MetricsAllow, err)
	}
	cfg, _, err = resolveWith(t, nil, baseEnv(t, map[string]string{envName("metrics-allow"): "10.1.2.3, 192.168.0.0/16"}))
	if err != nil || len(cfg.MetricsAllow) != 2 {
		t.Fatalf("list: %v %v", cfg.MetricsAllow, err)
	}
	if _, _, err = resolveWith(t, nil, baseEnv(t, map[string]string{envName("metrics-allow"): "not-an-ip"})); err == nil {
		t.Error("bad CIDR accepted")
	}
}

func TestEffectiveConfigListsEverySettingWithSource(t *testing.T) {
	_, vals, err := resolveWith(t, nil, baseEnv(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	writeEffective(&sb, vals)
	for _, d := range settingDefs {
		if !strings.Contains(sb.String(), d.key+" = ") {
			t.Errorf("effective output lacks %s", d.key)
		}
	}
}

func TestCheckConfigDoesNotCreateDatabase(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "never.db")
	var out, errOut strings.Builder
	code := run([]string{"serve", "-check-config", "-public-base-url", "https://x.test", "-database", db}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(db); err == nil {
		t.Fatal("check-config created the database")
	}
}

func TestBackupRetentionConfigValidation(t *testing.T) {
	cfg, _, err := resolveWith(t, nil, baseEnv(t, nil))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.BackupInterval != 24*time.Hour || cfg.BackupRetainDaily != 30 || cfg.BackupRetainMonthly != 12 {
		t.Fatalf("approved defaults changed: interval=%s daily=%d monthly=%d", cfg.BackupInterval, cfg.BackupRetainDaily, cfg.BackupRetainMonthly)
	}
	if cfg.BackupRetainHourly != 0 || cfg.BackupRetainWeekly != 0 {
		t.Fatalf("hourly/weekly defaults = %d/%d, want 0/0", cfg.BackupRetainHourly, cfg.BackupRetainWeekly)
	}

	// Valid boundary values.
	cfg, _, err = resolveWith(t, []string{"-backup-retain-hourly", "8760", "-backup-retain-weekly", "520"}, baseEnv(t, nil))
	if err != nil || cfg.BackupRetainHourly != 8760 || cfg.BackupRetainWeekly != 520 {
		t.Fatalf("upper bounds: cfg=%+v err=%v", cfg, err)
	}
	cfg, _, err = resolveWith(t, []string{"-backup-retain-hourly", "0", "-backup-retain-weekly", "0"}, baseEnv(t, nil))
	if err != nil || cfg.BackupRetainHourly != 0 || cfg.BackupRetainWeekly != 0 {
		t.Fatalf("lower bounds: cfg=%+v err=%v", cfg, err)
	}

	// Out-of-range values rejected.
	for _, tc := range []struct {
		flag, val string
	}{
		{"-backup-retain-hourly", "-1"},
		{"-backup-retain-hourly", "8761"},
		{"-backup-retain-hourly", "abc"},
		{"-backup-retain-weekly", "-1"},
		{"-backup-retain-weekly", "521"},
		{"-backup-retain-weekly", "abc"},
	} {
		if _, _, err := resolveWith(t, []string{tc.flag, tc.val}, baseEnv(t, nil)); err == nil {
			t.Errorf("%s=%s accepted, want error", tc.flag, tc.val)
		}
	}
}
