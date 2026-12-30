package web

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func init() {
	sec004Reviewed["GET /n/{slug}/privacy/disclosure"] = sec004Route{Why: "read-only selective disclosure export builder and delayed activity summary"}
	sec004Reviewed["GET /n/{slug}/privacy/messages"] = sec004Route{Why: "read-only forward-secret encrypted message inbox and compose form"}
}

type agTestPrivacyBridge struct {
	db       *sql.DB
	signer   *disclosure.BundleSigner
	scopeKey []byte
}

func newAGTestPrivacyBridge(t *testing.T, db *sql.DB) *agTestPrivacyBridge {
	t.Helper()
	signSeed := make([]byte, ed25519.SeedSize)
	scopeKey := make([]byte, disclosure.MinScopeKeySize)
	for i := range signSeed {
		signSeed[i] = byte(0x31 + i)
		scopeKey[i] = byte(0x61 + i)
	}
	signer, err := disclosure.NewBundleSigner("circula-test-issuer", signSeed)
	if err != nil {
		t.Fatalf("new bundle signer: %v", err)
	}
	t.Cleanup(func() {
		signer.Close()
		clear(scopeKey)
	})
	return &agTestPrivacyBridge{
		db:       db,
		signer:   signer,
		scopeKey: scopeKey,
	}
}

func (b *agTestPrivacyBridge) DisclosureIssuerInfo() (string, string) {
	return b.signer.IssuerID(), b.signer.PublicKeyHex()
}

func (b *agTestPrivacyBridge) ExportDisclosure(ctx context.Context, req privacyapp.SelectiveExportRequest, now time.Time) (*privacyapp.SelectiveExportResult, error) {
	if len(req.ScopeKey) == 0 {
		sc := make([]byte, len(b.scopeKey))
		copy(sc, b.scopeKey)
		defer clear(sc)
		req.ScopeKey = sc
	}
	return privacyapp.ExportSelectiveDisclosure(ctx, b.db, req, b.signer, now)
}

func (b *agTestPrivacyBridge) DelayedSummary(ctx context.Context, networkID string, now time.Time) (*privacyapp.PrivacyPreservingNetworkSummary, error) {
	return privacyapp.BuildPrivacyPreservingNetworkSummary(ctx, b.db, networkID, privacyapp.DelayedSummaryOptions{
		DelayWindow: 24 * time.Hour,
		MinCohort:   privacyapp.DefaultMinCohort,
	}, now)
}

func (b *agTestPrivacyBridge) SendMessage(ctx context.Context, req privacyapp.SendMessageRequest, now time.Time) (*privacyapp.EncryptedMessage, error) {
	return privacyapp.SendEncryptedMessage(ctx, b.db, req, now)
}

func (b *agTestPrivacyBridge) ListMessages(ctx context.Context, networkID, recipientMemberID string, now time.Time) ([]privacyapp.EncryptedMessage, error) {
	return privacyapp.ListEncryptedMessagesForRecipient(ctx, b.db, networkID, recipientMemberID, now)
}

func (b *agTestPrivacyBridge) DecryptMessage(msg privacyapp.EncryptedMessage, recipientPriv *ecdh.PrivateKey, now time.Time) ([]byte, error) {
	return privacyapp.DecryptEncryptedMessage(&msg, recipientPriv, now)
}

func (b *agTestPrivacyBridge) PurgeExpiredMessages(ctx context.Context, now time.Time) (int64, error) {
	return privacyapp.PurgeExpiredMessages(ctx, b.db, now)
}

// newWorldWithPrivacy wires a real SQLite-backed privacyapp bridge into the test web server.
func newWorldWithPrivacy(t *testing.T) (*world, *agTestPrivacyBridge) {
	t.Helper()
	var bridge *agTestPrivacyBridge
	env := testutil.NewEnvConfig(t, nil, nil)
	w := &world{env: env}
	w.admin = env.Person("admin@example.org")
	w.net, w.adminM = env.Network(w.admin, "town", nil)
	w.alice, w.aliceM = env.Member(w.admin, w.net, "alice@example.org")
	w.bob, w.bobM = env.Member(w.admin, w.net, "bob@example.org")
	bridge = newAGTestPrivacyBridge(t, env.Store.DB())
	opts := Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
		Clock:   env.Clock,
		Privacy: bridge,
	}
	w.srv = httptest.NewServer(NewHandlerWith(env.Svc, opts))
	t.Cleanup(w.srv.Close)
	return w, bridge
}

// TestAGPrivacyNilBridgeDegradesCleanly verifies that when Options.Privacy is
// nil, every GET route returns 200 OK with an accessible notice and every POST
// route returns 503 Service Unavailable (while CSRF protection remains active).
func TestAGPrivacyNilBridgeDegradesCleanly(t *testing.T) {
	w := newWorld(t)
	b := w.base()

	alice := w.browser(t)
	alice.login("alice@example.org")

	disc := alice.get(b + "/privacy/disclosure")
	if disc.Status != http.StatusOK {
		t.Fatalf("GET disclosure with nil bridge: status = %d, want 200", disc.Status)
	}
	checkPage(t, "disclosure nil bridge", disc)
	if probs := ux027CheckDisabledControls(disc.Body); len(probs) > 0 {
		t.Errorf("disclosure nil bridge disabled controls: %v", probs)
	}
	alice.mustContain(disc, "not configured on this server")

	msgs := alice.get(b + "/privacy/messages")
	if msgs.Status != http.StatusOK {
		t.Fatalf("GET messages with nil bridge: status = %d, want 200", msgs.Status)
	}
	checkPage(t, "messages nil bridge", msgs)
	if probs := ux027CheckDisabledControls(msgs.Body); len(probs) > 0 {
		t.Errorf("messages nil bridge disabled controls: %v", probs)
	}
	alice.mustContain(msgs, "not configured on this server")

	for _, path := range []string{
		b + "/privacy/disclosure",
		b + "/privacy/messages/keygen",
		b + "/privacy/messages/send",
		b + "/privacy/messages/decrypt",
		b + "/privacy/messages/purge",
	} {
		// Missing CSRF token must be refused 403 before reaching the handler.
		noCSRF := alice.post(path, nil, url.Values{})
		if noCSRF.Status != http.StatusForbidden {
			t.Errorf("POST %s without CSRF: status = %d, want 403", path, noCSRF.Status)
		}
		// Valid CSRF token with nil bridge returns 503.
		res := alice.post(path, disc, url.Values{})
		if res.Status != http.StatusServiceUnavailable {
			t.Errorf("POST %s with nil bridge: status = %d, want 503", path, res.Status)
		}
	}
}

// TestAGPrivacySelectiveDisclosureAndDelayedSummary verifies:
//   - GET /n/{slug}/privacy/disclosure is strictly read-only and accessible,
//   - Delayed activity summary enforces cohort suppression (<5) and 24h delay (>=5),
//   - Selective disclosure enforces consent, audience, allowlist, and denylist,
//   - Downloaded JSON bundle verifies offline via privacyapp.VerifySelectiveDisclosureBundle,
//   - Pairwise pseudonyms differ across audiences (unlinkability),
//   - Break-glass sessions are unconditionally denied with 403 Forbidden.
func TestAGPrivacySelectiveDisclosureAndDelayedSummary(t *testing.T) {
	w, bridge := newWorldWithPrivacy(t)
	b := w.base()
	db := w.env.Store.DB()

	// Seed a completed trade between Alice and Bob.
	tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 450)

	alice := w.browser(t)
	alice.login("alice@example.org")

	// 1. GET disclosure is strictly read-only (snapshot unchanged) and shows cohort suppression (3 active members < 5).
	snapBefore := sec004Snapshot(t, db)
	w.env.Clock.Advance(time.Minute)
	disc := alice.get(b + "/privacy/disclosure")
	snapAfter := sec004Snapshot(t, db)
	if disc.Status != http.StatusOK {
		t.Fatalf("GET disclosure status = %d, want 200", disc.Status)
	}
	if d := snapBefore.diff(snapAfter); len(d) != 0 {
		t.Fatalf("GET disclosure modified SQLite: %v", d)
	}
	checkPage(t, "disclosure suppressed", disc)
	if probs := ux027CheckDisabledControls(disc.Body); len(probs) > 0 {
		t.Errorf("disclosure page disabled controls: %v", probs)
	}
	alice.mustContain(disc, "Selective Disclosure Export Builder", "Delayed Activity Summary", "Suppressed", "circula-test-issuer", bridge.signer.PublicKeyHex())

	// 2. Add 3 more active members (total 6 >= 5) and advance 25h so delayed trade becomes visible.
	w.env.Member(w.admin, w.net, "carol@example.org")
	w.env.Member(w.admin, w.net, "dave@example.org")
	w.env.Member(w.admin, w.net, "erin@example.org")
	w.env.Clock.Advance(25 * time.Hour)

	discUnsupp := alice.get(b + "/privacy/disclosure")
	if discUnsupp.Status != http.StatusOK {
		t.Fatalf("GET disclosure (unsuppressed) status = %d, want 200", discUnsupp.Status)
	}
	checkPage(t, "disclosure unsuppressed", discUnsupp)
	alice.mustContain(discUnsupp, "Aggregate metrics available", "Verified (net sum is zero)")

	// 3. Missing consent must fail closed (422) and write zero audit rows.
	noConsent := alice.post(b+"/privacy/disclosure", discUnsupp, url.Values{
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"credit-union-audit-2026"},
		"fields":   {"pseudonym", "balance", "effective_limit"},
	})
	if noConsent.Status != http.StatusUnprocessableEntity {
		t.Fatalf("POST without consent: status = %d, want 422", noConsent.Status)
	}
	checkPage(t, "disclosure missing consent", noConsent)
	alice.mustContain(noConsent, "Confirm explicit authorization")
	if cnt := countDisclosureAuditRows(t, db); cnt != 0 {
		t.Fatalf("missing consent wrote %d disclosure_audit_log rows, want 0", cnt)
	}

	// 4. Forbidden field (email) must be rejected (422).
	forbidden := alice.post(b+"/privacy/disclosure", discUnsupp, url.Values{
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"credit-union-audit-2026"},
		"fields":   {"balance", "email"},
		"consent":  {"1"},
	})
	if forbidden.Status != http.StatusUnprocessableEntity {
		t.Fatalf("POST forbidden field: status = %d, want 422", forbidden.Status)
	}
	checkPage(t, "disclosure forbidden field", forbidden)
	alice.mustContain(forbidden, "unconditionally prohibited")

	// 5. Field outside purpose allowlist must be rejected (422).
	wrongField := alice.post(b+"/privacy/disclosure", discUnsupp, url.Values{
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"credit-union-audit-2026"},
		"fields":   {"amount"},
		"consent":  {"1"},
	})
	if wrongField.Status != http.StatusUnprocessableEntity {
		t.Fatalf("POST non-allowlisted field: status = %d, want 422", wrongField.Status)
	}
	checkPage(t, "disclosure wrong field", wrongField)

	// 6. Valid balance_attestation export returns downloadable JSON that verifies offline.
	export := alice.post(b+"/privacy/disclosure", discUnsupp, url.Values{
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"credit-union-audit-2026"},
		"fields":   {"pseudonym", "balance", "effective_limit"},
		"consent":  {"1"},
	})
	if export.Status != http.StatusOK {
		t.Fatalf("POST valid disclosure: status = %d, body = %s", export.Status, snippet(export.Body))
	}
	if ct := export.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json; charset=utf-8", ct)
	}
	if cd := export.Header.Get("Content-Disposition"); cd != `attachment; filename="circula-disclosure.json"` {
		t.Errorf("Content-Disposition = %q, want attachment filename", cd)
	}
	if cc := export.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	if xcto := export.Header.Get("X-Content-Type-Options"); xcto != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", xcto)
	}

	var bundle1 disclosure.DisclosureBundle
	dec := json.NewDecoder(bytes.NewReader([]byte(export.Body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bundle1); err != nil {
		t.Fatalf("decode exported disclosure JSON: %v", err)
	}
	if bundle1.SchemaVersion != disclosure.ProtocolVersionV1 {
		t.Errorf("SchemaVersion = %q, want %q", bundle1.SchemaVersion, disclosure.ProtocolVersionV1)
	}
	if len(bundle1.DisclosedFields) != 3 {
		t.Fatalf("disclosed field count = %d, want 3", len(bundle1.DisclosedFields))
	}
	// Ensure zero raw PII leaked into downloaded JSON.
	for _, leak := range []string{"alice@example.org", w.aliceM.ID, w.net.ID} {
		if strings.Contains(export.Body, leak) {
			t.Errorf("exported disclosure bundle leaked %q", leak)
		}
	}
	if err := privacyapp.VerifySelectiveDisclosureBundle(&bundle1, privacyapp.VerifyExportOptions{
		ExpectedPurpose:             disclosure.PurposeBalanceAttestation,
		ExpectedAudience:            "credit-union-audit-2026",
		ExpectedNetworkCommitmentID: bundle1.NetworkCommitmentID,
		ExpectedIssuerID:            bridge.signer.IssuerID(),
		PublicKey:                   bridge.signer.PublicKey(),
	}, w.env.Clock.Now()); err != nil {
		t.Fatalf("VerifySelectiveDisclosureBundle failed: %v", err)
	}

	// 7. Export for a different audience yields a distinct pairwise pseudonym (unlinkable).
	export2 := alice.post(b+"/privacy/disclosure", discUnsupp, url.Values{
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"housing-coop-2026"},
		"fields":   {"pseudonym", "balance"},
		"consent":  {"1"},
	})
	if export2.Status != http.StatusOK {
		t.Fatalf("POST second audience disclosure: status = %d", export2.Status)
	}
	var bundle2 disclosure.DisclosureBundle
	if err := json.Unmarshal([]byte(export2.Body), &bundle2); err != nil {
		t.Fatalf("decode second bundle: %v", err)
	}
	p1, p2 := disclosedValue(&bundle1, "pseudonym"), disclosedValue(&bundle2, "pseudonym")
	if p1 == "" || p2 == "" || p1 == p2 {
		t.Fatalf("expected distinct audience-scoped pseudonyms, got %q and %q", p1, p2)
	}

	// 8. Valid single_trade_proof export verifies offline.
	tradeExport := alice.post(b+"/privacy/disclosure", discUnsupp, url.Values{
		"purpose":  {string(disclosure.PurposeSingleTradeProof)},
		"audience": {"tax-auditor-2026"},
		"fields":   {"trade_ref", "amount", "status"},
		"trade_id": {tx.ID},
		"consent":  {"1"},
	})
	if tradeExport.Status != http.StatusOK {
		t.Fatalf("POST single_trade_proof: status = %d, body = %s", tradeExport.Status, snippet(tradeExport.Body))
	}
	var tradeBundle disclosure.DisclosureBundle
	if err := json.Unmarshal([]byte(tradeExport.Body), &tradeBundle); err != nil {
		t.Fatalf("decode trade bundle: %v", err)
	}
	if err := privacyapp.VerifySelectiveDisclosureBundle(&tradeBundle, privacyapp.VerifyExportOptions{
		ExpectedPurpose:             disclosure.PurposeSingleTradeProof,
		ExpectedAudience:            "tax-auditor-2026",
		ExpectedNetworkCommitmentID: tradeBundle.NetworkCommitmentID,
		ExpectedIssuerID:            bridge.signer.IssuerID(),
		PublicKey:                   bridge.signer.PublicKey(),
	}, w.env.Clock.Now()); err != nil {
		t.Fatalf("VerifySelectiveDisclosureBundle (trade) failed: %v", err)
	}

	// 9. Break-glass session is UNCONDITIONALLY denied (403 Forbidden).
	beforeBGCount := countDisclosureAuditRows(t, db)
	bg := testutil.Must(w.env.Svc.OpenBreakGlass(w.env.Ctx, domain.SystemActor("bg-privacy-test"), service.OpenBreakGlassInput{
		Network:        w.net.Slug,
		Operator:       "Olga Operator",
		SecondOperator: "Sam Second",
		Reason:         "emergency incident test",
		TTL:            time.Hour,
	}))
	testutil.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, domain.SystemActor("bg-privacy-test"), service.GrantBreakGlassInput{
		Network:   w.net.Slug,
		SessionID: bg.ID,
		Login:     "alice@example.org",
		Reason:    "verify break-glass disclosure refusal",
	}))

	// GET still renders 200 with clear break-glass notice and zero disabled controls.
	bgGet := alice.get(b + "/privacy/disclosure")
	if bgGet.Status != http.StatusOK {
		t.Fatalf("GET disclosure during break-glass: status = %d, want 200", bgGet.Status)
	}
	checkPage(t, "disclosure break-glass notice", bgGet)
	if probs := ux027CheckDisabledControls(bgGet.Body); len(probs) > 0 {
		t.Errorf("disclosure break-glass disabled controls: %v", probs)
	}
	alice.mustContain(bgGet, "Break-glass session active")

	bgPost := alice.post(b+"/privacy/disclosure", bgGet, url.Values{
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"credit-union-audit-2026"},
		"fields":   {"pseudonym", "balance"},
		"consent":  {"1"},
	})
	if bgPost.Status != http.StatusForbidden {
		t.Fatalf("POST disclosure during break-glass (alice): status = %d, want 403", bgPost.Status)
	}
	if afterBGCount := countDisclosureAuditRows(t, db); afterBGCount != beforeBGCount {
		t.Fatalf("break-glass refusal wrote disclosure_audit_log rows: before=%d after=%d", beforeBGCount, afterBGCount)
	}
}

// TestAGPrivacyEphemeralMessagingFlow verifies end-to-end forward-secret
// messaging: read-only GET, zero-DB-write keygen, send encrypted with zero
// plaintext/key in SQLite, cross-member oracle refusal, wrong-key rejection,
// in-memory decryption (zero DB writes, key never echoed), suspended-member
// send refusal, and deterministic expiry + purge.
func TestAGPrivacyEphemeralMessagingFlow(t *testing.T) {
	w, _ := newWorldWithPrivacy(t)
	b := w.base()
	db := w.env.Store.DB()

	alice := w.browser(t)
	alice.login("alice@example.org")
	bob := w.browser(t)
	bob.login("bob@example.org")

	// 1. GET messages is strictly read-only and accessible.
	snapBefore := sec004Snapshot(t, db)
	w.env.Clock.Advance(time.Minute)
	bobPage := bob.get(b + "/privacy/messages")
	snapAfter := sec004Snapshot(t, db)
	if bobPage.Status != http.StatusOK {
		t.Fatalf("GET messages status = %d, want 200", bobPage.Status)
	}
	if d := snapBefore.diff(snapAfter); len(d) != 0 {
		t.Fatalf("GET messages modified SQLite: %v", d)
	}
	checkPage(t, "messages empty inbox", bobPage)
	if probs := ux027CheckDisabledControls(bobPage.Body); len(probs) > 0 {
		t.Errorf("messages empty disabled controls: %v", probs)
	}

	// 2. One-time X25519 keygen writes NOTHING to SQLite and sets Cache-Control: no-store.
	snapBeforeKeygen := sec004Snapshot(t, db)
	keygenResp := bob.post(b+"/privacy/messages/keygen", bobPage, url.Values{})
	snapAfterKeygen := sec004Snapshot(t, db)
	if keygenResp.Status != http.StatusOK {
		t.Fatalf("POST keygen status = %d, want 200", keygenResp.Status)
	}
	if cc := keygenResp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("keygen Cache-Control = %q, want no-store", cc)
	}
	if d := snapBeforeKeygen.diff(snapAfterKeygen); len(d) != 0 {
		t.Fatalf("POST keygen wrote to SQLite: %v", d)
	}
	checkPage(t, "messages keygen", keygenResp)

	hexKeys := extractHex64Codes(keygenResp.Body)
	if len(hexKeys) < 2 {
		t.Fatalf("expected public and private 64-hex keys on keygen page, found %d", len(hexKeys))
	}
	bobPubHex, bobPrivHex := hexKeys[0], hexKeys[1]

	// 3. Alice sends an encrypted message to Bob with 1h TTL.
	secretPlaintext := "Coordinate bicycle delivery at 15:00 near Cedar Park gate #42"
	alicePage := alice.get(b + "/privacy/messages")
	checkPage(t, "messages compose alice", alicePage)

	// Verify 303 See Other redirect without following first.
	noFollow := &http.Client{
		Jar: alice.c.Jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	sendVals := url.Values{
		"csrf":                 {alicePage.csrf()},
		"recipient_member_id":  {w.bobM.ID},
		"recipient_pubkey_hex": {bobPubHex},
		"plaintext":            {secretPlaintext},
		"ttl":                  {"1h"},
	}
	sendReq, err := http.NewRequest(http.MethodPost, alice.url+b+"/privacy/messages/send", strings.NewReader(sendVals.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	sendReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sendRawResp, err := noFollow.Do(sendReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = sendRawResp.Body.Close()
	if sendRawResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST send status = %d, want 303 See Other", sendRawResp.StatusCode)
	}
	if loc := sendRawResp.Header.Get("Location"); loc != b+"/privacy/messages" {
		t.Errorf("POST send Location = %q, want %q", loc, b+"/privacy/messages")
	}

	// Follow redirect to inspect flash confirmation (must contain message ID, NEVER plaintext).
	afterSend := alice.get(b + "/privacy/messages")
	checkPage(t, "messages after send flash", afterSend)
	alice.mustContain(afterSend, "Encrypted message sent (ID:")
	if strings.Contains(afterSend.Body, secretPlaintext) {
		t.Fatal("flash or page after send leaked plaintext")
	}

	// 4. Verify SQLite contains ZERO plaintext and ZERO recipient private keys across ALL tables.
	fullSnap := sec004Snapshot(t, db)
	for table, rows := range fullSnap {
		joined := strings.Join(rows, "\n")
		if strings.Contains(joined, secretPlaintext) || strings.Contains(joined, "Cedar Park") {
			t.Fatalf("SQLite table %q leaked message plaintext", table)
		}
		if strings.Contains(joined, bobPrivHex) {
			t.Fatalf("SQLite table %q persisted recipient private key", table)
		}
	}
	var msgID string
	if err := db.QueryRow(`SELECT id FROM encrypted_ephemeral_messages WHERE network_id = ? AND recipient_member_id = ?`, w.net.ID, w.bobM.ID).Scan(&msgID); err != nil {
		t.Fatalf("query stored envelope id: %v", err)
	}

	// 5. Bob's inbox lists the encrypted envelope (metadata + fingerprint only, NEVER plaintext).
	bobInbox := bob.get(b + "/privacy/messages")
	checkPage(t, "messages bob inbox", bobInbox)
	bob.mustContain(bobInbox, msgID, w.aliceM.DisplayName)
	if strings.Contains(bobInbox.Body, secretPlaintext) {
		t.Fatal("Bob's GET inbox leaked plaintext")
	}

	// 6. Cross-member oracle prevention: Alice cannot decrypt Bob's envelope even with Bob's key.
	aliceCross := alice.post(b+"/privacy/messages/decrypt", afterSend, url.Values{
		"message_id":      {msgID},
		"private_key_hex": {bobPrivHex},
	})
	if aliceCross.Status != http.StatusUnprocessableEntity {
		t.Fatalf("cross-member decrypt status = %d, want 422", aliceCross.Status)
	}
	if strings.Contains(aliceCross.Body, secretPlaintext) {
		t.Fatal("cross-member decrypt leaked plaintext")
	}
	if strings.Contains(aliceCross.Body, bobPrivHex) {
		t.Fatal("cross-member decrypt echoed private key back in HTML")
	}

	// 7. Wrong private key is rejected with clear authentication failure and never echoed.
	wrongKeyHex := strings.Repeat("5a", 32)
	wrongDec := bob.post(b+"/privacy/messages/decrypt", bobInbox, url.Values{
		"message_id":      {msgID},
		"private_key_hex": {wrongKeyHex},
	})
	if wrongDec.Status != http.StatusUnprocessableEntity {
		t.Fatalf("wrong-key decrypt status = %d, want 422", wrongDec.Status)
	}
	checkPage(t, "messages wrong key", wrongDec)
	bob.mustContain(wrongDec, "Decryption authentication failed")
	if strings.Contains(wrongDec.Body, secretPlaintext) {
		t.Fatal("wrong-key decrypt leaked plaintext")
	}
	if strings.Contains(wrongDec.Body, wrongKeyHex) {
		t.Fatal("wrong-key decrypt echoed private key back in HTML")
	}

	// 8. Bob decrypts in memory with his matching private key (zero DB writes, no-store, key never echoed).
	snapBeforeDec := sec004Snapshot(t, db)
	goodDec := bob.post(b+"/privacy/messages/decrypt", bobInbox, url.Values{
		"message_id":      {msgID},
		"private_key_hex": {bobPrivHex},
	})
	snapAfterDec := sec004Snapshot(t, db)
	if goodDec.Status != http.StatusOK {
		t.Fatalf("valid decrypt status = %d, want 200", goodDec.Status)
	}
	if cc := goodDec.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("decrypt Cache-Control = %q, want no-store", cc)
	}
	if d := snapBeforeDec.diff(snapAfterDec); len(d) != 0 {
		t.Fatalf("POST decrypt modified SQLite: %v", d)
	}
	checkPage(t, "messages decrypted", goodDec)
	bob.mustContain(goodDec, "Decrypted message", secretPlaintext)
	if strings.Contains(goodDec.Body, bobPrivHex) {
		t.Fatal("decrypt response echoed private key back in HTML")
	}

	// 9. Suspended member can view page (200, no disabled controls) but cannot send (403).
	_, carolM := w.env.Member(w.admin, w.net, "carol@example.org")
	if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, carolM.ID, "paused for check"); err != nil {
		t.Fatal(err)
	}
	carol := w.browser(t)
	carol.login("carol@example.org")
	carolGet := carol.get(b + "/privacy/messages")
	if carolGet.Status != http.StatusOK {
		t.Fatalf("suspended member GET messages status = %d, want 200", carolGet.Status)
	}
	checkPage(t, "messages suspended member", carolGet)
	if probs := ux027CheckDisabledControls(carolGet.Body); len(probs) > 0 {
		t.Errorf("suspended member messages disabled controls: %v", probs)
	}
	carolSend := carol.post(b+"/privacy/messages/send", carolGet, url.Values{
		"recipient_member_id":  {w.bobM.ID},
		"recipient_pubkey_hex": {bobPubHex},
		"plaintext":            {"should be forbidden"},
		"ttl":                  {"1h"},
	})
	if carolSend.Status != http.StatusForbidden {
		t.Fatalf("suspended member POST send status = %d, want 403", carolSend.Status)
	}

	// 10. Advance clock past 1h TTL -> message expires, hidden from inbox, purge deletes row.
	w.env.Clock.Advance(2 * time.Hour)
	bobAfterExp := bob.get(b + "/privacy/messages")
	if strings.Contains(bobAfterExp.Body, msgID) {
		t.Fatal("expired envelope still appeared in Bob's inbox")
	}
	if cnt := countEncryptedMessageRows(t, db); cnt != 1 {
		t.Fatalf("before purge expected 1 expired row in DB, got %d", cnt)
	}
	afterPurge := bob.post(b+"/privacy/messages/purge", bobAfterExp, url.Values{})
	if afterPurge.Status != http.StatusOK {
		t.Fatalf("POST purge status = %d, want 200", afterPurge.Status)
	}
	bob.mustContain(afterPurge, "Purged 1 expired encrypted message.")
	if cnt := countEncryptedMessageRows(t, db); cnt != 0 {
		t.Fatalf("after purge expected 0 rows in DB, got %d", cnt)
	}
}

func countDisclosureAuditRows(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM disclosure_audit_log`).Scan(&n); err != nil {
		t.Fatalf("count disclosure_audit_log: %v", err)
	}
	return n
}

func countEncryptedMessageRows(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM encrypted_ephemeral_messages`).Scan(&n); err != nil {
		t.Fatalf("count encrypted_ephemeral_messages: %v", err)
	}
	return n
}

func disclosedValue(bundle *disclosure.DisclosureBundle, name string) string {
	for _, f := range bundle.DisclosedFields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

var agHex64CodeRe = regexp.MustCompile(`<code>([0-9a-f]{64})</code>`)

func extractHex64Codes(body string) []string {
	matches := agHex64CodeRe.FindAllStringSubmatch(body, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}
