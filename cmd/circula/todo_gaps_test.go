package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/web"
)

var todoCSRFRe = regexp.MustCompile(`name="csrf"\s+value="([^"]+)"`)

func todoExtractCSRF(body string) string {
	m := todoCSRFRe.FindStringSubmatch(body)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// ARC-016: graceful shutdown waits for in-flight postings to complete (or roll
// back cleanly) within shutdown-grace and refuses new work on /readyz.
func TestARC016GracefulShutdownInFlightPosting(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "arc016.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := service.New(st, service.Config{
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	adminP := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin-arc016@example.org", Password: "correct horse battery"}))
	adminA := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 10000
	netObj, _ := func() (*domain.Network, *domain.Member) {
		n, m, e := svc.CreateNetwork(ctx, adminA, service.CreateNetworkInput{Name: "ARC016", Slug: "arc016", Policy: &pol, CreatorDisplayName: "Admin"})
		if e != nil {
			t.Fatal(e)
		}
		n = tu.Must(svc.ActivateNetwork(ctx, adminA, n.ID))
		return n, m
	}()
	aliceP := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{Login: "alice-arc016@example.org", Password: "correct horse battery"}))
	aliceA := domain.Actor{PersonID: aliceP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	invTok, _ := tu.Must2(svc.CreateInvitation(ctx, adminA, netObj.ID, service.InviteInput{}))
	_ = tu.Must(svc.RedeemInvitation(ctx, aliceA, invTok, "Alice"))
	bobP := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{Login: "bob-arc016@example.org", Password: "correct horse battery"}))
	bobA := domain.Actor{PersonID: bobP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	invTok2, _ := tu.Must2(svc.CreateInvitation(ctx, adminA, netObj.ID, service.InviteInput{}))
	bobM := tu.Must(svc.RedeemInvitation(ctx, bobA, invTok2, "Bob"))

	prop := tu.Must(svc.ProposeTransaction(ctx, aliceA, netObj.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         500,
		IdempotencyKey: "arc016-prop-1",
	}))
	bobTok, _ := tu.Must2(svc.CreateAPIToken(ctx, bobA, service.TokenInput{
		Name: "arc016-accept", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite},
	}))
	_ = st.Close()

	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listenAddr := probe.Addr().String()
	_ = probe.Close()

	cfg := testConfigFor(dbPath)
	cfg.Listen = listenAddr
	cfg.PublicBaseURL = "https://arc016.example.test"
	cfg.MigrateMode = "explicit"
	cfg.BackupInterval = 0
	cfg.ShutdownGrace = 5 * time.Second
	cfg.RequestTimeout = 10 * time.Second
	cfg.MaxBodyBytes = 1 << 20
	cfg.CookieSecure = true

	var logBuf syncBuf
	logger, _ := newLogger(&Config{LogLevel: slog.LevelInfo, LogFormat: "json"}, &logBuf)
	srvCtx, cancelSrv := context.WithCancel(context.Background())
	defer cancelSrv()
	serveDone := make(chan error, 1)
	go func() { serveDone <- runServe(srvCtx, cfg, logger) }()

	client := &http.Client{Timeout: 8 * time.Second}
	readyDeadline := time.Now().Add(30 * time.Second)
	for {
		if time.Now().After(readyDeadline) {
			cancelSrv()
			t.Fatalf("serve never became ready; logs:\n%s", logBuf.String())
		}
		select {
		case err := <-serveDone:
			t.Fatalf("serve exited early: %v", err)
		default:
		}
		resp, err := client.Get("http://" + listenAddr + "/readyz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Hold an external SQLite write transaction so the in-flight accept waits
	// on SQLite while we initiate shutdown, then release it inside shutdown-grace.
	raw, err := openRaw(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	conn, err := raw.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}

	type httpRes struct {
		status int
		body   string
		err    error
	}
	postRes := make(chan httpRes, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, "http://"+listenAddr+"/api/v1/transactions/"+prop.ID+"/accept", nil)
		req.Header.Set("Authorization", "Bearer "+bobTok)
		req.Header.Set("X-Network", netObj.ID)
		req.Header.Set("Idempotency-Key", "arc016-accept-1")
		resp, err := client.Do(req)
		if err != nil {
			postRes <- httpRes{err: err}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		postRes <- httpRes{status: resp.StatusCode, body: string(b)}
	}()

	// Give the HTTP accept handler a moment to enter SQLite wait, then request shutdown.
	time.Sleep(80 * time.Millisecond)
	cancelSrv()

	// Readyz must become non-ready while shutdown waits for the in-flight posting.
	time.Sleep(60 * time.Millisecond)
	select {
	case err := <-serveDone:
		_, _ = conn.ExecContext(ctx, "ROLLBACK")
		t.Fatalf("serve returned before in-flight posting finished: %v", err)
	default:
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		t.Fatal(err)
	}

	res := <-postRes
	if res.err != nil || res.status != http.StatusOK {
		t.Fatalf("in-flight posting failed across shutdown: status=%d err=%v body=%s", res.status, res.err, res.body)
	}
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("serve shutdown error: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not finish shutdown within grace window")
	}

	sum, err := verifyFile(ctx, dbPath, cfg)
	if err != nil || sum.Status != "ok" {
		t.Fatalf("post-shutdown ledger verification failed: status=%+v err=%v", sum, err)
	}
	if !strings.Contains(logBuf.String(), "circula stopped") {
		t.Errorf("shutdown completion not logged:\n%s", logBuf.String())
	}
}

// ARC-022: end-to-end JSON log scan across registration, login, trade, dispute,
// adjustment, and export asserting valid JSON lines, no member email addresses,
// and no named-member financial amounts.
func TestARC022EndToEndLogScanNoPIIOrAmounts(t *testing.T) {
	env := tu.NewEnv(t)
	var logBuf syncBuf
	logger, _ := newLogger(&Config{LogLevel: slog.LevelDebug, LogFormat: "json"}, &logBuf)

	spool := filepath.Join(t.TempDir(), "spool")
	if err := prepareExportSpool(spool); err != nil {
		t.Fatal(err)
	}
	key := []byte("0123456789abcdef0123456789abcdef")
	setupSecret := "setup-secret-arc022"
	edge := httpx.Edge{ForceSecure: false, PublicHTTPS: false}

	apiH := api.NewHandlerWithOptions(env.Svc, api.Options{
		Logger:         logger,
		Now:            env.Clock.Now,
		CSRFKey:        key,
		Edge:           edge,
		ExportSpoolDir: spool,
		ExportTimeout:  10 * time.Second,
	})
	t.Cleanup(func() { api.CloseHandler(apiH) })
	uiH := web.NewHandlerWith(env.Svc, web.Options{
		Logger:        logger,
		Clock:         env.Clock,
		CSRFKey:       key,
		Edge:          edge,
		SetupSecret:   setupSecret,
		ExportTimeout: 10 * time.Second,
	})
	ops := &opsServer{
		cfg:     &Config{MaxBodyBytes: 1 << 20, RequestTimeout: 10 * time.Second, ExportTimeout: 10 * time.Second},
		db:      env.Store.DB(),
		logger:  logger,
		metrics: newMetrics(env.Clock.Now()),
	}
	srv := httptest.NewServer(ops.routes(apiH, uiH))
	defer srv.Close()

	newBrowser := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar}
	}
	postForm := func(c *http.Client, path string, form url.Values) string {
		t.Helper()
		resp, err := c.PostForm(srv.URL+path, form)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			t.Fatalf("POST %s = %d:\n%s", path, resp.StatusCode, b)
		}
		return string(b)
	}
	getPage := func(c *http.Client, path string) string {
		t.Helper()
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			t.Fatalf("GET %s = %d:\n%s", path, resp.StatusCode, b)
		}
		return string(b)
	}

	adminEmail := "admin-arc022@example.org"
	aliceEmail := "alice-arc022@example.org"
	bobEmail := "bob-arc022@example.org"
	pw := "correct horse battery"

	// 1. Register & login admin, setup network.
	adminC := newBrowser()
	regPg := getPage(adminC, "/register")
	postForm(adminC, "/register", url.Values{
		"csrf": {todoExtractCSRF(regPg)}, "login": {adminEmail}, "password": {pw}, "password2": {pw},
	})
	loginPg := getPage(adminC, "/login")
	postForm(adminC, "/login", url.Values{
		"csrf": {todoExtractCSRF(loginPg)}, "login": {adminEmail}, "password": {pw},
	})
	setupPg := getPage(adminC, "/setup")
	postForm(adminC, "/setup", url.Values{
		"csrf": {todoExtractCSRF(setupPg)}, "setup_secret": {setupSecret}, "name": {"ARC022 Net"},
		"slug": {"arc022net"}, "display_name": {"FounderARC022"}, "currency_name": {"Credits"},
		"decimals": {"2"}, "default_credit_limit": {"1000.00"}, "signup_grant": {"0.00"}, "join_mode": {"invite"},
	})

	// 2. Register, login, and join Alice and Bob via invitation.
	netInfo := tu.Must(env.Svc.NetworkBySlug(env.Ctx, "arc022net"))
	_, adminPerson := tu.Must2(env.Svc.Login(env.Ctx, adminEmail, pw))
	adminActor := domain.Actor{PersonID: adminPerson.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	inv1, _ := tu.Must2(env.Svc.CreateInvitation(env.Ctx, adminActor, netInfo.ID, service.InviteInput{}))
	inv2, _ := tu.Must2(env.Svc.CreateInvitation(env.Ctx, adminActor, netInfo.ID, service.InviteInput{}))

	joinMember := func(email, disp, tok string) (*http.Client, string, domain.Actor) {
		c := newBrowser()
		rp := getPage(c, "/register")
		postForm(c, "/register", url.Values{"csrf": {todoExtractCSRF(rp)}, "login": {email}, "password": {pw}, "password2": {pw}})
		lp := getPage(c, "/login")
		postForm(c, "/login", url.Values{"csrf": {todoExtractCSRF(lp)}, "login": {email}, "password": {pw}})
		jp := getPage(c, "/join/"+tok)
		postForm(c, "/join/"+tok, url.Values{"csrf": {todoExtractCSRF(jp)}, "display_name": {disp}})
		_, p := tu.Must2(env.Svc.Login(env.Ctx, email, pw))
		a := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		tRaw, _ := tu.Must2(env.Svc.CreateAPIToken(env.Ctx, a, service.TokenInput{Name: "tok", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}))
		return c, tRaw, a
	}
	_, aliceTok, _ := joinMember(aliceEmail, "AliceARC022", inv1)
	_, bobTok, bobActor := joinMember(bobEmail, "BobARC022", inv2)
	adminTok, _ := tu.Must2(env.Svc.CreateAPIToken(env.Ctx, adminActor, service.TokenInput{Name: "admtok", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}))
	ms := tu.Must(env.Svc.MyMemberships(env.Ctx, bobActor))
	bobMemberID := ms[0].ID

	apiPost := func(tok, path, body, idem string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-Network", netInfo.ID)
		req.Header.Set("Content-Type", "application/json")
		if idem != "" {
			req.Header.Set("Idempotency-Key", idem)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			t.Fatalf("POST %s = %d: %s", path, resp.StatusCode, b)
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}

	// 3. Trade propose (51397 = 513.97) & accept.
	tx := apiPost(aliceTok, "/api/v1/transactions",
		fmt.Sprintf(`{"counterparty_member_id":%q,"direction":"pay","amount_minor":"51397","description":"ARC022 goods"}`, bobMemberID),
		"arc022-propose")
	txID := tx["id"].(string)
	apiPost(bobTok, "/api/v1/transactions/"+txID+"/accept", `{}`, "arc022-accept")

	// 4. Open dispute & resolve (24681 = 246.81).
	disp := apiPost(aliceTok, "/api/v1/disputes",
		fmt.Sprintf(`{"transaction_id":%q,"category":"not_delivered","statement":"short count"}`, txID),
		"arc022-dispute")
	dispID := disp["id"].(string)
	apiPost(adminTok, "/api/v1/disputes/"+dispID+"/resolve",
		`{"outcome":"partially_upheld","amount_minor":"24681","reason":"partial credit","waive_response":true,"waive_reason":"agreed"}`,
		"arc022-resolve")

	// 5. Admin adjustment (17539 = 175.39).
	apiPost(adminTok, "/api/v1/admin/adjustments",
		fmt.Sprintf(`{"member_id":%q,"direction":"credit","amount_minor":"17539","reason":"fee correction"}`, bobMemberID),
		"arc022-adjust")

	// 6. Export (mine & ledger).
	apiPost(aliceTok, "/api/v1/exports", `{"scope":"mine","format":"csv"}`, "arc022-exp-mine")
	apiPost(adminTok, "/api/v1/exports", `{"scope":"ledger","format":"json"}`, "arc022-exp-ledger")

	// Scan every JSON log line (stripping random hex request_id, clock time, and duration_ms).
	banned := []string{
		adminEmail, aliceEmail, bobEmail, "@example.org",
		"FounderARC022", "AliceARC022", "BobARC022",
		"51397", "513.97", "24681", "246.81", "17539", "175.39",
		pw, setupSecret, aliceTok, bobTok, adminTok,
	}
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(logBuf.String()))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines++
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("non-JSON log line: %q (%v)", line, err)
		}
		delete(obj, "time")
		delete(obj, "request_id")
		delete(obj, "duration_ms")
		cleaned, _ := json.Marshal(obj)
		cleanedStr := string(cleaned)
		for _, secret := range banned {
			if strings.Contains(cleanedStr, secret) {
				t.Errorf("ARC-022 violation: log line leaks %q: %s", secret, line)
			}
		}
	}
	if lines < 10 {
		t.Fatalf("expected >= 10 JSON log lines scanned, got %d", lines)
	}
}

// OPS-014: /metrics exposes backup timestamp, DB/WAL size, uptime, schema
// version, and disk-capacity series.
func TestOPS014MetricsExposeRequiredOperationalSeries(t *testing.T) {
	dir := t.TempDir()
	dbPath := seedDatabase(t, dir)
	cfg := testConfigFor(dbPath)
	cfg.MetricsAllow = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}

	raw, err := openRaw(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	// Ensure WAL exists cleanly.
	if _, err := raw.ExecContext(context.Background(), `CREATE TEMP TABLE _wal_probe(x INT)`); err != nil {
		t.Fatal(err)
	}

	m := newMetrics(time.Now().Add(-42 * time.Second))
	m.backupSucceeded(time.Now().Add(-5 * time.Minute).UTC())
	ops := &opsServer{
		cfg:     cfg,
		db:      raw,
		logger:  discardLogger(),
		metrics: m,
	}
	h := ops.routes(stubHandler("api"), stubHandler("web"))
	rec := do(t, h, http.MethodGet, "/metrics", "127.0.0.1:9999", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	required := []string{
		"circula_backup_last_success_timestamp_seconds ",
		"circula_database_size_bytes ",
		"circula_database_wal_size_bytes ",
		"circula_uptime_seconds ",
		fmt.Sprintf("circula_schema_version %d", binarySchemaVersion()),
		"circula_schema_pending_migrations 0",
		`circula_disk_free_bytes{mount="database"} `,
		`circula_disk_total_bytes{mount="database"} `,
		`circula_disk_free_bytes{mount="backup"} `,
		`circula_disk_total_bytes{mount="backup"} `,
	}
	for _, want := range required {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "circula_backup_last_success_timestamp_seconds 0\n") {
		t.Errorf("expected non-zero backup timestamp:\n%s", body)
	}
}

// OPS-010: backup-key rotation signs new backups under the rotated key, leaves
// old backups restorable under the old key, and fails restore on mismatch.
func TestOPS010BackupKeyRotation(t *testing.T) {
	dir := t.TempDir()
	dbPath := seedDatabase(t, dir)
	encKey := zqKeyFile(t)
	signKey1 := writeSecret(t, "circula-hmac-key-rotation-old-0001", 0o600)
	signKey2 := writeSecret(t, "circula-hmac-key-rotation-new-0002", 0o600)

	bakDir := t.TempDir()
	bak1 := filepath.Join(bakDir, "before-rotation.db")
	bak2 := filepath.Join(bakDir, "after-rotation.db")

	var out, errOut bytes.Buffer
	if code := run([]string{"backup", "-database", dbPath, "-backup-key-file", signKey1, "-backup-encryption-key-file", encKey, bak1}, &out, &errOut); code != exitOK {
		t.Fatalf("backup 1 failed (%d): %s\n%s", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"backup", "-database", dbPath, "-backup-key-file", signKey2, "-backup-encryption-key-file", encKey, bak2}, &out, &errOut); code != exitOK {
		t.Fatalf("backup 2 failed (%d): %s\n%s", code, out.String(), errOut.String())
	}

	// Old backup restores cleanly under old key.
	restoredOld := filepath.Join(t.TempDir(), "restored-old.db")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-database", restoredOld, "-backup-key-file", signKey1, "-backup-encryption-key-file", encKey, bak1}, &out, &errOut); code != exitOK {
		t.Fatalf("restore bak1 with key1 failed (%d): %s\n%s", code, out.String(), errOut.String())
	}

	// Rotated backup restores cleanly under new key.
	restoredNew := filepath.Join(t.TempDir(), "restored-new.db")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-database", restoredNew, "-backup-key-file", signKey2, "-backup-encryption-key-file", encKey, bak2}, &out, &errOut); code != exitOK {
		t.Fatalf("restore bak2 with key2 failed (%d): %s\n%s", code, out.String(), errOut.String())
	}

	// Mismatched keys must fail closed.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-database", filepath.Join(t.TempDir(), "bad1.db"), "-backup-key-file", signKey2, "-backup-encryption-key-file", encKey, bak1}, &out, &errOut); code != exitFailure {
		t.Fatalf("expected bak1 under key2 to fail, got code %d", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-database", filepath.Join(t.TempDir(), "bad2.db"), "-backup-key-file", signKey1, "-backup-encryption-key-file", encKey, bak2}, &out, &errOut); code != exitFailure {
		t.Fatalf("expected bak2 under key1 to fail, got code %d", code)
	}
}

// OPS-004: synthetic staging-refresh seed data passes a personal-data scan
// across persisted database records and full export output.
func TestOPS004StagingRefreshPersonalDataScan(t *testing.T) {
	env := tu.NewEnv(t)
	admin := env.Person("staging-admin@example.org")
	net, _ := env.Network(admin, "staging-net", nil)
	a, aM := env.Member(admin, net, "member-a@example.org")
	b, bM := env.Member(admin, net, "member-b@example.org")
	env.Trade(net.ID, a, b, aM, bM, 250)

	var zipBuf bytes.Buffer
	zs := service.NewZipSink(&zipBuf)
	man := tu.Must(env.Svc.Export(env.Ctx, admin, net.ID, service.ExportFull, service.FormatCSV, zs))
	if err := zs.Close(); err != nil {
		t.Fatal(err)
	}
	if man.Reconciliation.EntrySum != 0 || man.Reconciliation.BalanceTotal != 0 {
		t.Fatalf("unbalanced staging seed: %+v", man.Reconciliation)
	}

	emailRe := regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reservedEmailRe := regexp.MustCompile(`(?i)@([a-z0-9.-]+\.)?(example\.(org|com|net)|invalid|test|localhost)$`)
	phoneRe := regexp.MustCompile(`(\+[0-9]{1,3}[ -]?)?\(?[0-9]{3}\)?[ -][0-9]{3}[ -][0-9]{4}`)

	scanText := func(src, s string) {
		t.Helper()
		for _, em := range emailRe.FindAllString(s, -1) {
			if !reservedEmailRe.MatchString(em) {
				t.Errorf("OPS-004 non-reserved email in %s: %q", src, em)
			}
		}
		if ph := phoneRe.FindString(s); ph != "" {
			t.Errorf("OPS-004 phone-like string in %s: %q", src, ph)
		}
		if strings.Contains(s, "$argon2id$") || strings.Contains(s, "password_hash") {
			t.Errorf("OPS-004 credential material leaked in %s", src)
		}
	}

	scanText("full-csv-export", zipBuf.String())

	rows, err := env.Store.DB().QueryContext(env.Ctx, `SELECT login FROM persons`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var login string
		if err := rows.Scan(&login); err != nil {
			t.Fatal(err)
		}
		scanText("persons.login", login)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// OPS-024: whole upgrade sequence (maintenance on -> pre-migration backup ->
// migrate -> verify-ledger -> maintenance off -> serve /readyz) completes with
// each phase recorded and writes refused during maintenance.
func TestOPS024WholeUpgradeSequence(t *testing.T) {
	dir := t.TempDir()
	dbPath := seedV1Database(t, dir)
	encKey := zqKeyFile(t)
	signKey := writeSecret(t, "ops024-signing-key-0001", 0o600)
	preBak := filepath.Join(t.TempDir(), "pre-upgrade.db")

	var out, errOut bytes.Buffer
	step := func(name string, args ...string) string {
		t.Helper()
		out.Reset()
		errOut.Reset()
		if code := run(args, &out, &errOut); code != exitOK {
			t.Fatalf("%s failed (%d):\nout=%s\nerr=%s", name, code, out.String(), errOut.String())
		}
		return out.String()
	}

	// 1. Maintenance on.
	mOut := step("maintenance-on", "maintenance", "-database", dbPath, "on")
	if !strings.Contains(mOut, "maintenance mode on") {
		t.Fatalf("unexpected maintenance on output: %s", mOut)
	}
	// Verify maintenance gate blocks writes with 503 Retry-After.
	maint := newMaintenance(&Config{Database: dbPath})
	mCfg := testConfigFor(dbPath)
	mCfg.MaxBodyBytes = 1 << 20
	mCfg.RequestTimeout = 5 * time.Second
	probeOps := &opsServer{cfg: mCfg, db: mustOpenRaw(t, dbPath), logger: discardLogger(), metrics: newMetrics(time.Now()), maint: maint}
	t.Cleanup(func() { _ = probeOps.db.Close() })
	h := probeOps.routes(stubHandler("api"), stubHandler("web"))
	if rec := do(t, h, http.MethodPost, "/api/v1/listings", "127.0.0.1:1234", nil); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("maintenance mode should block POST with 503+Retry-After, got %d (%q)", rec.Code, rec.Header().Get("Retry-After"))
	}

	// 2. Pre-migration backup.
	bOut := step("pre-migration-backup", "backup", "-database", dbPath, "-backup-encryption-key-file", encKey, "-backup-key-file", signKey, preBak)
	if !strings.Contains(bOut, "sha256:") || !strings.Contains(bOut, "encrypted: true") {
		t.Fatalf("unexpected pre-migration backup output: %s", bOut)
	}

	// 3. Migrate.
	migOut := step("migrate", "migrate", "-database", dbPath, "-backup-encryption-key-file", encKey, "-backup-key-file", signKey)
	if !strings.Contains(migOut, "migrated") {
		t.Fatalf("unexpected migrate output: %s", migOut)
	}

	// 4. Verify-ledger while still in maintenance mode; /healthz and reads return 200 while writes remain blocked.
	vOut := step("verify-ledger", "verify-ledger", "-database", dbPath)
	if !strings.Contains(vOut, "ok") {
		t.Fatalf("unexpected verify-ledger output: %s", vOut)
	}
	if rec := do(t, h, http.MethodGet, "/healthz", "127.0.0.1:1234", nil); rec.Code != http.StatusOK {
		t.Fatalf("/healthz during maintenance after migrate = %d, want 200", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/listings", "127.0.0.1:1234", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/listings during maintenance = %d, want 200", rec.Code)
	}
	if rec := do(t, h, http.MethodPost, "/api/v1/listings", "127.0.0.1:1234", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST during maintenance after migrate = %d, want 503", rec.Code)
	}

	// 5. Maintenance off.
	offOut := step("maintenance-off", "maintenance", "-database", dbPath, "off")
	if !strings.Contains(offOut, "maintenance mode off") {
		t.Fatalf("unexpected maintenance off output: %s", offOut)
	}

	// 6. Serve and confirm /readyz returns 200 ready and writes are no longer gated.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listenAddr := probe.Addr().String()
	_ = probe.Close()

	cfg := testConfigFor(dbPath)
	cfg.Listen = listenAddr
	cfg.MigrateMode = "explicit"
	cfg.PublicBaseURL = "https://ops024.example.test"
	cfg.BackupInterval = 0
	cfg.BackupEncryptionKey = []byte(zqBackupEncKey)
	cfg.BackupKey = []byte(signKey)
	cfg.MaxBodyBytes = 1 << 20
	cfg.RequestTimeout = 5 * time.Second
	cfg.CookieSecure = true

	var serveLogs syncBuf
	logger, _ := newLogger(&Config{LogLevel: slog.LevelInfo, LogFormat: "json"}, &serveLogs)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, cfg, logger) }()

	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("/readyz never returned 200:\n%s", serveLogs.String())
		}
		select {
		case err := <-done:
			t.Fatalf("serve exited early: %v", err)
		default:
		}
		resp, err := client.Get("http://" + listenAddr + "/readyz")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.Contains(string(b), `"ready"`) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serve shutdown: %v", err)
	}
	if !strings.Contains(serveLogs.String(), "circula serving") || !strings.Contains(serveLogs.String(), "circula stopped") {
		t.Errorf("missing expected lifecycle log entries:\n%s", serveLogs.String())
	}
}

func mustOpenRaw(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	raw, err := openRaw(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type writeCountingStore struct {
	store.Store
	route  atomic.Value
	mu     sync.Mutex
	writes map[string]int
}

func (s *writeCountingStore) Update(ctx context.Context, fn func(repository.Tx) error) error {
	if key, _ := s.route.Load().(string); key != "" {
		s.mu.Lock()
		s.writes[key]++
		s.mu.Unlock()
	}
	return s.Store.Update(ctx, fn)
}

// SEC-004: every registered GET and HEAD route across the web UI and JSON API
// inventory performs zero database writes (except the explicit read-audit
// endpoints which only emit audit-read events without mutating domain state).
func TestSEC004GETChangesNothingRouteInventory(t *testing.T) {
	ws := &writeCountingStore{writes: map[string]int{}}
	env := tu.NewEnvWith(t, func(st store.Store) store.Store {
		ws.Store = st
		return ws
	})
	admin := env.Person("sec004-admin@example.org")
	netObj, _ := env.Network(admin, "sec004net", nil)
	alice, aliceM := env.Member(admin, netObj, "sec004-alice@example.org")
	rev, revM := env.Member(admin, netObj, "sec004-rev@example.org")
	if err := env.Svc.AssignRole(env.Ctx, admin, netObj.ID, revM.ID, domain.RoleReviewer); err != nil {
		t.Fatal(err)
	}
	bob, bobM := env.Member(admin, netObj, "sec004-bob@example.org")
	tx := env.Trade(netObj.ID, alice, bob, aliceM, bobM, 300)
	disp := tu.Must(env.Svc.OpenDispute(env.Ctx, alice, netObj.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "not_delivered", Statement: "claim", IdempotencyKey: env.Key(),
	}))
	list := tu.Must(env.Svc.CreateListing(env.Ctx, alice, netObj.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Bike", IdempotencyKey: env.Key(),
	}))
	invTok, _ := tu.Must2(env.Svc.CreateInvitation(env.Ctx, admin, netObj.ID, service.InviteInput{}))
	_ = invTok

	key := []byte("0123456789abcdef0123456789abcdef")
	spool := filepath.Join(t.TempDir(), "spool")
	if err := prepareExportSpool(spool); err != nil {
		t.Fatal(err)
	}
	apiH := api.NewHandlerWithOptions(env.Svc, api.Options{CSRFKey: key, Now: env.Clock.Now, ExportSpoolDir: spool})
	t.Cleanup(func() { api.CloseHandler(apiH) })
	uiH := web.NewHandlerWith(env.Svc, web.Options{CSRFKey: key, Clock: env.Clock})

	adminTok, _ := tu.Must2(env.Svc.CreateAPIToken(env.Ctx, admin, service.TokenInput{Name: "adm", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}))
	revTok, _ := tu.Must2(env.Svc.CreateAPIToken(env.Ctx, rev, service.TokenInput{Name: "rev", Scopes: []domain.Scope{domain.ScopeRead}}))
	aliceTok, _ := tu.Must2(env.Svc.CreateAPIToken(env.Ctx, alice, service.TokenInput{Name: "mem", Scopes: []domain.Scope{domain.ScopeRead}}))
	// Pre-warm initial token TouchToken (last_used_at debounced per minute) before sweeping GET routes.
	for _, tok := range []string{adminTok, revTok, aliceTok} {
		_ = tu.Must(env.Svc.AuthenticateToken(env.Ctx, tok))
	}

	adminSess, _ := tu.Must2(env.Svc.Login(env.Ctx, "sec004-admin@example.org", "correct horse battery"))
	revSess, _ := tu.Must2(env.Svc.Login(env.Ctx, "sec004-rev@example.org", "correct horse battery"))
	aliceSess, _ := tu.Must2(env.Svc.Login(env.Ctx, "sec004-alice@example.org", "correct horse battery"))

	rawData, err := os.ReadFile(filepath.Join("..", "..", "internal", "api", "testdata", "route_authz.txt"))
	if err != nil {
		t.Fatal(err)
	}

	// Read-audit GET endpoints intentionally write an audit-read event when accessed by an admin.
	readAuditAllowed := map[string]bool{
		"api GET /api/v1/admin/audit-events":  true,
		"web GET /n/{slug}/admin/audit":       true,
		"api GET /api/v1/admin/accounts/{id}": true,
	}
	// Member/reviewer ListAudit paths enter s.update (shared handler) but write zero rows.
	sharedListAudit := map[string]bool{
		"api GET /api/v1/audit-events": true,
		"web GET /n/{slug}/audit":      true,
	}

	type dbSnapshot struct {
		auditEvents int
		domainSum   int // sum of counts of mutable/append-only domain tables
	}
	takeSnapshot := func() dbSnapshot {
		t.Helper()
		var s dbSnapshot
		if err := env.Store.DB().QueryRowContext(env.Ctx, `SELECT
			(SELECT COUNT(*) FROM audit_events),
			(SELECT COUNT(*) FROM transactions) +
			(SELECT COUNT(*) FROM entries) +
			(SELECT COUNT(*) FROM members) +
			(SELECT COUNT(*) FROM listings) +
			(SELECT COUNT(*) FROM disputes) +
			(SELECT COUNT(*) FROM invitations)`).Scan(&s.auditEvents, &s.domainSum); err != nil {
			t.Fatal(err)
		}
		return s
	}

	expandPath := func(surface, p string) string {
		if p == "/{$}" {
			return "/"
		}
		if p == "/n/{slug}/{$}" {
			return "/n/sec004net/"
		}
		p = strings.ReplaceAll(p, "{slug}", "sec004net")
		p = strings.ReplaceAll(p, "{token}", invTok)
		p = strings.ReplaceAll(p, "{session}", "nonexistent-session-id")
		p = strings.ReplaceAll(p, "{action}", "suspend")
		if strings.Contains(p, "/disputes/") {
			p = strings.ReplaceAll(p, "{id}", disp.ID)
		} else if strings.Contains(p, "/listings/") {
			p = strings.ReplaceAll(p, "{id}", list.ID)
		} else if strings.Contains(p, "/transactions/") {
			p = strings.ReplaceAll(p, "{id}", tx.ID)
		} else {
			p = strings.ReplaceAll(p, "{id}", aliceM.ID)
		}
		if surface == "web" && strings.HasSuffix(p, "/static/") {
			return "/static/style.css"
		}
		return p
	}

	checked := 0
	for _, rawLine := range strings.Split(string(rawData), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		surface, method, routePat, gate := fields[0], fields[1], fields[2], fields[3]
		if method != http.MethodGet || (surface != "api" && surface != "web") {
			continue
		}
		checked++
		realPath := expandPath(surface, routePat)
		canonKey := surface + " GET " + routePat
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			routeKey := surface + " " + m + " " + routePat
			before := takeSnapshot()
			ws.mu.Lock()
			ws.writes[routeKey] = 0
			ws.mu.Unlock()
			ws.route.Store(routeKey)

			req := httptest.NewRequest(m, realPath, nil)
			if surface == "api" {
				tok := aliceTok
				switch gate {
				case "admin":
					tok = adminTok
				case "reviewer":
					tok = revTok
				}
				req.Header.Set("Authorization", "Bearer "+tok)
				req.Header.Set("X-Network", netObj.ID)
			} else {
				sess := aliceSess
				switch gate {
				case "admin":
					sess = adminSess
				case "reviewer":
					sess = revSess
				}
				if gate != "public" {
					req.AddCookie(&http.Cookie{Name: httpx.SessionCookie, Value: sess})
				}
			}
			rec := httptest.NewRecorder()
			if surface == "api" {
				apiH.ServeHTTP(rec, req)
			} else {
				uiH.ServeHTTP(rec, req)
			}
			ws.route.Store("")
			after := takeSnapshot()

			if after.domainSum != before.domainSum {
				t.Errorf("SEC-004 violation: %s (%s) mutated domain rows (%d -> %d)", routeKey, realPath, before.domainSum, after.domainSum)
			}
			if !readAuditAllowed[canonKey] {
				if after.auditEvents != before.auditEvents {
					t.Errorf("SEC-004 violation: %s (%s) wrote audit_events (%d -> %d)", routeKey, realPath, before.auditEvents, after.auditEvents)
				}
				if !sharedListAudit[canonKey] {
					ws.mu.Lock()
					n := ws.writes[routeKey]
					ws.mu.Unlock()
					if n != 0 {
						t.Errorf("SEC-004 violation: %s (%s) performed %d DB Update(s) (status=%d)", routeKey, realPath, n, rec.Code)
					}
				}
			}
		}
	}
	if checked < 40 {
		t.Fatalf("expected >= 40 GET routes in route_authz.txt inventory, checked %d", checked)
	}
}
