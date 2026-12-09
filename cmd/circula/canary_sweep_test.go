package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP test helper
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, b.buf.Len())
	copy(out, b.buf.Bytes())
	return out
}

type sweepRecorder struct {
	client    *http.Client
	baseURL   string
	responses []string
}

func (r *sweepRecorder) recordResp(label string, status int, hdr http.Header, body []byte) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s status=%d\n", label, status)
	for k, vs := range hdr {
		if strings.EqualFold(k, "Set-Cookie") {
			// Real session cookies are scanned separately as secret canaries
			// outside the initial Set-Cookie issuance response.
			continue
		}
		for _, v := range vs {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	b.Write(body)
	r.responses = append(r.responses, b.String())
}

func (r *sweepRecorder) webGet(t *testing.T, path string) (int, http.Header, string) {
	t.Helper()
	resp, err := r.client.Get(r.baseURL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	r.recordResp("GET "+path, resp.StatusCode, resp.Header, body)
	return resp.StatusCode, resp.Header, string(body)
}

func (r *sweepRecorder) webPost(t *testing.T, path string, vals url.Values) (int, http.Header, string, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, r.baseURL+path, strings.NewReader(vals.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	r.recordResp("POST "+path, resp.StatusCode, resp.Header, body)
	return resp.StatusCode, resp.Header, string(body), resp.Request.URL.Path
}

func (r *sweepRecorder) apiDo(t *testing.T, method, path string, hdr map[string]string, rawBody string, record bool) (int, http.Header, []byte) {
	t.Helper()
	var rd io.Reader
	if rawBody != "" {
		rd = strings.NewReader(rawBody)
	}
	req, err := http.NewRequest(method, r.baseURL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if rawBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if record {
		r.recordResp(method+" "+path, resp.StatusCode, resp.Header, body)
	}
	return resp.StatusCode, resp.Header, body
}

func sweepExtractCSRF(body string) string {
	re := regexp.MustCompile(`name="csrf" value="([^"]+)"`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return m[1]
}

func sweepTOTP(t *testing.T, b32 string, at time.Time) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(b32)
	if err != nil {
		t.Fatalf("decode totp secret: %v", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30)) //nolint:gosec // positive test time
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	s := m.Sum(nil)
	o := s[19] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(s[o:o+4])&0x7fffffff)%1000000)
}

func TestPhaseHSyntheticCanarySweep(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "canary.db")
	backupDir := filepath.Join(tmp, "backups")
	keyDir := filepath.Join(tmp, "keys")
	stateDir := filepath.Join(tmp, "state")
	for _, d := range []string{backupDir, keyDir, stateDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	const (
		canarySetupSecret    = "Zq81canary-setup-secret-val-16x"
		canaryMetricsToken   = "Zq81canary-metrics-token-val-16x"
		canaryBackupKey      = "Zq81canary-backup-hmac-key-16x"
		canaryMFASecret      = "Zq81canary-mfa-seal-secret-16x"
		canaryBackupEncKey   = "Zq81canary-backup-enc-key-16x"
		canaryAuditAnchorKey = "Zq81canary-audit-anchor-key-16x"

		canaryAdminEmail = "elena.admin@example.org"
		canaryAdminPW    = "Zq81canary-PassPhrase-01!"
		canaryPeerEmail  = "bob.peer@example.org"
		canaryPeerPW     = "Zq81canary-PassPhrase-02!"

		canaryMemberEmail        = "erika.erased@example.org"
		canaryMemberPW           = "Zq81canary-PassPhrase-03!"
		canaryMemberDisplayName  = "Zq81canary Erased Display Name"
		canaryMemberListingTitle = "Zq81canary Erased Listing Title"
		canaryMemberMemo         = "Zq81canary Erased Trade Memo"
		canaryMemberStatement    = "Zq81canary Erased Dispute Statement"
		canaryBadPWAttempt       = "Zq81canary-WrongPassword-04!"
		canaryBadTokenAttempt    = "cir_Zq81canaryBadBearerToken05"
	)

	encKeyFile := filepath.Join(keyDir, "backup-enc.key")
	backupKeyFile := filepath.Join(keyDir, "backup-sign.key")
	anchorKeyFile := filepath.Join(keyDir, "audit-anchor.key")
	for p, val := range map[string]string{
		encKeyFile:    canaryBackupEncKey + "\n",
		backupKeyFile: canaryBackupKey + "\n",
		anchorKeyFile: canaryAuditAnchorKey + "\n",
	} {
		if err := os.WriteFile(p, []byte(val), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if code, out, errOut := runCLI("migrate", "-database", dbPath); code != exitOK {
		t.Fatalf("migrate failed (%d): %s\n%s", code, out, errOut)
	}

	cfg := &Config{
		Database:                dbPath,
		BackupDir:               backupDir,
		BackupRetainDaily:       30,
		BackupRetainMonthly:     12,
		StateDir:                stateDir,
		PublicBaseURL:           "https://canary.example",
		CookieSecure:            false,
		MaxBodyBytes:            1 << 20,
		RequestTimeout:          5 * time.Second,
		MetricsAllow:            []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")},
		SetupSecret:             canarySetupSecret,
		MetricsToken:            canaryMetricsToken,
		BackupKey:               []byte(canaryBackupKey),
		MFASecret:               []byte(canaryMFASecret),
		BackupEncryptionKey:     []byte(canaryBackupEncKey),
		BackupEncryptionKeyFile: encKeyFile,
		BackupRequireEncryption: true,
		AuditAnchorKey:          []byte(canaryAuditAnchorKey),
		AuditAnchorWithBackups:  true,
	}

	st, err := openStore(ctx, dbPath, cfg)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := service.New(st, service.Config{
		IDs:       &tu.IDs{},
		Argon:     service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
		SecretKey: cfg.MFASecret,
	})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}

	var logBuf syncLogBuffer
	jsonLogger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	apiH, webH, err := newHandlers(svc, cfg, jsonLogger)
	if err != nil {
		t.Fatalf("newHandlers: %v", err)
	}
	ops := &opsServer{
		cfg:     cfg,
		db:      st.DB(),
		logger:  jsonLogger,
		metrics: newMetrics(time.Now()),
	}
	ops.ready.Store(true)
	srv := httptest.NewServer(ops.routes(apiH, webH))
	defer srv.Close()

	newBrowser := func() *sweepRecorder {
		jar, _ := cookiejar.New(nil)
		return &sweepRecorder{
			client:  &http.Client{Jar: jar},
			baseURL: srv.URL,
		}
	}

	var allResponses []string
	collect := func(r *sweepRecorder) {
		allResponses = append(allResponses, r.responses...)
	}

	registerAndLogin := func(login, pw string) (*sweepRecorder, string) {
		b := newBrowser()
		defer func() { collect(b) }()
		_, _, regHTML := b.webGet(t, "/register")
		stCode, _, regResp, regURL := b.webPost(t, "/register", url.Values{
			"csrf":      {sweepExtractCSRF(regHTML)},
			"login":     {login},
			"password":  {pw},
			"password2": {pw},
		})
		if stCode != http.StatusOK || regURL != "/login" {
			t.Fatalf("register %s failed: status=%d url=%s body=%s", login, stCode, regURL, regResp)
		}
		_, _, loginHTML := b.webGet(t, "/login")
		stCode, _, loginResp, loginURL := b.webPost(t, "/login", url.Values{
			"csrf":     {sweepExtractCSRF(loginHTML)},
			"login":    {login},
			"password": {pw},
		})
		if stCode != http.StatusOK || loginURL == "/login" {
			t.Fatalf("login %s failed: status=%d url=%s body=%s", login, stCode, loginURL, loginResp)
		}
		u, _ := url.Parse(srv.URL)
		var sessTok string
		for _, c := range b.client.Jar.Cookies(u) {
			if strings.Contains(c.Name, "session") {
				sessTok = c.Value
			}
		}
		if sessTok == "" {
			t.Fatalf("missing session cookie for %s", login)
		}
		return b, sessTok
	}

	// 1. Register & sign in admin, create & activate network via /setup consuming setup_secret.
	adminBrowser, adminCookie := registerAndLogin(canaryAdminEmail, canaryAdminPW)
	defer collect(adminBrowser)
	_, _, setupHTML := adminBrowser.webGet(t, "/setup")
	stCode, _, setupBody, setupURL := adminBrowser.webPost(t, "/setup", url.Values{
		"csrf":                 {sweepExtractCSRF(setupHTML)},
		"setup_secret":         {canarySetupSecret},
		"name":                 {"Canary Net"},
		"slug":                 {"canary-net"},
		"display_name":         {"Canary Admin"},
		"currency_name":        {"credit"},
		"decimals":             {"2"},
		"default_credit_limit": {"100.00"},
		"signup_grant":         {"0.00"},
		"join_mode":            {"open"},
	})
	if stCode != http.StatusOK || setupURL == "/setup" {
		t.Fatalf("/setup failed: status=%d url=%s body=%s", stCode, setupURL, setupBody)
	}

	// Obtain network ID and peer Bob via API/service.
	netInfo, err := svc.NetworkBySlug(ctx, "canary-net")
	if err != nil {
		t.Fatalf("NetworkBySlug: %v", err)
	}
	peerBrowser, peerCookie := registerAndLogin(canaryPeerEmail, canaryPeerPW)
	defer collect(peerBrowser)
	_, _, joinHTML := peerBrowser.webGet(t, "/n/canary-net/join")
	stCode, _, _, joinURL := peerBrowser.webPost(t, "/n/canary-net/join", url.Values{
		"csrf":         {sweepExtractCSRF(joinHTML)},
		"display_name": {"Canary Peer Bob"},
	})
	if stCode != http.StatusOK || strings.Contains(joinURL, "/join") {
		t.Fatalf("peer join failed: %d %s", stCode, joinURL)
	}
	// Peer creates an API token for accepting trades.
	_, hdrPeerMe, _ := peerBrowser.apiDo(t, http.MethodGet, "/api/v1/me", nil, "", true)
	stPeerTok, _, peerTokJSON := peerBrowser.apiDo(t, http.MethodPost, "/api/v1/tokens", map[string]string{
		"X-CSRF-Token": hdrPeerMe.Get("X-CSRF-Token"),
	}, `{"name":"peer-tok","scopes":["read","write"]}`, false)
	if stPeerTok != http.StatusCreated {
		t.Fatalf("create peer token: %d %s", stPeerTok, peerTokJSON)
	}
	var peerTokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(peerTokJSON, &peerTokResp); err != nil {
		t.Fatal(err)
	}
	peerToken := peerTokResp.Token

	// 2. Register target member, log in (capture session cookie), join network, enroll MFA + recovery codes.
	memberBrowser, canarySessionCookie1 := registerAndLogin(canaryMemberEmail, canaryMemberPW)
	defer collect(memberBrowser)
	_, _, memJoinHTML := memberBrowser.webGet(t, "/n/canary-net/join")
	stCode, _, memJoinBody, memJoinURL := memberBrowser.webPost(t, "/n/canary-net/join", url.Values{
		"csrf":         {sweepExtractCSRF(memJoinHTML)},
		"display_name": {canaryMemberDisplayName},
	})
	if stCode != http.StatusOK || strings.Contains(memJoinURL, "/join") {
		t.Fatalf("member join failed: %d %s %s", stCode, memJoinURL, memJoinBody)
	}

	// Enroll TOTP MFA through web UI -> capture raw TOTP secret + 10 recovery codes.
	_, _, enrolPage1 := memberBrowser.webGet(t, "/account/security/mfa/enrol")
	stCode, _, enrolPage2, _ := memberBrowser.webPost(t, "/account/security/mfa/enrol", url.Values{
		"csrf":     {sweepExtractCSRF(enrolPage1)},
		"password": {canaryMemberPW},
	})
	if stCode != http.StatusOK {
		t.Fatalf("mfa enrol step 1: %d", stCode)
	}
	secMatch := regexp.MustCompile(`<code>([A-Z2-7]{32})</code>`).FindStringSubmatch(enrolPage2)
	if secMatch == nil {
		t.Fatalf("could not capture TOTP secret from enrol page")
	}
	canaryTOTPRawSecret := secMatch[1]
	// Clear enrolPage2 from response scan? Note enrol intentionally shows the secret ONCE upon setup;
	// check subsequent responses never contain it by testing from here onward in non-enrol flows.
	stCode, _, confirmBody, _ := memberBrowser.webPost(t, "/account/security/mfa/enrol/confirm", url.Values{
		"csrf":     {sweepExtractCSRF(enrolPage2)},
		"password": {canaryMemberPW},
		"code":     {sweepTOTP(t, canaryTOTPRawSecret, time.Now())},
	})
	if stCode != http.StatusOK {
		t.Fatalf("mfa enrol confirm failed: %d %s", stCode, confirmBody)
	}
	codeMatches := regexp.MustCompile(`<code>([A-Z2-7]{5}-[A-Z2-7]{5})</code>`).FindAllStringSubmatch(confirmBody, -1)
	if len(codeMatches) != 10 {
		t.Fatalf("expected 10 recovery codes, got %d", len(codeMatches))
	}
	var canaryRecoveryCodes []string
	for _, m := range codeMatches {
		canaryRecoveryCodes = append(canaryRecoveryCodes, m[1])
	}
	canaryRecoveryCode := canaryRecoveryCodes[0]

	// Sign in cleanly on a second browser using login + recovery code (proving recovery code verification).
	mfaBrowser := newBrowser()
	defer collect(mfaBrowser)
	_, _, mfaLoginForm := mfaBrowser.webGet(t, "/login")
	stCode, _, mfaStepBody, mfaStepURL := mfaBrowser.webPost(t, "/login", url.Values{
		"csrf":     {sweepExtractCSRF(mfaLoginForm)},
		"login":    {canaryMemberEmail},
		"password": {canaryMemberPW},
	})
	if stCode != http.StatusOK || !strings.Contains(mfaStepBody, `name="challenge"`) {
		t.Fatalf("MFA login step failed: %d %s", stCode, mfaStepURL)
	}
	chalMatch := regexp.MustCompile(`name="challenge" value="([^"]+)"`).FindStringSubmatch(mfaStepBody)
	if chalMatch == nil {
		t.Fatalf("missing MFA challenge token")
	}
	stCode, _, mfaDoneBody, mfaDoneURL := mfaBrowser.webPost(t, "/login/mfa", url.Values{
		"csrf":      {sweepExtractCSRF(mfaStepBody)},
		"challenge": {chalMatch[1]},
		"code":      {canaryRecoveryCode},
	})
	if stCode != http.StatusOK || mfaDoneURL == "/login/mfa" {
		t.Fatalf("MFA recovery code login failed: %d %s %s", stCode, mfaDoneURL, mfaDoneBody)
	}
	u, _ := url.Parse(srv.URL)
	var canarySessionCookie2 string
	for _, c := range mfaBrowser.client.Jar.Cookies(u) {
		if strings.Contains(c.Name, "session") {
			canarySessionCookie2 = c.Value
		}
	}
	if canarySessionCookie2 == "" {
		t.Fatal("missing session cookie 2")
	}

	// 3. Create member API bearer token via POST /api/v1/tokens (capture token once, exclude setup response body from post-issuance response sweep).
	_, hdrMemMe, _ := mfaBrowser.apiDo(t, http.MethodGet, "/api/v1/me", nil, "", true)
	stTok, _, memTokJSON := mfaBrowser.apiDo(t, http.MethodPost, "/api/v1/tokens", map[string]string{
		"X-CSRF-Token": hdrMemMe.Get("X-CSRF-Token"),
	}, `{"name":"member-canary-tok","scopes":["read","write"]}`, false)
	if stTok != http.StatusCreated {
		t.Fatalf("create member API token: %d %s", stTok, memTokJSON)
	}
	var memTokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(memTokJSON, &memTokResp); err != nil {
		t.Fatal(err)
	}
	canaryAPIBearerToken := memTokResp.Token

	// Record post-issuance responses only for secret scanning (all endpoints below must never return secrets).
	postSecretResponses := &sweepRecorder{client: newBrowser().client, baseURL: srv.URL}
	defer collect(postSecretResponses)

	// Look up Bob's member ID.
	stList, _, memsJSON := postSecretResponses.apiDo(t, http.MethodGet, "/api/v1/members", map[string]string{
		"Authorization": "Bearer " + canaryAPIBearerToken,
	}, "", true)
	if stList != http.StatusOK {
		t.Fatalf("list members: %d %s", stList, memsJSON)
	}
	var memsPage struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(memsJSON, &memsPage); err != nil {
		t.Fatal(err)
	}
	var bobMemberID, targetMemberID string
	for _, m := range memsPage.Data {
		if m.DisplayName == "Canary Peer Bob" {
			bobMemberID = m.ID
		}
		if m.DisplayName == canaryMemberDisplayName {
			targetMemberID = m.ID
		}
	}
	if bobMemberID == "" || targetMemberID == "" {
		t.Fatalf("members not found: %+v", memsPage.Data)
	}

	// 4. Create listing, propose trade, accept trade, open dispute via API.
	stListCreate, _, _ := postSecretResponses.apiDo(t, http.MethodPost, "/api/v1/listings", map[string]string{
		"Authorization":   "Bearer " + canaryAPIBearerToken,
		"Idempotency-Key": "canary-listing-1",
	}, fmt.Sprintf(`{"kind":"offer","title":%q,"description":"canary desc","price_minor":"1500"}`, canaryMemberListingTitle), true)
	if stListCreate != http.StatusCreated {
		t.Fatalf("create listing: %d", stListCreate)
	}

	stProp, _, propJSON := postSecretResponses.apiDo(t, http.MethodPost, "/api/v1/transactions", map[string]string{
		"Authorization":   "Bearer " + canaryAPIBearerToken,
		"Idempotency-Key": "canary-prop-1",
	}, fmt.Sprintf(`{"counterparty_member_id":%q,"direction":"pay","amount_minor":"1000","description":%q}`, bobMemberID, canaryMemberMemo), true)
	if stProp != http.StatusCreated {
		t.Fatalf("propose tx: %d %s", stProp, propJSON)
	}
	var propResp struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(propJSON, &propResp); err != nil {
		t.Fatal(err)
	}

	stAcc, _, accJSON := postSecretResponses.apiDo(t, http.MethodPost, "/api/v1/transactions/"+propResp.ID+"/accept", map[string]string{
		"Authorization":   "Bearer " + peerToken,
		"Idempotency-Key": "canary-acc-1",
	}, `{}`, true)
	if stAcc != http.StatusOK {
		t.Fatalf("accept tx: %d %s", stAcc, accJSON)
	}

	stDisp, _, dispJSON := postSecretResponses.apiDo(t, http.MethodPost, "/api/v1/disputes", map[string]string{
		"Authorization":   "Bearer " + canaryAPIBearerToken,
		"Idempotency-Key": "canary-disp-1",
	}, fmt.Sprintf(`{"transaction_id":%q,"category":"quality","statement":%q}`, propResp.ID, canaryMemberStatement), true)
	if stDisp != http.StatusCreated {
		t.Fatalf("open dispute: %d %s", stDisp, dispJSON)
	}
	var dispResp struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(dispJSON, &dispResp); err != nil {
		t.Fatal(err)
	}

	// Reverse the trade cleanly as admin and resolve the dispute so target member can depart & be erased.
	adminSessTok := adminCookie
	_, hdrAdminMe, _ := adminBrowser.apiDo(t, http.MethodGet, "/api/v1/me", nil, "", true)
	_ = adminSessTok
	stAdminTok, _, adminTokJSON := adminBrowser.apiDo(t, http.MethodPost, "/api/v1/tokens", map[string]string{
		"X-CSRF-Token": hdrAdminMe.Get("X-CSRF-Token"),
	}, `{"name":"admin-tok","scopes":["read","write"]}`, false)
	if stAdminTok != http.StatusCreated {
		t.Fatalf("create admin token: %d %s", stAdminTok, adminTokJSON)
	}
	var adminTokResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(adminTokJSON, &adminTokResp)
	adminToken := adminTokResp.Token

	// Dismiss dispute via service as admin (or API resolve) and settle balance via service adjustment.
	var adminPerson domain.Person
	if err := st.DB().QueryRow(`SELECT person_id FROM members WHERE network_id=? AND id<>? AND id<>?`,
		netInfo.ID, targetMemberID, bobMemberID).Scan(&adminPerson.ID); err != nil {
		t.Fatalf("find admin person: %v", err)
	}
	adminActor := domain.Actor{PersonID: adminPerson.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	if _, err := svc.StartDisputeReview(ctx, adminActor, netInfo.ID, dispResp.ID); err != nil {
		t.Fatalf("StartDisputeReview: %v", err)
	}
	if _, err := svc.ResolveDispute(ctx, adminActor, netInfo.ID, service.ResolveInput{
		DisputeID:      dispResp.ID,
		Outcome:        domain.OutcomeDismissed,
		Rationale:      "resolved for closure",
		WaiveResponse:  true,
		WaiveReason:    "sweep waiver",
		IdempotencyKey: "canary-res-disp-1",
	}); err != nil {
		t.Fatalf("ResolveDispute: %v", err)
	}
	if _, err := svc.CreateAdjustment(ctx, adminActor, netInfo.ID, service.AdjustInput{
		MemberID:       targetMemberID,
		Amount:         1000,
		Direction:      service.AdjustCredit,
		Reason:         "settle canary balance",
		IdempotencyKey: "canary-settle-1",
	}); err != nil {
		t.Fatalf("settle balance: %v", err)
	}

	// 5. Trigger 400, 401, 403, 404, 422 HTTP error responses and check /metrics.
	if code, _, _ := postSecretResponses.apiDo(t, http.MethodPost, "/api/v1/transactions", map[string]string{
		"Authorization":   "Bearer " + canaryAPIBearerToken,
		"Idempotency-Key": "canary-bad-400",
	}, `{not-json`, true); code != http.StatusBadRequest {
		t.Fatalf("400 status=%d", code)
	}
	if code, _, _ := postSecretResponses.apiDo(t, http.MethodGet, "/api/v1/accounts/me", map[string]string{
		"Authorization": "Bearer " + canaryBadTokenAttempt,
	}, "", true); code != http.StatusUnauthorized {
		t.Fatalf("401 status=%d", code)
	}
	_, _, failLoginHTML := newBrowser().webGet(t, "/login")
	_, _, _, _ = postSecretResponses.webPost(t, "/login", url.Values{
		"csrf":     {sweepExtractCSRF(failLoginHTML)},
		"login":    {canaryMemberEmail},
		"password": {canaryBadPWAttempt},
	})
	if code, _, _ := postSecretResponses.apiDo(t, http.MethodGet, "/api/v1/admin/members", map[string]string{
		"Authorization": "Bearer " + canaryAPIBearerToken,
	}, "", true); code != http.StatusForbidden {
		t.Fatalf("403 status=%d", code)
	}
	if code, _, _ := postSecretResponses.apiDo(t, http.MethodGet, "/api/v1/transactions/018f0000-0000-7000-8000-000000000099", map[string]string{
		"Authorization": "Bearer " + canaryAPIBearerToken,
	}, "", true); code != http.StatusNotFound {
		t.Fatalf("404 status=%d", code)
	}
	if code, _, _ := postSecretResponses.apiDo(t, http.MethodPost, "/api/v1/transactions", map[string]string{
		"Authorization":   "Bearer " + canaryAPIBearerToken,
		"Idempotency-Key": "canary-bad-422",
	}, fmt.Sprintf(`{"counterparty_member_id":%q,"direction":"pay","amount_minor":"-10"}`, bobMemberID), true); code != http.StatusUnprocessableEntity {
		t.Fatalf("422 status=%d", code)
	}

	mStatus, _, metricsBody := postSecretResponses.apiDo(t, http.MethodGet, "/metrics", map[string]string{
		"Authorization": "Bearer " + canaryMetricsToken,
	}, "", true)
	if mStatus != http.StatusOK || len(metricsBody) == 0 {
		t.Fatalf("/metrics failed: status=%d len=%d", mStatus, len(metricsBody))
	}

	// 6. Depart & erase target member (SEC-018), checkpoint WAL, write one post-erasure transaction so WAL is live.
	var targetPersonID string
	if err := st.DB().QueryRow(`SELECT person_id FROM members WHERE id=?`, targetMemberID).Scan(&targetPersonID); err != nil {
		t.Fatal(err)
	}
	targetActor := domain.Actor{PersonID: targetPersonID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	if _, err := svc.DepartMember(ctx, targetActor, netInfo.ID, service.DepartInput{Reason: "leaving"}); err != nil {
		t.Fatalf("DepartMember: %v", err)
	}
	if _, err := svc.AnonymiseMember(ctx, domain.SystemActor("canary-erasure"), netInfo.ID, targetMemberID, "erasure request"); err != nil {
		t.Fatalf("AnonymiseMember: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatalf("wal_checkpoint: %v", err)
	}
	// Write a post-erasure audit-producing adjustment so -wal has active post-erasure frames too.
	if _, err := svc.CreateAdjustment(ctx, adminActor, netInfo.ID, service.AdjustInput{
		MemberID:       bobMemberID,
		Amount:         50,
		Direction:      service.AdjustCredit,
		Reason:         "post-erasure wal check",
		IdempotencyKey: "canary-post-erasure-1",
	}); err != nil {
		t.Fatalf("post-erasure adjustment: %v", err)
	}

	// 7. Encrypted backup + audit anchor via CLI.
	t.Setenv("CIRCULA_BACKUP_KEY", canaryBackupKey)
	t.Setenv("CIRCULA_AUDIT_ANCHOR_KEY", canaryAuditAnchorKey)
	if code, out, errOut := runCLI("backup",
		"-database", dbPath,
		"-backup-dir", backupDir,
		"-backup-encryption-key-file", encKeyFile,
		"-audit-anchor-with-backups=true",
		backupDir,
	); code != exitOK {
		t.Fatalf("backup CLI failed (%d): %s\n%s", code, out, errOut)
	}
	_ = adminToken
	_ = peerToken

	// Build canary lists.
	secretCanaries := []string{
		canarySetupSecret,
		canaryMetricsToken,
		canaryBackupKey,
		canaryMFASecret,
		canaryBackupEncKey,
		canaryAuditAnchorKey,
		canaryAdminPW,
		canaryPeerPW,
		canaryMemberPW,
		canarySessionCookie1,
		canarySessionCookie2,
		peerCookie,
		adminCookie,
		canaryAPIBearerToken,
		peerToken,
		adminToken,
		canaryTOTPRawSecret,
		canaryBadPWAttempt,
		canaryBadTokenAttempt,
	}
	secretCanaries = append(secretCanaries, canaryRecoveryCodes...)
	for _, rc := range canaryRecoveryCodes {
		secretCanaries = append(secretCanaries, strings.ToLower(strings.ReplaceAll(rc, "-", "")))
	}

	erasedPIICanaries := []string{
		canaryMemberEmail,
		canaryMemberDisplayName,
		canaryMemberListingTitle,
		canaryMemberMemo,
		canaryMemberStatement,
	}
	allLeakCanaries := append(append([]string(nil), secretCanaries...), erasedPIICanaries...)

	assertZeroCanaries := func(surface string, data []byte, canaries []string) {
		t.Helper()
		lower := bytes.ToLower(data)
		for _, c := range canaries {
			if c == "" {
				continue
			}
			if bytes.Contains(data, []byte(c)) || bytes.Contains(lower, bytes.ToLower([]byte(c))) {
				t.Errorf("CANARY LEAK on surface %s: found %q", surface, c)
			}
		}
	}

	// Surface 1: SQLite DB bytes AND -wal file bytes.
	dbBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db: %v", err)
	}
	assertZeroCanaries("sqlite_db", dbBytes, allLeakCanaries)
	walBytes, err := os.ReadFile(dbPath + "-wal")
	if err != nil || len(walBytes) == 0 {
		t.Fatalf("expected non-empty -wal file for scanning (err=%v len=%d)", err, len(walBytes))
	}
	assertZeroCanaries("sqlite_wal", walBytes, allLeakCanaries)

	// Surface 2: Audit events table & audit export.
	var auditDump bytes.Buffer
	audits, err := svc.ListAudit(ctx, domain.SystemActor("sweep"), netInfo.ID, service.AuditQuery{Limit: 500})
	if err != nil || len(audits) == 0 {
		t.Fatalf("ListAudit: len=%d err=%v", len(audits), err)
	}
	for _, a := range audits {
		b, _ := json.Marshal(a)
		auditDump.Write(b)
	}
	assertZeroCanaries("audit_events_table", auditDump.Bytes(), allLeakCanaries)

	// Surface 3: Structured JSON server logs (must have emitted JSON logs, containing zero secrets/tokens/passwords/emails).
	rawLogs := logBuf.Bytes()
	if len(rawLogs) == 0 {
		t.Fatal("expected structured JSON server logs to be non-empty")
	}
	logCanaries := append(append([]string(nil), secretCanaries...), canaryAdminEmail, canaryPeerEmail, canaryMemberEmail, canaryMemberDisplayName)
	assertZeroCanaries("structured_json_logs", rawLogs, logCanaries)

	// Surface 4: HTTP responses & error diagnostics (never leak secrets or internal Go stack traces/paths).
	// Post-issuance HTTP responses + error responses must contain zero secret canaries and zero stack traces.
	var respBuf strings.Builder
	for _, s := range postSecretResponses.responses {
		respBuf.WriteString(s)
		respBuf.WriteByte('\n')
	}
	respBytes := []byte(respBuf.String())
	assertZeroCanaries("http_responses_and_errors", respBytes, secretCanaries)
	for _, diag := range []string{"goroutine ", "runtime/debug", ".go:", "/home/antigravity"} {
		if bytes.Contains(respBytes, []byte(diag)) {
			t.Errorf("HTTP response leaked internal diagnostic %q", diag)
		}
	}

	// Surface 5: /metrics endpoint output.
	metricsCanaries := append(append([]string(nil), secretCanaries...), canaryAdminEmail, canaryPeerEmail, canaryMemberEmail, canaryMemberDisplayName)
	assertZeroCanaries("metrics_endpoint", metricsBody, metricsCanaries)

	// Surface 6: Backup manifest JSON, anchor JSON, & encrypted .db.enc ciphertext.
	manifests, err := filepath.Glob(filepath.Join(backupDir, "*.manifest.json"))
	if err != nil || len(manifests) == 0 {
		t.Fatalf("no backup manifest written in %s (err=%v)", backupDir, err)
	}
	for _, mp := range manifests {
		mb, err := os.ReadFile(mp)
		if err != nil {
			t.Fatal(err)
		}
		assertZeroCanaries("backup_manifest:"+filepath.Base(mp), mb, allLeakCanaries)
	}
	if anchors, err := filepath.Glob(filepath.Join(backupDir, "*.anchor.json")); err == nil {
		for _, ap := range anchors {
			ab, err := os.ReadFile(ap)
			if err != nil {
				t.Fatal(err)
			}
			assertZeroCanaries("backup_anchor:"+filepath.Base(ap), ab, allLeakCanaries)
		}
	}
	encFiles, err := filepath.Glob(filepath.Join(backupDir, "*.db.enc"))
	if err != nil || len(encFiles) == 0 {
		t.Fatalf("no encrypted backup .db.enc written in %s (err=%v)", backupDir, err)
	}
	for _, ep := range encFiles {
		eb, err := os.ReadFile(ep)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(eb, []byte("SQLite format 3")) {
			t.Errorf("encrypted backup %s leaked plaintext SQLite header", ep)
		}
		assertZeroCanaries("backup_ciphertext:"+filepath.Base(ep), eb, append(allLeakCanaries, canaryAdminEmail, canaryPeerEmail))
	}

	// Surface 7: Post-erasure export archives (full, audit, ledger, members) in both formats.
	for _, scope := range []service.ExportScope{service.ExportFull, service.ExportAudit, service.ExportLedger, service.ExportMembers} {
		for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
			var zbuf bytes.Buffer
			zs := service.NewZipSink(&zbuf)
			if _, err := svc.Export(ctx, domain.SystemActor("sweep-export"), netInfo.ID, scope, format, zs); err != nil {
				t.Fatalf("export %s/%s: %v", scope, format, err)
			}
			if err := zs.Close(); err != nil {
				t.Fatal(err)
			}
			zr, err := zip.NewReader(bytes.NewReader(zbuf.Bytes()), int64(zbuf.Len()))
			if err != nil {
				t.Fatal(err)
			}
			for _, zf := range zr.File {
				rc, err := zf.Open()
				if err != nil {
					t.Fatal(err)
				}
				entryBytes, err := io.ReadAll(rc)
				_ = rc.Close()
				if err != nil {
					t.Fatal(err)
				}
				assertZeroCanaries(fmt.Sprintf("export_%s_%s_%s", scope, format, zf.Name), entryBytes, allLeakCanaries)
			}
		}
	}
}
