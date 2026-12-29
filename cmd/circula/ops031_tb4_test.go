package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/google/uuid"
)

// OPS-031: every operator command that touches administrator credentials or
// network money rules fails closed when no live break-glass session exists
// (including after a prior session is closed) and leaves DB, ledger, policies,
// credentials, lockouts, and audit events completely unchanged.
func TestOPS031OperatorCommandsRefuseWithoutBreakGlass(t *testing.T) {
	allowSyntheticPlaintext(t)
	ctx := context.Background()
	db := seedDatabase(t, t.TempDir())

	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()

	// Seed a login lockout row for the administrator so unlock refusal proves
	// the throttle table is untouched.
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO login_throttle(login,failures,locked_until) VALUES ('founder01',7,9999999999999)`); err != nil {
		t.Fatal(err)
	}

	type dbSnapshot struct {
		auditCount     int
		auditHeadHash  string
		txCount        int
		entryCount     int
		policyVersion  int
		limitOverride  int
		throttleCount  int
		passwordHash   string
		mustChangePass int
	}
	takeSnapshot := func(t *testing.T) dbSnapshot {
		t.Helper()
		var s dbSnapshot
		s.auditCount = rawCount(t, raw, `SELECT COUNT(*) FROM audit_events`)
		_ = raw.QueryRowContext(ctx, `SELECT COALESCE(hash, '') FROM audit_events ORDER BY seq DESC LIMIT 1`).Scan(&s.auditHeadHash)
		s.txCount = rawCount(t, raw, `SELECT COUNT(*) FROM transactions`)
		s.entryCount = rawCount(t, raw, `SELECT COUNT(*) FROM entries`)
		if err := raw.QueryRowContext(ctx, `SELECT MAX(version) FROM network_policies`).Scan(&s.policyVersion); err != nil {
			t.Fatal(err)
		}
		s.limitOverride = rawCount(t, raw, `SELECT COUNT(*) FROM accounts WHERE limit_override IS NOT NULL`)
		s.throttleCount = rawCount(t, raw, `SELECT COUNT(*) FROM login_throttle`)
		if err := raw.QueryRowContext(ctx,
			`SELECT password_hash, must_change_password FROM persons WHERE login = 'founder01'`).Scan(&s.passwordHash, &s.mustChangePass); err != nil {
			t.Fatal(err)
		}
		return s
	}

	before := takeSnapshot(t)

	commands := [][]string{
		{"reset-password", "-database", db, "-login", "founder01", "-reason", "ops031 ticket 1"},
		{"reset-mfa", "-database", db, "-login", "founder01", "-reason", "ops031 ticket 2"},
		{"unlock", "-database", db, "-login", "founder01"},
		{"dual-control", "-database", db, "-network", "test-net", "-threshold-minor", "1000", "-reason", "ops031 ticket 3"},
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "founder01", "-limit-minor", "500000", "-reason", "ops031 ticket 4"},
		{"network-limits", "-database", db, "-network", "test-net", "-default-limit-minor", "500000", "-signup-grant-minor", "0", "-reason", "ops031 ticket 5"},
	}
	for _, args := range commands {
		code, stdout, stderr := runCLI(args...)
		if code != exitFailure || stdout != "" || !strings.Contains(stderr, "break-glass") {
			t.Errorf("%s without break-glass: code=%d stdout=%q stderr=%q", args[0], code, stdout, stderr)
		}
	}

	afterNoSession := takeSnapshot(t)
	if afterNoSession != before {
		t.Fatalf("refused OPS-031 commands mutated database:\nbefore=%+v\nafter =%+v", before, afterNoSession)
	}

	// Open and immediately close a break-glass session: a closed session is no
	// longer live, so every OPS-031 command must again fail closed.
	openTestBreakGlass(t, db)
	var sessID string
	if err := raw.QueryRowContext(ctx, `SELECT id FROM break_glass_sessions ORDER BY opened_at DESC LIMIT 1`).Scan(&sessID); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI("break-glass", "close", "-database", db, "-session", sessID, "-reason", "ops031 closed"); code != exitOK {
		t.Fatalf("close break-glass: %d %s", code, errOut)
	}
	afterClose := takeSnapshot(t)
	for _, args := range commands {
		code, stdout, stderr := runCLI(args...)
		if code != exitFailure || stdout != "" || !strings.Contains(stderr, "break-glass") {
			t.Errorf("%s after break-glass closed: code=%d stdout=%q stderr=%q", args[0], code, stdout, stderr)
		}
	}
	afterClosedRefusals := takeSnapshot(t)
	if afterClosedRefusals != afterClose {
		t.Fatalf("refused OPS-031 commands after closed session mutated database:\nbefore=%+v\nafter =%+v", afterClose, afterClosedRefusals)
	}

	// Verify ledger and audit chains remain clean.
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc, err := service.New(st, service.Config{})
	if err != nil {
		t.Fatal(err)
	}
	nets, err := svc.OperatorNetworks(ctx, domain.SystemActor("ops031-verify"), "")
	if err != nil || len(nets) == 0 {
		t.Fatalf("networks: %v %v", nets, err)
	}
	for _, n := range nets {
		rep, err := svc.VerifyLedger(ctx, domain.SystemActor("ops031-verify"), n.ID)
		if err != nil || !rep.OK {
			t.Fatalf("VerifyLedger(%s): ok=%v err=%v findings=%v", n.Slug, rep.OK, err, rep.Findings)
		}
	}
}

// ARC-010 (TB4): storage boundary files (database, encrypted backups,
// manifests, rollback anchors, web signing key) and private directories
// (backup dir, state dir, export spool dir) are created with restrictive Unix
// permissions (0600 files / 0700 dirs, zero group/other permission bits).
func TestARC010TB4StoragePermissionsRestrictive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits do not apply on Windows")
	}

	assertPerm := func(t *testing.T, path string, want os.FileMode) {
		t.Helper()
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatalf("lstat %s: %v", path, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s is unexpectedly a symlink", path)
		}
		got := fi.Mode().Perm()
		if got&0o077 != 0 || got != want {
			t.Errorf("%s mode = %04o, want %04o (zero group/other bits)", filepath.Base(path), got, want)
		}
	}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "circula.db")
	if _, err := secureDatabase(dbPath); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := secureDatabase(dbPath); err != nil {
		t.Fatal(err)
	}
	assertPerm(t, dbPath, 0o600)
	for _, side := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Lstat(side); err == nil {
			assertPerm(t, side, 0o600)
		}
	}

	// Signed + encrypted backup creates backup dir, ciphertext file, manifest,
	// and signed rollback anchor.
	bkDir := filepath.Join(dir, "backups")
	if err := os.Mkdir(bkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(bkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	signKey := writeSecretKeyFile(t, dir, "sign.key", strings.Repeat("S", 32))
	encKey := writeSecretKeyFile(t, dir, "enc.key", strings.Repeat("E", 32))
	code, stdout, stderr := runOpsSplit(
		"backup", "-database", dbPath, "-backup-dir", bkDir,
		"-backup-key-file", signKey, "-backup-encryption-key-file", encKey,
		bkDir,
	)
	if code != exitOK {
		t.Fatalf("backup failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertPerm(t, bkDir, 0o700)
	entries, err := listBackups(bkDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("listBackups: %v %v", entries, err)
	}
	assertPerm(t, entries[0].path, 0o600)
	assertPerm(t, entries[0].path+".manifest.json", 0o600)
	anchor := rollbackAnchorPathForBackup(bkDir, []byte(strings.Repeat("S", 32)))
	if anchor == "" {
		t.Fatal("expected rollback anchor path when backup-key is configured")
	}
	assertPerm(t, anchor, 0o600)

	// Private state directory and persistent web signing key.
	stateDir := filepath.Join(dir, "state")
	if _, err := loadOrCreateWebKey(stateDir); err != nil {
		t.Fatal(err)
	}
	assertPerm(t, stateDir, 0o700)
	assertPerm(t, filepath.Join(stateDir, webKeyFile), 0o600)

	// Private export spool directory.
	spoolDir := filepath.Join(dir, "spool")
	if err := prepareExportSpool(spoolDir); err != nil {
		t.Fatal(err)
	}
	assertPerm(t, spoolDir, 0o700)
}

// ARC-001, ARC-013, OPS-001: one server executable serves both self-hosted
// (single-network) and hosted (multi-network) configurations without divergent
// domain code, and identical trade and ledger invariants hold in both modes.
func TestARC001ARC013OPS001SingleBinaryAndDeploymentModes(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	// Only one server command exists under cmd/ (no separate hosted edition).
	cmdEntries, err := os.ReadDir(filepath.Join(repoRoot, "cmd"))
	if err != nil {
		t.Fatal(err)
	}
	var serverCmds []string
	for _, e := range cmdEntries {
		if e.IsDir() {
			serverCmds = append(serverCmds, e.Name())
		}
	}
	if len(serverCmds) != 1 || serverCmds[0] != "circula" {
		t.Fatalf("cmd/ directories = %v, want single server binary [circula] (ARC-001/OPS-001)", serverCmds)
	}

	// Domain package must not contain deployment-mode switches (ARC-013).
	domainDir := filepath.Join(repoRoot, "internal", "domain")
	domEntries, err := os.ReadDir(domainDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range domEntries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(domainDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(b))
		for _, banned := range []string{"selfhosted", "self_hosted", "hostedmode", "hosted_mode"} {
			if strings.Contains(lower, banned) {
				t.Errorf("internal/domain/%s contains mode-specific symbol %q (ARC-013)", e.Name(), banned)
			}
		}
	}

	// Exercise the same store + service under single-network (self-hosted) and
	// multi-network (hosted) operation and assert identical ledger & isolation
	// behavior.
	ctx := context.Background()
	clk := fixedClock(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
	cheapArgon := service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}
	runTradeInNetwork := func(t *testing.T, svc *service.Service, slug string) (netID, txID string, admin domain.Actor) {
		t.Helper()
		adminP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin-" + slug + "@example.org", Password: "correct horse battery staple"})
		if err != nil {
			t.Fatal(err)
		}
		admin = domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		pol := domain.DefaultPolicy()
		pol.DefaultCreditLimit = 10000
		net, adminM, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
			Name: "Net " + slug, Slug: slug, CreatorDisplayName: "Admin", Policy: &pol,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ActivateNetwork(ctx, admin, net.ID); err != nil {
			t.Fatal(err)
		}
		peerP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "peer-" + slug + "@example.org", Password: "correct horse battery staple"})
		if err != nil {
			t.Fatal(err)
		}
		peer := domain.Actor{PersonID: peerP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		rawInv, _, err := svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RedeemInvitation(ctx, peer, rawInv, "Peer"); err != nil {
			t.Fatal(err)
		}
		tx, err := svc.ProposeTransaction(ctx, peer, net.ID, service.ProposeInput{
			CounterpartyID: adminM.ID, Direction: service.ProposerPays, Amount: 500, Note: "work", IdempotencyKey: "prop-" + slug,
		})
		if err != nil {
			t.Fatal(err)
		}
		done, err := svc.AcceptTransaction(ctx, admin, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: "acc-" + slug})
		if err != nil {
			t.Fatal(err)
		}
		rep, err := svc.VerifyLedger(ctx, domain.SystemActor("verify-"+slug), net.ID)
		if err != nil || !rep.OK {
			t.Fatalf("VerifyLedger(%s): ok=%v err=%v findings=%v", slug, rep.OK, err, rep.Findings)
		}
		balPeer, err := svc.GetBalance(ctx, peer, net.ID)
		if err != nil || balPeer.Balance != -500 {
			t.Fatalf("%s peer balance = %+v, %v", slug, balPeer, err)
		}
		balAdmin, err := svc.GetBalance(ctx, admin, net.ID)
		if err != nil || balAdmin.Balance != 500 {
			t.Fatalf("%s admin balance = %+v, %v", slug, balAdmin, err)
		}
		return net.ID, done.ID, admin
	}

	// Self-hosted (single network).
	stSingle, err := store.Open(ctx, filepath.Join(t.TempDir(), "single.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stSingle.Close() }()
	svcSingle, err := service.New(stSingle, service.Config{Clock: clk, Argon: cheapArgon})
	if err != nil {
		t.Fatal(err)
	}
	runTradeInNetwork(t, svcSingle, "solo")

	// Hosted (multi-network on one process/store) with tenant isolation check.
	stMulti, err := store.Open(ctx, filepath.Join(t.TempDir(), "multi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stMulti.Close() }()
	svcMulti, err := service.New(stMulti, service.Config{Clock: clk, Argon: cheapArgon})
	if err != nil {
		t.Fatal(err)
	}
	net1, tx1, _ := runTradeInNetwork(t, svcMulti, "host-a")
	net2, _, adminB := runTradeInNetwork(t, svcMulti, "host-b")
	if net1 == net2 {
		t.Fatal("expected distinct network IDs")
	}
	// Cross-network read of tx1 inside net2 must fail as not found.
	if _, err := svcMulti.GetTransaction(ctx, adminB, net2, tx1); err == nil {
		t.Fatal("cross-network transaction read succeeded")
	}
}

type staticClock struct{ t time.Time }

func (c staticClock) Now() time.Time { return c.t }

func fixedClock(t time.Time) staticClock { return staticClock{t: t} }

// ARC-019: release packaging builds all five DEC-003 targets, and OS-specific
// code is isolated in host/storage adapters rather than domain or service layers.
func TestARC019PortabilityTargetsAndAdapterIsolation(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	pkgScript, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "package-release.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"windows/amd64", "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
		if !strings.Contains(string(pkgScript), target) {
			t.Errorf("scripts/package-release.sh missing DEC-003 target %q", target)
		}
	}

	osSuffixes := []string{"_unix.go", "_windows.go", "_linux.go", "_darwin.go"}
	for _, pkg := range []string{"internal/domain", "internal/service"} {
		dir := filepath.Join(repoRoot, pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			for _, suf := range osSuffixes {
				if strings.HasSuffix(e.Name(), suf) {
					t.Errorf("%s/%s has OS-specific filename in platform-neutral layer (ARC-019)", pkg, e.Name())
				}
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "//go:build ") {
				t.Errorf("%s/%s has build constraint in platform-neutral layer (ARC-019)", pkg, e.Name())
			}
		}
	}
}

// ARC-024, SEC-029: runtime dependencies are pinned in go.mod/go.sum, listed
// with approved SPDX licenses in docs/legal/DEPENDENCIES.md, vulnerability
// waivers follow the required schema, and templates/static assets contain zero
// third-party CDN runtime URLs.
func TestARC024SEC029DependenciesAndSupplyChainHygiene(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	goModBytes, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	goMod := string(goModBytes)
	if strings.Contains(goMod, "\nreplace ") || strings.HasPrefix(goMod, "replace ") {
		t.Error("go.mod contains unapproved replace directive")
	}
	goSumInfo, err := os.Stat(filepath.Join(repoRoot, "go.sum"))
	if err != nil || goSumInfo.Size() == 0 {
		t.Fatalf("go.sum missing or empty: %v", err)
	}

	// Parse pinned versions from go.mod.
	modRe := regexp.MustCompile(`(?m)^\s*([a-zA-Z0-9._/-]+\.[a-zA-Z0-9._/-]+)\s+(v[0-9]+\.[0-9]+\.[0-9]+[^\s]*)`)
	modVersions := map[string]string{}
	for _, m := range modRe.FindAllStringSubmatch(goMod, -1) {
		modVersions[m[1]] = m[2]
	}
	if len(modVersions) == 0 {
		t.Fatal("failed to parse pinned module versions from go.mod")
	}

	// Parse approved license allowlist.
	allowBytes, err := os.ReadFile(filepath.Join(repoRoot, "docs", "legal", "license-allowlist.txt"))
	if err != nil {
		t.Fatal(err)
	}
	allowedLic := map[string]bool{}
	for _, line := range strings.Split(string(allowBytes), "\n") {
		if s := strings.TrimSpace(line); s != "" && !strings.HasPrefix(s, "#") {
			allowedLic[s] = true
		}
	}

	// Verify DEPENDENCIES.md matches go.mod versions and allowlist.
	depBytes, err := os.ReadFile(filepath.Join(repoRoot, "docs", "legal", "DEPENDENCIES.md"))
	if err != nil {
		t.Fatal(err)
	}
	rowRe := regexp.MustCompile("(?m)^\\|\\s*`([^`]+)`\\s*\\|\\s*([^|\\s]+)\\s*\\|\\s*([^|\\s]+)\\s*\\|")
	rows := rowRe.FindAllStringSubmatch(string(depBytes), -1)
	if len(rows) == 0 {
		t.Fatal("docs/legal/DEPENDENCIES.md contains no module rows")
	}
	for _, r := range rows {
		mod, ver, lic := r[1], r[2], r[3]
		if got, ok := modVersions[mod]; !ok {
			t.Errorf("DEPENDENCIES.md lists module %s not found in go.mod", mod)
		} else if got != ver {
			t.Errorf("DEPENDENCIES.md version mismatch for %s: manifest=%s go.mod=%s", mod, ver, got)
		}
		if !allowedLic[lic] {
			t.Errorf("module %s has license %q outside license-allowlist.txt (ARC-024)", mod, lic)
		}
	}

	// Verify SEC-029 supply-chain gate scripts and waiver file schema exist.
	for _, rel := range []string{
		"scripts/check_govulncheck.py",
		"scripts/test-gosum-tamper.sh",
		"scripts/test-govulncheck-gate.sh",
		"scripts/package-release.sh",
		"scripts/verify-release.sh",
	} {
		if _, err := os.Stat(filepath.Join(repoRoot, rel)); err != nil {
			t.Errorf("missing SEC-029 supply-chain artifact %s: %v", rel, err)
		}
	}
	waiverBytes, err := os.ReadFile(filepath.Join(repoRoot, ".github", "vuln-waivers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Waivers []struct {
			ID      string `json:"id"`
			Reason  string `json:"reason"`
			Expires string `json:"expires"`
		} `json:"waivers"`
	}
	if err := json.Unmarshal(waiverBytes, &wf); err != nil {
		t.Fatalf("invalid .github/vuln-waivers.json: %v", err)
	}
	for i, w := range wf.Waivers {
		if strings.TrimSpace(w.ID) == "" || strings.TrimSpace(w.Reason) == "" || strings.TrimSpace(w.Expires) == "" {
			t.Errorf("waiver[%d] missing id, reason, or expires (SEC-029): %+v", i, w)
		}
	}

	// Verify zero third-party CDN/external asset URLs in web templates & static assets.
	externalAssetRe := regexp.MustCompile(`(?i)(?:src|href)\s*=\s*["']https?://|@import\s+["']?https?://|url\(\s*["']?https?://`)
	for _, sub := range []string{"internal/web/templates", "internal/web/static"} {
		dir := filepath.Join(repoRoot, sub)
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, match := range externalAssetRe.FindAllString(string(b), -1) {
				// Allow documentation/brand anchor links (<a href="https://...">);
				// forbid external stylesheets, scripts, and CSS imports/urls.
				if strings.HasPrefix(strings.ToLower(match), "href") && strings.HasSuffix(p, ".html") {
					continue
				}
				t.Errorf("%s references external runtime asset %q (SEC-029)", p, match)
			}
			// Check <link ... href="http..."> specifically in HTML templates.
			if strings.HasSuffix(p, ".html") {
				linkRe := regexp.MustCompile(`(?i)<link\b[^>]*href\s*=\s*["']https?://`)
				if m := linkRe.FindString(string(b)); m != "" {
					t.Errorf("%s loads external <link> resource %q (SEC-029)", p, m)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// DAT-003: generated identifiers are UUIDv7 values that never encode personal
// data, network names, or sequential membership counts.
func TestDAT003IdentifiersCarryNoPIIOrSequenceCounts(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "dat003.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	clk := fixedClock(time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC))
	cheapArgon := service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}
	// Leave IDs nil so service.New uses the real production uuidV7 generator.
	svc, err := service.New(st, service.Config{Clock: clk, Argon: cheapArgon})
	if err != nil {
		t.Fatal(err)
	}

	const (
		adminLogin = "xylophone.founder@example.org"
		peerLogin  = "quicksilver.member@example.org"
		netSlug    = "zephyr-circle"
		netName    = "Zephyr Circle"
	)
	p1, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: adminLogin, Password: "correct horse battery staple"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: peerLogin, Password: "correct horse battery staple"})
	if err != nil {
		t.Fatal(err)
	}
	a1 := domain.Actor{PersonID: p1.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	a2 := domain.Actor{PersonID: p2.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 5000
	net, m1, err := svc.CreateNetwork(ctx, a1, service.CreateNetworkInput{
		Name: netName, Slug: netSlug, CreatorDisplayName: "Xylophone Founder", Policy: &pol,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, a1, net.ID); err != nil {
		t.Fatal(err)
	}
	rawInv, inv, err := svc.CreateInvitation(ctx, a1, net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	m2, err := svc.RedeemInvitation(ctx, a2, rawInv, "Quicksilver Member")
	if err != nil {
		t.Fatal(err)
	}
	price := int64(200)
	lst, err := svc.CreateListing(ctx, a1, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Bicycle repair", Description: "Tune-up", Price: &price, IdempotencyKey: "lst-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := svc.ProposeTransaction(ctx, a2, net.ID, service.ProposeInput{
		CounterpartyID: m1.ID, Direction: service.ProposerPays, Amount: 200, ListingID: lst.ID, Note: "Tune-up", IdempotencyKey: "tx-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AcceptTransaction(ctx, a1, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: "acc-1"}); err != nil {
		t.Fatal(err)
	}
	disp, err := svc.OpenDispute(ctx, a2, net.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "quality", Statement: "Brake squeaks", IdempotencyKey: "disp-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	var acct1, acct2 string
	if err := st.DB().QueryRowContext(ctx, `SELECT id FROM accounts WHERE member_id = ?`, m1.ID).Scan(&acct1); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT id FROM accounts WHERE member_id = ?`, m2.ID).Scan(&acct2); err != nil {
		t.Fatal(err)
	}

	ids := map[string]string{
		"person1": p1.ID,
		"person2": p2.ID,
		"network": net.ID,
		"member1": m1.ID,
		"member2": m2.ID,
		"acct1":   acct1,
		"acct2":   acct2,
		"invite":  inv.ID,
		"listing": lst.ID,
		"tx":      tx.ID,
		"dispute": disp.ID,
	}
	markers := []string{"xylophone", "quicksilver", "zephyr", "founder", "member", "example"}
	seen := map[string]string{}
	for label, id := range ids {
		u, err := uuid.Parse(id)
		if err != nil {
			t.Errorf("%s id %q is not a valid UUID: %v", label, id, err)
			continue
		}
		if u.Version() != 7 {
			t.Errorf("%s id %q has UUID version %d, want 7", label, id, u.Version())
		}
		if prev, dup := seen[id]; dup {
			t.Errorf("duplicate ID %q between %s and %s", id, prev, label)
		}
		seen[id] = label
		lower := strings.ToLower(id)
		for _, m := range markers {
			if strings.Contains(lower, m) {
				t.Errorf("%s id %q contains personal/network marker %q (DAT-003)", label, id, m)
			}
		}
	}
	// Member IDs must carry random bits rather than incrementing sequence counters.
	u1 := uuid.MustParse(m1.ID)
	u2 := uuid.MustParse(m2.ID)
	if string(u1[8:]) == string(u2[8:]) {
		t.Fatalf("member IDs share identical random suffix: %s vs %s", m1.ID, m2.ID)
	}
}
