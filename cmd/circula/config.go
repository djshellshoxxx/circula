package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/pwlist"
	"github.com/djshellshoxxx/circula/internal/service"
)

// envPrefix is prepended to every upper-cased setting key to form its
// environment variable name (for example listen -> CIRCULA_LISTEN).
const envPrefix = "CIRCULA_"

// configFileEnv names the environment variable that selects a configuration file.
const configFileEnv = envPrefix + "CONFIG"

// settingDef is one documented setting. The same key is used as the flag name
// (-key), the configuration file key, and the environment variable suffix.
type settingDef struct {
	key      string
	def      string // "" means no default (the setting must be supplied)
	required bool
	help     string
}

// settingDefs is the authoritative setting list; docs/ops/configuration.md
// mirrors it and config_test.go checks that every entry has a sample value.
var settingDefs = []settingDef{
	{key: "listen", def: "127.0.0.1:8080", help: "host:port to listen on; loopback by default"},
	{key: "public-base-url", required: true, help: "absolute http(s) URL users reach, used in links"},
	{key: "database", required: true, help: "path to the SQLite database file"},
	{key: "backup-dir", help: "directory for scheduled and pre-migration backups (default: <database dir>/backups)"},
	{key: "backup-interval", def: "24h", help: "time between scheduled backups; 0 disables them"},
	{key: "backup-retain-daily", def: "30", help: "newest backups kept"},
	{key: "backup-retain-monthly", def: "12", help: "months for which the newest backup of each month is also kept; 0 disables"},
	{key: "migrate-mode", def: "explicit", help: "explicit: refuse to serve an existing database with pending migrations (a new database is created at the current schema); auto: back up and migrate at start-up"},
	{key: "session-idle", def: "720h", help: "idle session timeout (DEC-005)"},
	{key: "session-max", def: "2160h", help: "absolute session lifetime (DEC-005)"},
	{key: "session-idle-admin", help: "idle session timeout for a person who is an administrator in any network (SEC-003); default: session-idle; not longer than it (DEC-005 recommends 1h, not applied)"},
	{key: "session-max-admin", help: "absolute session lifetime for administrators (SEC-003); default: session-max; not longer than it (DEC-005 recommends 12h, not applied)"},
	{key: "session-idle-reviewer", help: "idle session timeout for a person who is a dispute reviewer in any network (SEC-003); default: session-idle; not longer than it (DEC-005 recommends 1h, not applied)"},
	{key: "session-max-reviewer", help: "absolute session lifetime for dispute reviewers (SEC-003); default: session-max; not longer than it (DEC-005 recommends 12h, not applied)"},
	{key: "auth-throttle-attempts", def: strconv.Itoa(service.DefaultAuthThrottleAttempts), help: "database authentication attempt budget per login/address or sensitive account operation; 4 to 5 (SEC-006)"},
	{key: "auth-throttle-global-attempts", def: strconv.Itoa(service.DefaultAuthThrottleGlobalAttempts), help: "database login/recovery attempt budget across client addresses; auth-throttle-attempts to 100 (SEC-006)"},
	{key: "auth-throttle-lock", def: "15m", help: "database authentication lock duration; whole seconds from 15m to 24h; cannot disable throttling (SEC-006)"},
	{key: "rate-signin-address", def: "20/1m", help: "web: failed sign-in, recovery and second-factor attempts per client address, as count/window (SEC-006)"},
	{key: "rate-signin-account", def: "5/1m", help: "web: failed sign-ins and recoveries per client address and login, as count/window (SEC-006)"},
	{key: "rate-password-check", def: "5/10m", help: "web: wrong current passwords and second-factor codes entered by a signed-in person (password change, recovery codes, two-step settings), as count/window (SEC-006)"},
	{key: "rate-register", def: "10/1m", help: "web: account creations per client address, as count/window (SEC-006)"},
	{key: "rate-setup", def: "10/10m", help: "web: wrong setup secrets per client address, as count/window (SEC-006)"},
	{key: "rate-join", def: "10/10m", help: "web: join requests on a network's join page, per person and per client address, as count/window (SEC-006, FR-012); invitation acceptance is limited by network-join-limit and the API limits"},
	{key: "api-rate-principal", def: "600", help: "API: requests per minute per signed-in person or token (API-038, SEC-006)"},
	{key: "api-rate-address", def: "1200", help: "API: requests per minute per client address (API-038, SEC-006)"},
	{key: "network-join-limit", def: "off", help: "new memberships (invitation redemptions and join requests) per network, as count/window such as 50/24h; off disables (SEC-006)"},
	{key: "signup-grant-cap", def: strconv.FormatInt(domain.MaxPolicyAmount, 10), help: "largest sign-up grant a network may set, in minor units of its credit; 0 turns grants off (SEC-032); default: the general policy bound"},
	{key: "shutdown-grace", def: "10s", help: "time to let in-flight requests finish on shutdown (ARC-016)"},
	{key: "idempotency-ttl", def: "168h", help: "retention of idempotency records"},
	{key: "require-mfa-admins", def: "false", help: "network administrators must enrol a second factor before any administrator-only action (SEC-007, DEC-007)"},
	{key: "min-password-length", def: "12", help: "minimum password length (SEC-002); not below 12"},
	{key: "password-denylist-file", help: "offline breached-password list (SEC-002, DEC-006): SHA-1 digests sorted ascending, one per line, optionally followed by :count (the Have I Been Pwned Pwned Passwords SHA-1 file works unchanged); a new password whose digest is listed is refused"},
	{key: "max-body-bytes", def: "1048576", help: "maximum request body size in bytes"},
	{key: "request-timeout", def: "30s", help: "per-request deadline for API and UI routes"},
	{key: "db-synchronous", def: "normal", help: "SQLite durability in WAL mode: normal (default; the newest commits can be lost on power loss) or full (every commit is synced; about 2-3x slower writes) (SA2-20)"},
	{key: "log-level", def: "info", help: "debug, info, warn or error"},
	{key: "log-format", def: "json", help: "json or text"},
	{key: "log-retention", def: "2160h", help: "how long stored log files are kept by `circula prune-logs` (SEC-021, DEC-019)"},
	{key: "cookie-secure", def: "true", help: "mark session cookies Secure and use the __Host- cookie name; keep true behind a TLS proxy (SEC-022)"},
	{key: "maintenance", def: "false", help: "start in maintenance mode: web and API answer 503 with Retry-After, /healthz stays up (OPS-024); toggle live with `circula maintenance on|off`"},
	{key: "metrics-allow", def: "127.0.0.1/32,::1/128", help: "comma-separated CIDRs allowed to read /metrics; none to deny all"},
	{key: "trusted-proxies", def: "none", help: "comma-separated CIDRs of reverse proxies whose X-Forwarded-For and X-Forwarded-Proto are believed; none ignores those headers"},
	{key: "allow-insecure-http", def: "false", help: "permit a plain-http public-base-url on a non-loopback address (SEC-022); never for production"},
	{key: "setup-secret-file", help: "file holding the one-time setup secret needed to create a network (FR-002); or env " + envPrefix + "SETUP_SECRET"},
	{key: "metrics-token-file", help: "file holding a bearer token required for /metrics (SA-15); or env " + envPrefix + "METRICS_TOKEN"},
	{key: "mfa-secret-file", help: "file holding the key that seals two-step sign-in secrets at rest (SEC-007); or env " + envPrefix + "MFA_SECRET"},
	{key: "backup-encryption-key-file", help: "file holding the key that encrypts backups at rest (OPS-019, SEC-028): the output of `circula keygen` (" + backupRawKeyPrefix + "...) or a passphrase of 16+ characters; must not be inside backup-dir; or env " + envPrefix + "BACKUP_ENCRYPTION_KEY"},
	{key: "backup-require-encryption", def: "auto", help: "auto (default): require encryption whenever backup-encryption-key is configured (SA2-11), and allow plaintext backups with a warning when no key is configured (open owner choice for SEC-028); true requires encryption and refuses to run without backup-encryption-key; false opts out"},
	{key: "state-dir", help: "directory for runtime state such as the web signing key (default: the database directory)"},
	{key: "export-spool-dir", help: "directory API export archives are written to and kept in until they expire, at most 64 MiB in all (FR-095, BR-06); must be writable or serve refuses to start (default: <state-dir>/export-spool)"},
	{key: "export-timeout", def: "5m", help: "deadline for generating a streaming export archive; 5s to 1h (FR-095)"},
	{key: "audit-anchor-key-file", help: "file holding the key that HMACs audit anchors (RB-010); keep a copy off the database host; or env " + envPrefix + "AUDIT_ANCHOR_KEY"},
	{key: "audit-anchor-with-backups", def: "true", help: "write <backup>.anchor.json beside each scheduled backup (RB-010); copy these off-host"},
	{key: "tls-cert-file", help: "PEM certificate chain: serve HTTPS directly (RB-013); requires tls-key-file; reloaded on SIGHUP"},
	{key: "tls-key-file", help: "PEM private key for tls-cert-file; must not be readable by group or others"},
	{key: "audit-mirror-file", help: "bounded best-effort JSONL mirror of committed audit metadata (RB-012); point it at a path the service cannot rewrite"},
	{key: "backup-key-file", help: "file holding the key that signs backup manifests and is required to restore them (SA-07); or env " + envPrefix + "BACKUP_KEY"},
}

// secretDefs are secrets that are never accepted as flags or as keys of the
// configuration file: the environment variable CIRCULA_<NAME>, or the file
// named by the matching <name>-file setting, supplies them.
var secretDefs = []struct{ name, fileKey string }{
	{"setup-secret", "setup-secret-file"},
	{"metrics-token", "metrics-token-file"},
	{"backup-key", "backup-key-file"},
	{"mfa-secret", "mfa-secret-file"},
	{"backup-encryption-key", "backup-encryption-key-file"},
	{"audit-anchor-key", "audit-anchor-key-file"},
}

// minSecretLen is the shortest accepted secret.
const minSecretLen = 16

// Config is the typed, validated configuration.
type Config struct {
	Listen              string
	PublicBaseURL       string
	Database            string
	BackupDir           string
	BackupInterval      time.Duration
	BackupRetainDaily   int
	BackupRetainMonthly int
	MigrateMode         string
	SessionIdle         time.Duration
	SessionMax          time.Duration
	ShutdownGrace       time.Duration
	LogRetention        time.Duration
	IdempotencyTTL      time.Duration
	MinPasswordLength   int
	RequireMFAAdmins    bool
	MaxBodyBytes        int64
	RequestTimeout      time.Duration
	Synchronous         string // syncNormal or syncFull
	LogLevel            slog.Level
	LogFormat           string
	CookieSecure        bool
	Maintenance         bool // start in maintenance mode (OPS-024)
	MetricsAllow        []netip.Prefix
	TrustedProxies      []netip.Prefix
	AllowInsecureHTTP   bool
	// Secrets (SEC-027). Empty when not configured.
	SetupSecret  string
	MetricsToken string
	BackupKey    []byte
	MFASecret    []byte
	// BackupEncryptionKey is the secret that encrypts backups at rest
	// (OPS-019), trimmed. BackupEncryptionKeyFile is the file it was read
	// from, or "" when it came from the environment.
	BackupEncryptionKey     []byte
	BackupEncryptionKeyFile string
	AuditAnchorKey          []byte
	AuditAnchorWithBackups  bool
	TLSCertFile             string
	TLSKeyFile              string
	AuditMirrorFile         string
	// BackupRequireEncryption refuses to write a backup without
	// BackupEncryptionKey and to restore a plaintext one. With the default
	// "auto" mode (backupRequireAuto), it is turned on automatically whenever
	// BackupEncryptionKey is configured (SA2-11) while allowing plaintext
	// backups with a warning when no key is configured (open owner choice).
	BackupRequireEncryption bool
	backupRequireAuto       bool
	// StateDir holds runtime state such as the web signing key (SEC-027).
	StateDir string
	// ExportSpoolDir holds API export archives until they expire (BR-06).
	ExportSpoolDir string
	// ExportTimeout bounds streaming export generation (FR-095).
	ExportTimeout time.Duration
	// Role-specific session lifetimes (SEC-003); equal to SessionIdle /
	// SessionMax unless set shorter.
	SessionIdleAdmin, SessionMaxAdmin       time.Duration
	SessionIdleReviewer, SessionMaxReviewer time.Duration
	// Persistent authentication throttles (SEC-006 / OPS-008).
	AuthThrottleAttempts, AuthThrottleGlobalAttempts int
	AuthThrottleLock                                 time.Duration
	// Rate limits (SEC-006). NetworkJoinLimit.N == 0 means off.
	RateSigninAddress, RateSigninAccount, RatePasswordCheck rateSpec
	RateRegister, RateSetup, RateJoin                       rateSpec
	APIRatePrincipal, APIRateAddress                        int
	NetworkJoinLimit                                        rateSpec
	// SignupGrantCap is the largest sign-up grant in minor units (SEC-032) in
	// service.Config.MaxSignupGrant terms: 0 = the default (the general policy
	// bound), -1 = no grant allowed (signup-grant-cap=0).
	SignupGrantCap int64

	// PasswordDenylistFile is the checked path of the offline breached-password
	// list (SEC-002), or "" when none is configured.
	PasswordDenylistFile string

	// Notice e-mail (OPS-029). MailPassword is read from mail-password-file.
	MailEnabled                          bool
	MailHost, MailTLS                    string
	MailUsername, MailPassword, MailFrom string
	MailPort                             int
	MailInterval                         time.Duration
}

// resolved is one effective setting value and where it came from.
type resolved struct {
	value  string
	source string // default, file, env or flag
}

// settingsFlags holds the flag bindings shared by every subcommand.
type settingsFlags struct {
	fs         *flag.FlagSet
	configPath string
	values     map[string]*string
}

// bindSettingFlags registers --config and one flag per setting on fs.
func bindSettingFlags(fs *flag.FlagSet) *settingsFlags {
	sf := &settingsFlags{fs: fs, values: map[string]*string{}}
	fs.StringVar(&sf.configPath, "config", "", "path to a JSON configuration file (env "+configFileEnv+")")
	for _, d := range settingDefs {
		sf.values[d.key] = fs.String(d.key, "", d.help+" (env "+envName(d.key)+")")
	}
	return sf
}

// envName returns the environment variable for a setting key.
func envName(key string) string {
	return envPrefix + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))
}

// lookupEnv is injectable for tests.
type lookupEnv func(string) (string, bool)

// Resolve applies precedence flags > environment > configuration file >
// defaults and validates the result. It reports every invalid setting, not
// just the first. Empty environment and file values count as unset.
func (sf *settingsFlags) Resolve(env lookupEnv, forServe bool) (*Config, map[string]resolved, error) {
	explicit := map[string]bool{}
	sf.fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })

	vals := map[string]resolved{}
	for _, d := range settingDefs {
		if d.def != "" {
			vals[d.key] = resolved{value: d.def, source: "default"}
		}
	}

	path := ""
	if explicit["config"] && sf.configPath != "" {
		path = sf.configPath
	} else if v, ok := env(configFileEnv); ok && v != "" {
		path = v
	}
	if path != "" {
		fileVals, err := readConfigFile(path)
		if err != nil {
			return nil, nil, err
		}
		for k, v := range fileVals {
			vals[k] = resolved{value: v, source: "file"}
		}
	}

	for _, d := range settingDefs {
		if v, ok := env(envName(d.key)); ok && v != "" {
			vals[d.key] = resolved{value: v, source: "env"}
		}
	}
	for _, d := range settingDefs {
		if explicit[d.key] {
			vals[d.key] = resolved{value: *sf.values[d.key], source: "flag"}
		}
	}

	cfg, err := buildConfig(vals, forServe)
	if err != nil {
		return nil, nil, err
	}
	if err := loadSecrets(cfg, vals, env, forServe); err != nil {
		return nil, nil, err
	}
	if _, ok := vals["backup-dir"]; !ok {
		vals["backup-dir"] = resolved{value: cfg.BackupDir, source: "derived"}
	}
	for _, k := range []string{"session-idle-admin", "session-max-admin", "session-idle-reviewer", "session-max-reviewer"} {
		if _, ok := vals[k]; !ok {
			vals[k] = resolved{value: vals[k[:strings.LastIndexByte(k, '-')]].value, source: "derived"}
		}
	}
	return cfg, vals, nil
}

// readConfigFile parses exactly one JSON object whose keys are setting names. Unknown
// keys are rejected so that typos cannot silently fall back to defaults.
func readConfigFile(path string) (map[string]string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G703: operator-supplied config path
	if err != nil {
		return nil, fmt.Errorf("config file %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("config file %s: invalid JSON object: %w", path, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("config file %s: invalid JSON object: expected an object", path)
	}
	// Decode accepts a value prefix. Refuse any unread content so an
	// accidentally concatenated or truncated file cannot select a partial config.
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("config file %s: invalid JSON object: trailing content", path)
	}
	known := map[string]bool{}
	for _, d := range settingDefs {
		known[d.key] = true
	}
	out := map[string]string{}
	var problems []string
	for k, v := range raw {
		if !known[k] {
			problems = append(problems, fmt.Sprintf("unknown setting %q", k))
			continue
		}
		switch t := v.(type) {
		case string:
			out[k] = t
		case json.Number:
			out[k] = t.String()
		case bool:
			out[k] = strconv.FormatBool(t)
		default:
			problems = append(problems, fmt.Sprintf("setting %q must be a string, number or boolean", k))
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("config file %s: %s", path, strings.Join(problems, "; "))
	}
	return out, nil
}

// buildConfig parses effective string values into a Config. The database
// path is required for every command; public-base-url only when forServe is set.
func buildConfig(vals map[string]resolved, forServe bool) (*Config, error) {
	var errs []error
	get := func(key string) string { return vals[key].value }
	fail := func(key, format string, a ...any) {
		errs = append(errs, &settingError{key: key, msg: fmt.Sprintf(format, a...)})
	}
	for _, d := range settingDefs {
		if !d.required || (d.key == "public-base-url" && !forServe) {
			continue
		}
		if _, ok := vals[d.key]; !ok {
			fail(d.key, "required; set flag -%s, env %s or file key %q", d.key, envName(d.key), d.key)
		}
	}
	cfg := &Config{}

	cfg.Listen = get("listen")
	if _, port, err := net.SplitHostPort(cfg.Listen); err != nil {
		fail("listen", "must be host:port")
	} else if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		fail("listen", "port must be 1 to 65535")
	}

	if raw, ok := vals["public-base-url"]; ok {
		u, err := url.Parse(raw.value)
		switch {
		case err != nil, u.Host == "":
			fail("public-base-url", "must be an absolute URL")
		case u.Scheme != "http" && u.Scheme != "https":
			fail("public-base-url", "scheme must be http or https")
		default:
			// The scheme is case-insensitive, but start-up and the HTTP edge
			// match "https://" literally (native TLS, HSTS, proxy warning), so
			// HTTPS://host would silently lose all three. Keep the rest as given.
			cfg.PublicBaseURL = strings.TrimRight(u.Scheme+raw.value[len(u.Scheme):], "/")
		}
	}

	if raw, ok := vals["database"]; ok {
		p := filepath.Clean(raw.value)
		if strings.ContainsAny(p, "?#%") { // A3-05: the path is embedded in a SQLite file: URI
			fail("database", "path must not contain ?, # or %%")
		}
		if fi, err := os.Stat(filepath.Dir(p)); err != nil || !fi.IsDir() {
			fail("database", "directory %s does not exist", filepath.Dir(p))
		}
		cfg.Database = p
	}

	if raw, ok := vals["backup-dir"]; ok && raw.value != "" {
		cfg.BackupDir = filepath.Clean(raw.value)
	} else if cfg.Database != "" {
		cfg.BackupDir = filepath.Join(filepath.Dir(cfg.Database), "backups")
	}

	cfg.BackupInterval = parseDuration(get("backup-interval"), "backup-interval", fail, 0, 366*24*time.Hour)
	cfg.BackupRetainDaily = parseInt(get("backup-retain-daily"), "backup-retain-daily", fail, 1, 10000)
	cfg.BackupRetainMonthly = parseInt(get("backup-retain-monthly"), "backup-retain-monthly", fail, 0, 1200)

	cfg.MigrateMode = get("migrate-mode")
	if cfg.MigrateMode != "explicit" && cfg.MigrateMode != "auto" {
		fail("migrate-mode", "must be explicit or auto")
	}

	cfg.SessionIdle = parseDuration(get("session-idle"), "session-idle", fail, time.Minute, 366*24*time.Hour)
	cfg.SessionMax = parseDuration(get("session-max"), "session-max", fail, time.Minute, 366*24*time.Hour)
	cfg.ShutdownGrace = parseDuration(get("shutdown-grace"), "shutdown-grace", fail, time.Second, 10*time.Minute)
	if cfg.SessionMax < cfg.SessionIdle {
		fail("session-max", "must not be shorter than session-idle")
	}
	roleLife := func(key, memberKey string, member time.Duration) time.Duration {
		raw, ok := vals[key]
		if !ok || raw.value == "" {
			return member
		}
		d := parseDuration(raw.value, key, fail, time.Minute, 366*24*time.Hour)
		if d > member {
			fail(key, "must not be longer than %s (%s)", memberKey, vals[memberKey].value)
		}
		return d
	}
	cfg.SessionIdleAdmin = roleLife("session-idle-admin", "session-idle", cfg.SessionIdle)
	cfg.SessionMaxAdmin = roleLife("session-max-admin", "session-max", cfg.SessionMax)
	cfg.SessionIdleReviewer = roleLife("session-idle-reviewer", "session-idle", cfg.SessionIdle)
	cfg.SessionMaxReviewer = roleLife("session-max-reviewer", "session-max", cfg.SessionMax)
	cfg.AuthThrottleAttempts = parseInt(get("auth-throttle-attempts"), "auth-throttle-attempts", fail,
		service.MinAuthThrottleAttempts, service.DefaultAuthThrottleAttempts)
	cfg.AuthThrottleGlobalAttempts = parseInt(get("auth-throttle-global-attempts"), "auth-throttle-global-attempts", fail,
		cfg.AuthThrottleAttempts, service.DefaultAuthThrottleGlobalAttempts)
	cfg.AuthThrottleLock = parseDuration(get("auth-throttle-lock"), "auth-throttle-lock", fail,
		service.DefaultAuthThrottleLock, service.MaxAuthThrottleLock)
	if cfg.AuthThrottleLock%time.Second != 0 {
		fail("auth-throttle-lock", "must be a whole number of seconds")
	}
	cfg.RateSigninAddress = parseRate(get("rate-signin-address"), "rate-signin-address", fail, false)
	cfg.RateSigninAccount = parseRate(get("rate-signin-account"), "rate-signin-account", fail, false)
	cfg.RatePasswordCheck = parseRate(get("rate-password-check"), "rate-password-check", fail, false)
	cfg.RateRegister = parseRate(get("rate-register"), "rate-register", fail, false)
	cfg.RateSetup = parseRate(get("rate-setup"), "rate-setup", fail, false)
	cfg.RateJoin = parseRate(get("rate-join"), "rate-join", fail, false)
	cfg.APIRatePrincipal = parseInt(get("api-rate-principal"), "api-rate-principal", fail, 1, maxRateCount)
	cfg.APIRateAddress = parseInt(get("api-rate-address"), "api-rate-address", fail, 1, maxRateCount)
	cfg.NetworkJoinLimit = parseRate(get("network-join-limit"), "network-join-limit", fail, true)
	if n, err := strconv.ParseInt(get("signup-grant-cap"), 10, 64); err != nil || n < 0 || n > domain.MaxPolicyAmount {
		fail("signup-grant-cap", "must be a whole number of minor units from 0 to %d", domain.MaxPolicyAmount)
	} else if n == 0 {
		cfg.SignupGrantCap = -1 // service.Config.MaxSignupGrant: negative forbids every grant, zero means the default
	} else {
		cfg.SignupGrantCap = n
	}
	cfg.IdempotencyTTL = parseDuration(get("idempotency-ttl"), "idempotency-ttl", fail, time.Hour, 90*24*time.Hour)
	cfg.MinPasswordLength = parseInt(get("min-password-length"), "min-password-length", fail, 12, 1024)
	if p := get("password-denylist-file"); p != "" {
		// Checked here so -check-config and every command refuse a wrong file before using it.
		if l, err := pwlist.Open(p); err != nil {
			fail("password-denylist-file", "%v", err)
		} else {
			_ = l.Close()
			cfg.PasswordDenylistFile = p
		}
	}
	cfg.MaxBodyBytes = int64(parseInt(get("max-body-bytes"), "max-body-bytes", fail, 1024, 1<<30))
	cfg.RequestTimeout = parseDuration(get("request-timeout"), "request-timeout", fail, time.Second, 10*time.Minute)
	switch strings.ToLower(get("db-synchronous")) {
	case "normal":
		cfg.Synchronous = syncNormal
	case "full":
		cfg.Synchronous = syncFull
	default:
		fail("db-synchronous", "must be normal or full")
	}

	switch strings.ToLower(get("log-level")) {
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "info":
		cfg.LogLevel = slog.LevelInfo
	case "warn":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		fail("log-level", "must be debug, info, warn or error")
	}
	cfg.LogRetention = parseDuration(get("log-retention"), "log-retention", fail, 24*time.Hour, 3660*24*time.Hour)
	cfg.LogFormat = get("log-format")
	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		fail("log-format", "must be json or text")
	}

	if b, err := strconv.ParseBool(get("require-mfa-admins")); err != nil {
		fail("require-mfa-admins", "must be true or false")
	} else {
		cfg.RequireMFAAdmins = b
	}

	if b, err := strconv.ParseBool(get("cookie-secure")); err != nil {
		fail("cookie-secure", "must be true or false")
	} else {
		cfg.CookieSecure = b
	}

	if b, err := strconv.ParseBool(get("maintenance")); err != nil {
		fail("maintenance", "must be true or false")
	} else {
		cfg.Maintenance = b
	}

	cfg.MetricsAllow = parsePrefixes(get("metrics-allow"), fail, "metrics-allow")
	cfg.TrustedProxies = parsePrefixes(get("trusted-proxies"), fail, "trusted-proxies")
	if b, err := strconv.ParseBool(get("allow-insecure-http")); err != nil {
		fail("allow-insecure-http", "must be true or false")
	} else {
		cfg.AllowInsecureHTTP = b
	}
	if forServe && cfg.PublicBaseURL != "" {
		if msg := checkTransport(cfg); msg != "" {
			fail("public-base-url", "%s", msg)
		}
	}

	if b, err := strconv.ParseBool(get("audit-anchor-with-backups")); err != nil {
		fail("audit-anchor-with-backups", "must be true or false")
	} else {
		cfg.AuditAnchorWithBackups = b
	}
	cfg.TLSCertFile = get("tls-cert-file")
	cfg.TLSKeyFile = get("tls-key-file")
	cfg.AuditMirrorFile = get("audit-mirror-file")
	parseMailSettings(cfg, get, fail) // OPS-029

	// SA2-11: "auto" (default) requires encryption whenever an encryption key
	// is configured, while preserving plaintext backups without a configured
	// key until the owner decides SEC-028. Explicit "true" refuses without a
	// key; explicit "false" opts out.
	if v := strings.ToLower(strings.TrimSpace(get("backup-require-encryption"))); v == "auto" || v == "" {
		cfg.backupRequireAuto = true
	} else if b, err := strconv.ParseBool(v); err != nil {
		fail("backup-require-encryption", "must be auto, true or false")
	} else {
		cfg.BackupRequireEncryption = b
	}
	if raw, ok := vals["state-dir"]; ok && raw.value != "" {
		cfg.StateDir = filepath.Clean(raw.value)
	} else if cfg.Database != "" {
		cfg.StateDir = filepath.Dir(cfg.Database)
	}
	if raw, ok := vals["export-spool-dir"]; ok && raw.value != "" {
		cfg.ExportSpoolDir = filepath.Clean(raw.value)
	} else if cfg.StateDir != "" {
		cfg.ExportSpoolDir = filepath.Join(cfg.StateDir, "export-spool")
	}
	cfg.ExportTimeout = parseDuration(get("export-timeout"), "export-timeout", fail, 5*time.Second, time.Hour)

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfg, nil
}

// settingError names the setting that failed validation.
type settingError struct {
	key string
	msg string
}

func (e *settingError) Error() string { return fmt.Sprintf("setting %s: %s", e.key, e.msg) }

func parseDuration(s, key string, fail func(string, string, ...any), min, max time.Duration) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		fail(key, "must be a duration such as 30s or 24h")
		return 0
	}
	if d == 0 && min == 0 {
		return 0
	}
	if d < min || d > max {
		fail(key, "must be between %s and %s", min, max)
	}
	return d
}

func parseInt(s, key string, fail func(string, string, ...any), min, max int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		fail(key, "must be an integer")
		return 0
	}
	if n < min || n > max {
		fail(key, "must be between %d and %d", min, max)
	}
	return n
}

// rateSpec is a fixed-window rate limit: N events per Window. The zero value
// means off (only network-join-limit may be off).
type rateSpec struct {
	N      int
	Window time.Duration
}

// Technical sanity bounds of a rate setting. They only reject values that
// cannot work (a zero count, a window below the limiters' one-second
// resolution); they are not the SEC-006 policy bounds, which the
// specification leaves open.
const (
	maxRateCount  = 1_000_000
	maxRateWindow = 31 * 24 * time.Hour
)

// parseRate reads "count/window", for example 5/1m. With allowOff, "off" or
// "0" yields the zero rateSpec.
func parseRate(s, key string, fail func(string, string, ...any), allowOff bool) rateSpec {
	s = strings.TrimSpace(s)
	if allowOff && (s == "off" || s == "0") {
		return rateSpec{}
	}
	n, w, ok := strings.Cut(s, "/")
	count, err := strconv.Atoi(strings.TrimSpace(n))
	if !ok || err != nil {
		if allowOff {
			fail(key, "must be off or count/window such as 50/24h")
		} else {
			fail(key, "must be count/window such as 5/1m")
		}
		return rateSpec{}
	}
	window, err := time.ParseDuration(strings.TrimSpace(w))
	if err != nil {
		fail(key, "window must be a duration such as 1m or 24h")
		return rateSpec{}
	}
	if count < 1 || count > maxRateCount {
		fail(key, "count must be between 1 and %d", maxRateCount)
	}
	if window < time.Second || window > maxRateWindow || window%time.Second != 0 {
		fail(key, "window must be whole seconds between 1s and %s", maxRateWindow)
	}
	return rateSpec{N: count, Window: window}
}

// parsePrefixes accepts CIDRs or single addresses, comma separated. "none"
// or an empty list denies everything.
func parsePrefixes(s string, fail func(string, string, ...any), key string) []netip.Prefix {
	if s == "none" {
		return nil
	}
	var out []netip.Prefix
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if a, err := netip.ParseAddr(part); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		fail(key, "%q is not an address or CIDR", part)
		return nil
	}
	return out
}

// checkTransport enforces SEC-022: a plain-http public URL on anything but
// loopback is refused unless allow-insecure-http is set explicitly. It is also
// refused when the process listens on a non-loopback address, since then the
// plain-http port is reachable by others.
func checkTransport(cfg *Config) string {
	u, err := url.Parse(cfg.PublicBaseURL)
	if err != nil || u.Scheme != "http" || cfg.AllowInsecureHTTP || cfg.TLSCertFile != "" {
		return ""
	}
	if !isLoopback(u.Host) && !isLoopbackHost(u.Hostname()) {
		return "http:// is refused for " + u.Host + ": use https:// behind a TLS-terminating proxy (or set tls-cert-file and tls-key-file), or set allow-insecure-http=true knowing that passwords and sessions then cross the network unencrypted (SEC-022)"
	}
	if !isLoopback(cfg.Listen) {
		return "http:// with listen address " + cfg.Listen + " exposes passwords and sessions on the network: use https:// behind a TLS-terminating proxy, set tls-cert-file and tls-key-file, listen on loopback, or set allow-insecure-http=true (SEC-022)"
	}
	return ""
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// loadSecrets reads the secrets from the environment or their files. A secret
// that is both in the environment and in a file is ambiguous and refused.
// forServe also requires the backup encryption key unless the operator opted
// out (SEC-028); other commands check that where they write a backup.
func loadSecrets(cfg *Config, vals map[string]resolved, env lookupEnv, forServe bool) error {
	var errs []error
	for _, d := range secretDefs {
		envVal, _ := env(envName(d.name))
		file := vals[d.fileKey].value
		if envVal != "" && file != "" {
			errs = append(errs, &settingError{key: d.fileKey, msg: "set together with " + envName(d.name) + "; configure the secret in one place"})
			continue
		}
		val := envVal
		if file != "" {
			v, err := readSecretFile(file)
			if err != nil {
				errs = append(errs, &settingError{key: d.fileKey, msg: err.Error()})
				continue
			}
			val = v
		}
		if val == "" {
			continue
		}
		// SEC-028 L2: surrounding whitespace adds no strength.
		if len(strings.TrimSpace(val)) < minSecretLen {
			errs = append(errs, &settingError{key: d.name, msg: fmt.Sprintf("must be at least %d characters, not counting surrounding whitespace", minSecretLen)})
			continue
		}
		switch d.name {
		case "setup-secret":
			cfg.SetupSecret = val
		case "metrics-token":
			cfg.MetricsToken = val
		case "backup-key":
			cfg.BackupKey = []byte(val)
		case "mfa-secret":
			cfg.MFASecret = []byte(val)
		case "backup-encryption-key":
			// Stored as the key derivation sees it. A value with the raw-key
			// prefix must be a key from `circula keygen`; it is refused, not
			// silently used as a passphrase.
			val = strings.TrimSpace(val)
			if _, _, err := parseBackupSecret([]byte(val)); err != nil {
				errs = append(errs, &settingError{key: d.name, msg: strings.TrimPrefix(err.Error(), "backup-encryption-key ")})
				continue
			}
			cfg.BackupEncryptionKey = []byte(val)
			cfg.BackupEncryptionKeyFile = file
		case "audit-anchor-key":
			cfg.AuditAnchorKey = []byte(val)
		}
	}
	if err := loadMailPassword(cfg, vals); err != nil { // OPS-029
		errs = append(errs, err)
	}
	// SEC-028 L3: the same key in another encoding, or with spaces, is the same key.
	if len(cfg.BackupEncryptionKey) > 0 && len(cfg.BackupKey) > 0 &&
		canonicalBackupSecret(cfg.BackupEncryptionKey) == canonicalBackupSecret(cfg.BackupKey) {
		errs = append(errs, &settingError{key: "backup-encryption-key", msg: "must differ from backup-key; use separate keys"})
	}
	// SEC-028: the key is not stored alongside the backups it protects.
	if cfg.BackupEncryptionKeyFile != "" {
		if inside, err := keyFileInside(cfg.BackupEncryptionKeyFile, cfg.BackupDir); err != nil {
			errs = append(errs, &settingError{key: "backup-encryption-key-file", msg: err.Error()})
		} else if inside {
			errs = append(errs, &settingError{key: "backup-encryption-key-file", msg: "is inside backup-dir " + cfg.BackupDir +
				"; keep the key apart from the backups it protects, for example in /etc/circula (SEC-028)"})
		}
	}
	if cfg.backupRequireAuto && len(cfg.BackupEncryptionKey) > 0 {
		cfg.BackupRequireEncryption = true
	}
	if forServe {
		if err := requireBackupEncryption(cfg); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// requireBackupEncryption refuses a backup writer that has no encryption key
// while encryption is required (SEC-028). The message names the setting, the
// remediation and the explicit opt-out, and holds no secret.
func requireBackupEncryption(cfg *Config) error {
	if !cfg.BackupRequireEncryption || len(cfg.BackupEncryptionKey) > 0 {
		return nil
	}
	return &settingError{key: "backup-require-encryption", msg: "is true, but no backup-encryption-key is configured, " +
		"so backups would hold password hashes and member data in the clear (SEC-028). Generate a key with " +
		"`umask 077; circula keygen > /etc/circula/backup-encryption-key`, set backup-encryption-key-file (env " +
		envName("backup-encryption-key-file") + ") to that file and keep a copy apart from the backups; " +
		"or opt out explicitly with backup-require-encryption=false (env " + envName("backup-require-encryption") + "=false)"}
}

// legacyBackupKeyWarning returns an operator hint when the configured key
// looks like one printed by an older `circula keygen` (no prefix). Such a key
// still opens the backups it wrote; new backups use it as a passphrase.
func legacyBackupKeyWarning(cfg *Config) string {
	if !looksLikeLegacyRawKey(cfg.BackupEncryptionKey) {
		return ""
	}
	return "backup-encryption-key looks like a key from an older `circula keygen` (no " + backupRawKeyPrefix +
		" prefix): it still opens the backups it wrote, and new backups use it as a passphrase (Argon2id). " +
		"Run `circula keygen` for a new key when convenient, and keep the old value for as long as its backups are kept (SEC-028)"
}

// keyFileInside reports whether keyFile lies inside dir, at any depth. Each
// real ancestor directory of the key file (symlinks resolved) is compared
// with dir by file identity, so symlinks, "..", bind mounts and
// case-insensitive names do not hide the relation. A dir that does not exist
// contains nothing.
func keyFileInside(keyFile, dir string) (bool, error) {
	if dir == "" {
		return false, nil
	}
	want, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	real, err := filepath.EvalSymlinks(keyFile)
	if err == nil {
		real, err = filepath.Abs(real)
	}
	if err != nil {
		return false, err
	}
	for p := filepath.Dir(real); ; p = filepath.Dir(p) {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, want) {
			return true, nil
		}
		if filepath.Dir(p) == p {
			return false, nil
		}
	}
}

// readSecretFile returns the trimmed content of a secret file. On Unix the
// file must not be readable by group or others.
func readSecretFile(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s is readable by group or others (mode %o); chmod 600 it", path, fi.Mode().Perm())
	}
	b, err := os.ReadFile(path) //nolint:gosec // G703: operator-supplied config path
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

// writeEffective prints every setting, its value and its source. Secrets are
// never printed: only whether each one is configured.
func writeEffective(w io.Writer, vals map[string]resolved) {
	for _, d := range settingDefs {
		r, ok := vals[d.key]
		if !ok {
			if d.required {
				fmt.Fprintf(w, "%s = <unset> (required)\n", d.key)
			} else {
				fmt.Fprintf(w, "%s = <unset>\n", d.key)
			}
			continue
		}
		fmt.Fprintf(w, "%s = %s (%s)\n", d.key, r.value, r.source)
	}
}

// writeSecretStatus reports which secrets are configured, without values.
func writeSecretStatus(w io.Writer, cfg *Config) {
	state := func(set bool) string {
		if set {
			return "<set>"
		}
		return "<unset>"
	}
	fmt.Fprintf(w, "setup-secret = %s\n", state(cfg.SetupSecret != ""))
	fmt.Fprintf(w, "metrics-token = %s\n", state(cfg.MetricsToken != ""))
	fmt.Fprintf(w, "backup-key = %s\n", state(len(cfg.BackupKey) > 0))
	fmt.Fprintf(w, "mfa-secret = %s\n", state(len(cfg.MFASecret) > 0))
	fmt.Fprintf(w, "backup-encryption-key = %s\n", state(len(cfg.BackupEncryptionKey) > 0))
	fmt.Fprintf(w, "audit-anchor-key = %s\n", state(len(cfg.AuditAnchorKey) > 0))
	fmt.Fprintf(w, "mail-password = %s\n", state(cfg.MailPassword != ""))
}
