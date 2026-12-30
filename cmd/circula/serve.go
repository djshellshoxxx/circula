package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/logx"
	"github.com/djshellshoxxx/circula/internal/pwlist"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/web"
)

var errSchemaMismatch = errors.New("database schema does not match this binary")

const (
	expiryInterval      = 5 * time.Minute
	verifyInterval      = time.Hour
	purgeInterval       = time.Hour
	backupRetryInterval = 15 * time.Minute
	shutdownGracePeriod = 10 * time.Second // ARC-016 default; shutdown-grace overrides
)

// newService builds the service layer with the configured session, password
// and idempotency settings. Callers that configure password-denylist-file
// should use newServiceWithCleanup so the file handle is closed on exit.
func newService(st store.Store, cfg *Config) (*service.Service, error) {
	svc, _, err := newServiceWithCleanup(st, cfg)
	return svc, err
}

// newServiceWithCleanup builds the service layer and returns a cleanup
// function that closes any open password-denylist handle. Closing the handle
// prevents leaked descriptors in long-lived tests and Windows TempDir cleanup.
func newServiceWithCleanup(st store.Store, cfg *Config) (*service.Service, func(), error) {
	return newServiceWithClock(st, cfg, nil)
}

func newServiceWithClock(st store.Store, cfg *Config, clk domain.Clock) (*service.Service, func(), error) {
	var denied func(string) bool
	cleanup := func() {}
	if cfg.PasswordDenylistFile != "" {
		l, err := openPasswordDenylist(cfg.PasswordDenylistFile)
		if err != nil {
			return nil, cleanup, err
		}
		denied = denylistLookup(l)
		cleanup = func() { _ = l.Close() }
	}
	sc := service.Config{
		Clock:          clk,
		PasswordDenied: denied, // SEC-002 offline breached-password list; nil when unset
		SessionIdle:    cfg.SessionIdle,
		SessionMax:     cfg.SessionMax,
		IdempotencyTTL: cfg.IdempotencyTTL,
		MinPasswordLen: cfg.MinPasswordLength,

		AuthThrottleAttempts: cfg.AuthThrottleAttempts, AuthThrottleGlobalAttempts: cfg.AuthThrottleGlobalAttempts,
		AuthThrottleLock: cfg.AuthThrottleLock,

		AdminSessionIdle: cfg.SessionIdleAdmin, AdminSessionMax: cfg.SessionMaxAdmin, // SEC-003
		ReviewerSessionIdle: cfg.SessionIdleReviewer, ReviewerSessionMax: cfg.SessionMaxReviewer,
		MaxSignupGrant:   cfg.SignupGrantCap,                                                     // SEC-032
		NetworkJoinLimit: cfg.NetworkJoinLimit.N, NetworkJoinWindow: cfg.NetworkJoinLimit.Window, // SEC-006

		RequireMFAForAdmins: cfg.RequireMFAAdmins,
		OperatorAuth:        cfg.OperatorAuth,
		OnMemberErased:      api.OnMemberErased, // A3-06
		SecretKey:           cfg.MFASecret,
	}
	applyExportConfig(&sc, cfg) // FR-095
	svc, err := service.New(st, sc)
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	return svc, cleanup, nil
}

// openPasswordDenylist opens and checks the offline breached-password list
// (SEC-002). Callers close the returned handle when done so Windows temporary
// directories and long-lived test runs do not retain open file descriptors.
func openPasswordDenylist(path string) (*pwlist.List, error) {
	l, err := pwlist.Open(path)
	if err != nil {
		return nil, fmt.Errorf("password-denylist-file: %w", err)
	}
	return l, nil
}

// denylistLookup wraps an open breached-password list so lookup errors fail
// closed (refusing the password and logging the error).
func denylistLookup(l *pwlist.List) func(string) bool {
	return func(pw string) bool {
		listed, err := l.Contains(pw)
		if err != nil {
			slog.Error("password-denylist-file lookup failed; refusing the password", "error", err.Error())
			return true
		}
		return listed
	}
}

// signalFailureLog reports an activity signal evaluation that failed and was
// rolled back inside a committed trade (SEC-026). The trade is unaffected; the
// entry carries the network id, the signal kind and the error, never member
// data, and passes through the redacting logger.
func signalFailureLog(logger *slog.Logger) func(netID, kind string, err error) {
	return func(netID, kind string, err error) {
		logger.Warn("activity signal not recorded; the trade was not affected", "network", netID, "kind", kind, "err", err)
	}
}

// newLogger builds the process logger. Every handler is wrapped by logx, so
// all serve output (access log, jobs, adapters) is redacted, control
// characters are escaped and timestamps are UTC (SEC-020, OPS-032).
func newLogger(cfg *Config, w io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(logx.Wrap(slog.NewTextHandler(w, opts)))
	}
	return slog.New(logx.Wrap(slog.NewJSONHandler(w, opts)))
}

// cmdServe runs the HTTP service and its scheduled jobs.
func cmdServe(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("serve", stderr)
	checkOnly := fs.Bool("check-config", false, "validate the configuration, print effective settings and exit (no database access)")
	sf := bindSettingFlags(fs)
	if code, done := parseFlags(fs, args); done {
		return code
	}
	cfg, vals, err := sf.Resolve(os.LookupEnv, true)
	if err == nil {
		err = checkServeFiles(cfg) // before the database is opened (OPS-007)
	}
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return exitUsage
	}
	if *checkOnly {
		writeEffective(stdout, vals)
		writeSecretStatus(stdout, cfg)
		return exitOK
	}
	logger := newLogger(cfg, stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runServe(ctx, cfg, logger); err != nil {
		if errors.Is(err, ErrLocked) {
			fmt.Fprintf(stderr, "circula: cannot start: %v (%s). Only one serve process may use a database file (ARC-011); stop the other process first.\n",
				err, lockPath(cfg.Database))
			return exitFailure
		}
		fmt.Fprintf(stderr, "circula: serve: %v\n", err)
		return exitFailure
	}
	return exitOK
}

// runServe performs the start-up sequence and blocks until ctx is cancelled
// or the listener fails. Order: lock; schema check and pre-migration backup;
// open and migrate; pragma check; startup ledger verification; listen.
func runServe(ctx context.Context, cfg *Config, logger *slog.Logger) error {
	if err := ensurePrivateDir(cfg.BackupDir); err != nil && cfg.BackupInterval > 0 {
		return fmt.Errorf("backup directory %s: %w", cfg.BackupDir, err)
	}
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()

	m := newMetrics(time.Now().UTC())
	m.setBackupSchedule(cfg.BackupInterval)
	state, err := inspectSchema(ctx, cfg.Database)
	if err != nil {
		return err
	}
	if err := state.CheckNotNewer(); err != nil {
		return err
	}
	if backup, err := startupMigrationGate(state, cfg.MigrateMode); err != nil {
		return err
	} else if backup {
		if err := preMigrationBackup(ctx, cfg, logger, m, state); err != nil {
			m.migrationRan("refused")
			return err
		}
	}

	if tightened, err := secureDatabase(cfg.Database); err != nil {
		return err
	} else if tightened {
		logger.Warn("database file was readable by group or others; permissions restricted to the owner", "file", cfg.Database)
	}
	st, err := openStore(ctx, cfg.Database, cfg)
	if err != nil {
		m.migrationRan("failed")
		return err
	}
	defer func() { _ = st.Close() }()
	if cfg.AuditMirrorFile != "" {
		mir, err := openAuditMirror(cfg.AuditMirrorFile, logger)
		if err != nil {
			return fmt.Errorf("audit-mirror-file: %w", err)
		}
		m.auditMirror = mir
		st.SetAuditSink(mir.write)
		defer func() {
			st.SetAuditSink(nil)
			drainCtx, cancel := context.WithTimeout(context.Background(), auditMirrorDrainTime)
			defer cancel()
			if err := mir.close(drainCtx); err != nil {
				state := mir.stats()
				logger.Error("audit mirror shutdown did not finish cleanly; any pending delivery is unconfirmed",
					"error", err, "pending", state.Pending, "written", state.Written, "write_failures", state.Failed,
					"dropped_shutdown", state.Dropped[mirrorDropShutdown], "dropped_full", state.Dropped[mirrorDropFull],
					"dropped_oversize", state.Dropped[mirrorDropOversize])
			}
		}()
	}
	if state.Pending() > 0 {
		m.migrationRan("applied")
		logger.Info("migrations applied", "from", state.Applied, "to", state.Known)
	}
	svc, cleanupSvc, err := newServiceWithCleanup(st, cfg)
	if err != nil {
		return err
	}
	defer cleanupSvc()
	if err := svc.CheckStorage(ctx); err != nil {
		return err
	}
	svc.SetObserver(m)
	svc.SetSignalFailureHandler(signalFailureLog(logger))

	checks, err := verifyAllNetworks(ctx, svc, "startup-verify", "")
	if err != nil {
		return fmt.Errorf("startup ledger verification: %w", err)
	}
	sum := summarise(checks)
	m.ledgerResult(sum.Status == "ok", sum.Failing, time.Now().UTC())
	// A failing network is frozen (read-only) and every other network serves
	// (CMD-07, OPS-033). The operator is told loudly; nothing is refused.
	applyFreeze(svc, checks, logger)

	useTLS, err := tlsEnabled(cfg)
	if err != nil {
		return err
	}
	var certs *certReloader
	if useTLS {
		if certs, err = newCertReloader(cfg.TLSCertFile, cfg.TLSKeyFile); err != nil {
			return err
		}
		defer certs.reloadOnSIGHUP(logger)()
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}
	maint := newMaintenance(cfg)
	if on, _ := maint.state(); on {
		logger.Warn("maintenance mode is on: web and API answer 503 until it is turned off", "file", maintenancePath(cfg.Database))
	}
	ops := &opsServer{cfg: cfg, db: st.DB(), logger: logger, metrics: m, maint: maint,
		frozen: func() int { return len(svc.FrozenNetworks()) }}
	apiH, webH, err := newHandlers(svc, cfg, logger)
	if err != nil {
		return err
	}
	defer api.CloseHandler(apiH)
	srv := &http.Server{
		Handler:           ops.routes(apiH, webH),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    1 << 16,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	if useTLS {
		srv.TLSConfig = certs.tlsConfig()
	}
	logger.Info("circula serving", "version", version, "listen", cfg.Listen,
		"public_base_url", cfg.PublicBaseURL, "schema_version", store.SchemaVersion())
	if useTLS {
		logger.Info("serving TLS directly", "min_version", "1.2", "cert", cfg.TLSCertFile)
	} else if !isLoopback(cfg.Listen) {
		logger.Warn("listening on a non-loopback address without tls-cert-file; put TLS termination and /metrics filtering in front of it")
		if cfg.MetricsToken == "" {
			logger.Warn("no metrics-token configured; /metrics relies on the source address check only (SA-15)")
		}
	}
	if cfg.SetupSecret == "" {
		logger.Warn("no setup-secret configured: any signed-in person can create a network (FR-002); set setup-secret-file or " + envPrefix + "SETUP_SECRET")
	}
	if len(cfg.BackupEncryptionKey) == 0 && cfg.BackupInterval > 0 {
		if _, err := plaintextPurpose(cfg); err != nil {
			logger.Warn("no backup-encryption-key configured: scheduled and pre-migration backups are refused (OPS-019, SEC-028)")
		} else {
			logger.Warn("no backup-encryption-key configured: scheduled backups are written in plaintext for synthetic development and testing only (SEC-028)")
		}
	}
	if msg := proxyWarning(cfg); msg != "" {
		logger.Warn(msg)
	}
	if len(cfg.BackupKey) == 0 && cfg.BackupInterval > 0 {
		logger.Warn("scheduled backups run without a backup-key: manifests are unsigned, so a restore cannot tell a genuine backup from a forged or rolled-back one; set backup-key-file (SA2-11)")
	}
	if !cfg.CookieSecure {
		logger.Warn("cookie-secure is false: session cookies are not marked Secure (SEC-022)")
	}

	jobCtx, cancelJobs := context.WithCancel(context.Background())
	var jobs sync.WaitGroup
	jobs.Add(1)
	go func() {
		defer jobs.Done()
		(&jobRunner{cfg: cfg, svc: svc, st: st, logger: logger, metrics: m}).run(jobCtx)
	}()

	runErr := serveHTTPWithGrace(ctx, srv, ln, useTLS, graceFor(cfg), logger, ops.ready.Store)
	cancelJobs()
	jobs.Wait()
	logger.Info("circula stopped")
	return runErr
}

// newHandlers builds the JSON API and the HTML UI with one shared edge policy
// and CSRF key, so a browser session works for both (API-01) and the
// operator's settings reach the adapters (WEB-01): setup secret, Secure
// cookies, trusted proxies, public base URL and session lifetimes.
func newHandlers(svc *service.Service, cfg *Config, logger *slog.Logger) (apiH, webH http.Handler, err error) {
	// The signing key persists across restarts so signed cookies and CSRF
	// tokens issued before one stay valid (SEC-027).
	stateDir := cfg.StateDir
	if stateDir == "" {
		stateDir = filepath.Dir(cfg.Database)
	}
	key, err := loadOrCreateWebKey(stateDir)
	if err != nil {
		return nil, nil, fmt.Errorf("web signing key: %w", err)
	}
	edge := httpx.Edge{
		ForceSecure:    cfg.CookieSecure,
		PublicHTTPS:    strings.HasPrefix(cfg.PublicBaseURL, "https://"),
		TrustedProxies: cfg.TrustedProxies,
	}
	spool := cfg.ExportSpoolDir
	if spool == "" {
		spool = filepath.Join(stateDir, "export-spool")
	}
	if err := prepareExportSpool(spool); err != nil { // BR-06: fail closed at start
		return nil, nil, fmt.Errorf("export-spool-dir: %w", err)
	}
	apiOpt := api.Options{Logger: logger, CSRFKey: key, Edge: edge,
		PrincipalPerMinute: cfg.APIRatePrincipal, IPPerMinute: cfg.APIRateAddress, // SEC-006
		ExportSpoolDir: spool}
	applyAPIExportOptions(&apiOpt, cfg) // FR-095
	apiH = api.NewHandlerWithOptions(svc, apiOpt)
	webOpts := web.Options{
		SetupSecret: cfg.SetupSecret, Edge: edge, PublicBaseURL: cfg.PublicBaseURL, CSRFKey: key,
		SessionIdle: cfg.SessionIdle, SessionMax: cfg.SessionMax, Logger: logger,
		Limits: webLimits(cfg),
	}
	for _, wire := range extraWebOptionWirers {
		wire(cfg, svc, &webOpts)
	}
	webH = web.NewHandlerWith(svc, webOpts)
	return apiH, webH, nil
}

// preMigrationBackup takes and verifies a backup before any migration of an
// existing database (OPS-018, OPS-023). Migration is refused if the integrity
// check, the backup or its verification fails.
func preMigrationBackup(ctx context.Context, cfg *Config, logger *slog.Logger, m *metrics, state schemaState) error {
	if state.Applied == 0 {
		return nil // nothing recorded yet; there is no data to protect
	}
	logger.Info("taking pre-migration backup", "from", state.Applied, "to", state.Known)
	mf, path, err := preMigrationSafeguard(ctx, cfg, state)
	if err != nil {
		return err
	}
	m.backupSucceeded(mf.CreatedAt)
	logger.Info("pre-migration backup written", "file", filepath.Base(path))
	return nil
}

// backupTo writes a snapshot of the database into dir and returns its manifest
// and path. A nil db means the database is opened for the duration of the call.
func backupTo(ctx context.Context, cfg *Config, dir, reason string, db *sql.DB) (*Manifest, string, error) {
	anchorPath := ""
	if reason != "pre-restore" {
		anchorPath = rollbackAnchorPathForBackup(dir, cfg.BackupKey)
	}
	return backupToWithAnchor(ctx, cfg, dir, reason, db, anchorPath)
}

// backupToWithAnchor writes a snapshot into dir with an explicit rollback
// anchor path (empty disables rollback anchor tracking, as for pre-restore
// snapshots).
func backupToWithAnchor(ctx context.Context, cfg *Config, dir, reason string, db *sql.DB, anchorPath string) (*Manifest, string, error) {
	return backupToWithAnchorAt(ctx, cfg, dir, reason, db, anchorPath, time.Now().UTC())
}

func backupToWithAnchorAt(ctx context.Context, cfg *Config, dir, reason string, db *sql.DB, anchorPath string, now time.Time) (*Manifest, string, error) {
	if err := ensurePrivateDir(dir); err != nil {
		return nil, "", err
	}
	purpose, err := plaintextPurpose(cfg)
	if err != nil {
		return nil, "", err
	}
	now = now.UTC()
	dest := filepath.Join(dir, backupFileNameFor(cfg, now))
	if db == nil {
		raw, err := openRaw(cfg.Database)
		if err != nil {
			return nil, "", err
		}
		defer func() { _ = raw.Close() }()
		db = raw
	}
	ledger := func(ctx context.Context, path string) (LedgerSummary, error) {
		return verifyFile(ctx, path, cfg)
	}
	mf, err := snapshotWith(ctx, db, dest, reason, now, ledger, snapshotKeys{
		Sign:               cfg.BackupKey,
		Encrypt:            cfg.BackupEncryptionKey,
		Purpose:            purpose,
		RollbackAnchorPath: anchorPath,
	})
	return mf, dest, err
}

// jobRunner runs the scheduled jobs: proposal expiry (OPS-027, OPS-028),
// periodic ledger verification (OPS-016) and backups (OPS-018).
type jobRunner struct {
	cfg     *Config
	svc     *service.Service
	st      *store.SQLite
	logger  *slog.Logger
	metrics *metrics
	now     func() time.Time // optional clock override for deterministic tests
}

func (j *jobRunner) currentTime() time.Time {
	if j.now != nil {
		return j.now()
	}
	return time.Now()
}

// periodicJob is one entry of the scheduled job table.
type periodicJob struct {
	name     string
	interval time.Duration
	fn       func(context.Context) error
}

// periodicJobs is the table of interval jobs. To add a job, append a row
// (name is the metrics label; fn runs at start and then every interval).
// Backups have their own schedule and are started separately in run.
func (j *jobRunner) periodicJobs() []periodicJob {
	jobs := []periodicJob{
		{"expiry", expiryInterval, j.expire},
		{"verify", verifyInterval, j.verify},
		{"purge", purgeInterval, j.purgeAndWarn},
		{"closures", purgeInterval, j.closures},
	}
	for _, mk := range extraPeriodicJobs {
		jobs = append(jobs, mk(j)...)
	}
	return jobs
}

func (j *jobRunner) run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, pj := range j.periodicJobs() {
		wg.Add(1)
		go func() { defer wg.Done(); j.every(ctx, pj.name, pj.interval, pj.fn) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); j.backups(ctx) }()
	wg.Wait()
}

// every runs fn at start and then on each interval until ctx ends.
func (j *jobRunner) every(ctx context.Context, name string, interval time.Duration, fn func(context.Context) error) {
	for {
		j.attempt(ctx, name, fn)
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// guard runs fn and turns a panic into an error. HTTP handlers are protected
// by the edge's recover; a scheduled job that panics on a bad row would
// otherwise end the whole process, and because every job runs at start-up the
// service would crash-loop. Like the edge, it logs the stack and never the
// panic value.
func (j *jobRunner) guard(ctx context.Context, name string, fn func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			j.logger.Error("scheduled job panicked", "job", name, "stack", string(debug.Stack()))
			err = errors.New("job panicked")
		}
	}()
	return fn(ctx)
}

func (j *jobRunner) attempt(ctx context.Context, name string, fn func(context.Context) error) {
	if err := j.guard(ctx, name, fn); err != nil {
		if ctx.Err() != nil {
			return
		}
		j.metrics.jobRan(name, "failed")
		j.logger.Error("scheduled job failed", "job", name, "error", err)
		return
	}
	j.metrics.jobRan(name, "ok")
}

func (j *jobRunner) expire(ctx context.Context) error {
	total := 0
	for {
		n, err := j.svc.ExpireProposals(ctx, domain.SystemActor("job-expiry"), 500)
		if err != nil {
			return err
		}
		total += n
		if n < 500 {
			break
		}
	}
	if total > 0 {
		j.logger.Info("proposals expired", "count", total)
	}
	if _, err := j.svc.ExpirePendingAdjustments(ctx, domain.SystemActor("job-expiry"), 500); err != nil { // SEC-011
		return err
	}
	if _, err := j.svc.ExpireBreakGlass(ctx, domain.SystemActor("job-break-glass")); err != nil { // SEC-013
		return err
	}
	if _, err := j.svc.DeliverDueBreakGlassNotices(ctx, domain.SystemActor("job-break-glass-notices")); err != nil { // SEC-013, DECISIONS §6
		return err
	}
	if _, err := j.svc.ExpireAdminRecovery(ctx, domain.SystemActor("job-admin-recovery")); err != nil { // GOV-021
		return err
	}
	// GOV-021: revoke ended recovery terms here too, so the stored role state
	// and its audit do not wait for an operator to run `admin-recovery expire`.
	if _, err := j.svc.ExpireAdminRecoveryTerms(ctx, domain.SystemActor("job-admin-recovery-term")); err != nil {
		return err
	}
	if _, err := j.svc.ExpireOperatorAuthRequests(ctx, domain.SystemActor("job-operator-auth")); err != nil {
		return err
	}
	if _, err := j.svc.ExpireDelegations(ctx, domain.SystemActor("job-delegation")); err != nil {
		return err
	}
	_, err := j.svc.ExpireGovernanceProposals(ctx, domain.SystemActor("job-governance-proposal"))
	return err
}

// purge deletes expired sessions, throttle rows and idempotency records (SA-12).
func (j *jobRunner) purge(ctx context.Context) error {
	rep, err := j.svc.Purge(ctx)
	if err != nil {
		return err
	}
	j.logger.Debug("expired rows purged", "report", fmt.Sprintf("%+v", rep))
	return nil
}

func (j *jobRunner) verify(ctx context.Context) error {
	// OPS-016 / DEC-031: automatic checks report through metrics and logs;
	// only explicit administrator checks persist a consistency run.
	checks, err := verifyAllNetworks(ctx, j.svc, "job-verify", "")
	if err != nil {
		return err
	}
	sum := summarise(checks)
	j.metrics.ledgerResult(sum.Status == "ok", sum.Failing, time.Now().UTC())
	applyFreeze(j.svc, checks, j.logger)
	return nil
}

// applyFreeze freezes every network that failed verification and thaws the
// ones that passed (a repaired or restored network recovers on the next run).
// Reasons are the finding counts only; findings stay in verify-ledger output.
func applyFreeze(svc *service.Service, checks []networkCheck, logger *slog.Logger) {
	for _, c := range checks {
		if c.Platform {
			if !c.OK {
				logger.Error("platform audit verification failed; operator review required", "findings", len(c.Findings))
			}
			continue
		}
		switch {
		case !c.OK && !svc.IsFrozen(c.ID):
			svc.FreezeNetwork(c.ID, fmt.Sprintf("%d ledger finding(s)", len(c.Findings)))
			logger.Error("ledger verification failed; network frozen (writes refused, other networks serve)",
				"network", c.Slug, "findings", len(c.Findings))
		case c.OK && svc.IsFrozen(c.ID):
			svc.UnfreezeNetwork(c.ID)
			logger.Warn("ledger verification passes again; network unfrozen", "network", c.Slug)
		}
	}
}

// backups takes a backup when the newest one is older than backup-interval,
// then prunes according to retention. Retries use a shorter wait.
func (j *jobRunner) backups(ctx context.Context) {
	if j.cfg.BackupInterval <= 0 {
		return
	}
	for {
		wait := j.untilNextBackup()
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := j.guard(ctx, "backup", j.backupNow); err != nil {
			if ctx.Err() != nil {
				return
			}
			j.metrics.jobRan("backup", "failed")
			j.logger.Error("scheduled backup failed", "error", err)
			wait = backupRetryInterval
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			continue
		}
	}
}

// untilNextBackup returns how long to wait before the next scheduled backup.
func (j *jobRunner) untilNextBackup() time.Duration {
	return j.untilNextBackupAt(j.currentTime())
}

func (j *jobRunner) untilNextBackupAt(now time.Time) time.Duration {
	entries, err := listBackups(j.cfg.BackupDir)
	if err != nil || len(entries) == 0 {
		return 0
	}
	// OPS-033: a backup named after now is evidence of a host clock error or
	// a misplaced file. Log it once per evaluation (start-up and each backup
	// cycle), not once per file. entries is newest first, so entries[0] is
	// the newest of them.
	ahead := 0
	for _, entry := range entries {
		if entry.at.After(now) {
			ahead++
		}
	}
	if ahead > 0 {
		j.logger.Warn("backups named after the current time (host clock error or misplaced file): kept, but ignored by scheduling and retention (OPS-033)",
			"count", ahead, "file", filepath.Base(entries[0].path), "name_time", entries[0].at.UTC(), "now", now.UTC())
	}
	for _, entry := range entries {
		// A clock correction or misplaced file must not delay future backups
		// indefinitely. Keep the file, but base cadence on a past backup.
		if entry.at.After(now) {
			continue
		}
		if d := entry.at.Add(j.cfg.BackupInterval).Sub(now); d > 0 {
			return d
		}
		return 0
	}
	return 0
}

// writeBackupAnchor writes <backup>.anchor.json holding the chain heads (RB-010).
func (j *jobRunner) writeBackupAnchor(ctx context.Context, backupPath string) error {
	a, err := buildAnchor(ctx, j.st.DB(), j.cfg.AuditAnchorKey, j.currentTime())
	if err != nil {
		return err
	}
	return writeAnchorFile(backupPath+".anchor.json", a)
}

func (j *jobRunner) backupNow(ctx context.Context) error {
	now := j.currentTime().UTC()
	anchorPath := rollbackAnchorPathForBackup(j.cfg.BackupDir, j.cfg.BackupKey)
	mf, path, err := backupToWithAnchorAt(ctx, j.cfg, j.cfg.BackupDir, "scheduled", nil, anchorPath, now)
	if err != nil {
		return err
	}
	j.metrics.backupSucceeded(mf.CreatedAt)
	j.metrics.jobRan("backup", "ok")
	if mf.Ledger.Status == "failed" {
		j.metrics.ledgerResult(false, mf.Ledger.Failing, now)
		j.logger.Error("scheduled backup recorded a ledger verification failure", "file", filepath.Base(path))
	}
	if j.cfg.AuditAnchorWithBackups {
		if err := j.writeBackupAnchor(ctx, path); err != nil {
			j.logger.Error("audit anchor beside backup failed", "file", filepath.Base(path), "error", err)
		}
	}
	if mf.Plaintext {
		j.logger.Warn("scheduled backup written in PLAINTEXT for synthetic data only (SEC-028)", "file", filepath.Base(path), "purpose", mf.Purpose)
	}
	j.logger.Info("backup written", "file", filepath.Base(path), "bytes", mf.Bytes, "ledger", mf.Ledger.Status)
	removed, err := pruneBackupsWithPolicyAt(j.cfg.BackupDir, retentionPolicy{
		Hourly:  j.cfg.BackupRetainHourly,
		Daily:   j.cfg.BackupRetainDaily,
		Weekly:  j.cfg.BackupRetainWeekly,
		Monthly: j.cfg.BackupRetainMonthly,
	}, now)
	if err != nil {
		return fmt.Errorf("prune backups: %w", err)
	}
	if len(removed) > 0 {
		j.logger.Info("expired backups removed", "count", len(removed))
	}
	return nil
}

// proxyWarning returns a start-up warning when the deployment looks like it
// sits behind a reverse proxy that trusted-proxies does not know about: an
// https public URL served from a loopback listener (the proxy terminates TLS
// and connects locally) with no trusted-proxies. Every client then appears as
// the proxy address, so the per-address rate limits (SEC-006) collapse into
// one shared budget and X-Forwarded-For is ignored (SA2-15).
func proxyWarning(cfg *Config) string {
	if len(cfg.TrustedProxies) > 0 || !isLoopback(cfg.Listen) || !strings.HasPrefix(cfg.PublicBaseURL, "https://") {
		return ""
	}
	return "listening on loopback for an https public-base-url but trusted-proxies is not set: if a reverse proxy fronts this process, " +
		"every client shares the proxy's address (one rate-limit budget, forwarded client addresses ignored); set trusted-proxies to the proxy's CIDR"
}

func isLoopback(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// newFlagSet returns a flag set that reports errors to stderr.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("circula "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// parseFlags parses args. done is true when the caller must return code.
func parseFlags(fs *flag.FlagSet, args []string) (code int, done bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, true
		}
		return exitUsage, true
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(fs.Output(), "circula: unexpected arguments: %v\n", fs.Args())
		return exitUsage, true
	}
	return 0, false
}

// webLimits maps the rate-* settings to the HTML adapter's limits (SEC-006).
func webLimits(cfg *Config) web.Limits {
	l := func(r rateSpec) web.Limit { return web.Limit{Max: r.N, Window: r.Window} }
	return web.Limits{
		SigninAddress: l(cfg.RateSigninAddress), SigninAccount: l(cfg.RateSigninAccount),
		PasswordCheck: l(cfg.RatePasswordCheck), Register: l(cfg.RateRegister),
		Setup: l(cfg.RateSetup), Join: l(cfg.RateJoin),
	}
}

// startupMigrationGate decides what serve does with pending migrations
// (OPS-025). A database file that does not exist yet holds no data to
// protect, so serve creates it at the current schema in either mode. An
// existing database with pending migrations is refused in explicit mode and
// backed up first in auto mode.
func startupMigrationGate(state schemaState, mode string) (backup bool, err error) {
	if state.Pending() <= 0 || !state.Exists { // a newer schema is refused earlier by CheckNotNewer
		return false, nil
	}
	if mode == "explicit" {
		return false, fmt.Errorf("database has %d pending migration(s) (schema v%d, binary v%d); "+
			"run `circula migrate` to back up and migrate, then start again", state.Pending(), state.Applied, state.Known)
	}
	return true, nil
}
