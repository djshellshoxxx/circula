package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/web"
)

func TestAGWebPrivacyBridgeEndToEnd(t *testing.T) {
	ctx := context.Background()
	dbPath, netID, memberID, fixedTime := seedCLIFixture(t)

	bridge := newPrivacyWebBridge(dbPath)
	defer bridge.Close()

	issuerID, pubHex := bridge.DisclosureIssuerInfo()
	pubKey, ok := bridge.IssuerPublicKey()
	if !ok || issuerID == "" || len(pubHex) != 64 {
		t.Fatalf("unexpected issuer info: ok=%v id=%q pubHex=%q", ok, issuerID, pubHex)
	}

	// 1. DelayedSummary opens SQLite strictly read-only and respects cohort suppression (2 < 5).
	sum, err := bridge.DelayedSummary(ctx, netID, fixedTime)
	if err != nil {
		t.Fatalf("DelayedSummary: %v", err)
	}
	if sum.SchemaVersion != privacyapp.DelayedSummarySchemaV1 {
		t.Errorf("DelayedSummary schema = %q, want %q", sum.SchemaVersion, privacyapp.DelayedSummarySchemaV1)
	}
	if !sum.CohortSuppressed || !sum.ConservationVerified {
		t.Errorf("DelayedSummary unexpected flags: suppressed=%v conservation=%v", sum.CohortSuppressed, sum.ConservationVerified)
	}

	// 2. ExportDisclosure enforces fail-closed consent and break-glass refusal.
	if _, err := bridge.ExportDisclosure(ctx, privacyapp.SelectiveExportRequest{
		NetworkID:       netID,
		Purpose:         disclosure.PurposeBalanceAttestation,
		Audience:        "bridge-audit-2026",
		RequestedFields: []string{"pseudonym", "balance"},
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   memberID,
		ActorNetworkID:  netID,
		SubjectMemberID: memberID,
		SubjectConsent:  false,
	}, fixedTime); err == nil {
		t.Fatal("expected consent-missing disclosure export to fail closed")
	} else {
		var authzErr *privacyapp.AuthorizationError
		if !errors.As(err, &authzErr) || authzErr.Decision.DenialCode != disclosure.DeniedConsentRequired {
			t.Fatalf("unexpected error without consent: %v", err)
		}
	}

	if _, err := bridge.ExportDisclosure(ctx, privacyapp.SelectiveExportRequest{
		NetworkID:         netID,
		Purpose:           disclosure.PurposeBalanceAttestation,
		Audience:          "bridge-audit-2026",
		RequestedFields:   []string{"pseudonym", "balance"},
		Authenticated:     true,
		ActorRole:         disclosure.RoleMember,
		ActorMemberID:     memberID,
		ActorNetworkID:    netID,
		ActorIsBreakGlass: true,
		SubjectMemberID:   memberID,
		SubjectConsent:    true,
	}, fixedTime); err == nil {
		t.Fatal("expected break-glass disclosure export to fail closed")
	} else {
		var authzErr *privacyapp.AuthorizationError
		if !errors.As(err, &authzErr) || authzErr.Decision.DenialCode != disclosure.DeniedBreakGlass {
			t.Fatalf("unexpected error for break-glass: %v", err)
		}
	}

	// 3. Valid ExportDisclosure signs a verifiable bundle and records an audit receipt.
	res, err := bridge.ExportDisclosure(ctx, privacyapp.SelectiveExportRequest{
		NetworkID:       netID,
		Purpose:         disclosure.PurposeBalanceAttestation,
		Audience:        "bridge-audit-2026",
		RequestedFields: []string{"pseudonym", "balance", "effective_limit"},
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   memberID,
		ActorNetworkID:  netID,
		SubjectMemberID: memberID,
		SubjectConsent:  true,
	}, fixedTime)
	if err != nil {
		t.Fatalf("ExportDisclosure: %v", err)
	}
	if res.DisclosedFieldCount != 3 || res.AuditLogID == "" {
		t.Fatalf("unexpected export result: %+v", res)
	}
	if err := privacyapp.VerifySelectiveDisclosureBundle(res.Bundle, privacyapp.VerifyExportOptions{
		ExpectedPurpose:             disclosure.PurposeBalanceAttestation,
		ExpectedAudience:            "bridge-audit-2026",
		ExpectedNetworkCommitmentID: res.Bundle.NetworkCommitmentID,
		ExpectedIssuerID:            issuerID,
		PublicKey:                   pubKey,
	}, fixedTime); err != nil {
		t.Fatalf("VerifySelectiveDisclosureBundle failed: %v", err)
	}

	// 4. Ephemeral messaging: SendMessage -> zero plaintext in SQLite -> ListMessages ->
	//    DecryptMessage in memory (zero DB access) -> wrong key rejected -> PurgeExpiredMessages.
	bobPrivBytes := make([]byte, 32)
	wrongPrivBytes := make([]byte, 32)
	for i := range bobPrivBytes {
		bobPrivBytes[i] = byte(0x41 + i)
		wrongPrivBytes[i] = byte(0x81 + i)
	}
	bobPriv, err := ecdh.X25519().NewPrivateKey(bobPrivBytes)
	clear(bobPrivBytes)
	if err != nil {
		t.Fatal(err)
	}
	wrongPriv, err := ecdh.X25519().NewPrivateKey(wrongPrivBytes)
	clear(wrongPrivBytes)
	if err != nil {
		t.Fatal(err)
	}

	secretMsg := []byte("Bridge confidential delivery note 991")
	sent, err := bridge.SendMessage(ctx, privacyapp.SendMessageRequest{
		NetworkID:         netID,
		SenderMemberID:    memberID,
		RecipientMemberID: "m-cli-beta",
		RecipientPubKey:   bobPriv.PublicKey(),
		Plaintext:         secretMsg,
		TTL:               time.Hour,
	}, fixedTime)
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	// Verify SQLite holds only ciphertext (zero plaintext).
	rawDB, err := openReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var storedCiphertext string
	if err := rawDB.QueryRowContext(ctx, `SELECT ciphertext_b64 FROM encrypted_ephemeral_messages WHERE id = ?`, sent.ID).Scan(&storedCiphertext); err != nil {
		_ = rawDB.Close()
		t.Fatalf("query stored ciphertext: %v", err)
	}
	_ = rawDB.Close()
	if strings.Contains(storedCiphertext, "Bridge confidential") {
		t.Fatal("stored ciphertext unexpectedly contained plaintext")
	}

	// ListMessages uses openReadOnly and returns only the recipient's envelopes.
	inbox, err := bridge.ListMessages(ctx, netID, "m-cli-beta", fixedTime)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(inbox) != 1 || inbox[0].ID != sent.ID {
		t.Fatalf("unexpected inbox: %+v", inbox)
	}
	senderInbox, err := bridge.ListMessages(ctx, netID, memberID, fixedTime)
	if err != nil {
		t.Fatalf("ListMessages sender: %v", err)
	}
	if len(senderInbox) != 0 {
		t.Fatalf("sender inbox should be empty, got %d", len(senderInbox))
	}

	// DecryptMessage MUST run strictly in memory without touching SQLite:
	// prove by calling it on a bridge pointing to a non-existent DB path.
	noDBBridge := &privacyWebBridge{dbPath: filepath.Join(t.TempDir(), "does-not-exist.db")}
	plain, err := noDBBridge.DecryptMessage(inbox[0], bobPriv, fixedTime)
	if err != nil {
		t.Fatalf("DecryptMessage in-memory: %v", err)
	}
	if !bytes.Equal(plain, secretMsg) {
		t.Fatalf("decrypted plaintext = %q, want %q", plain, secretMsg)
	}
	if _, err := noDBBridge.DecryptMessage(inbox[0], wrongPriv, fixedTime); !errors.Is(err, privacyapp.ErrMessageDecryptionFailed) {
		t.Fatalf("wrong key decrypt error = %v, want ErrMessageDecryptionFailed", err)
	}

	// Purge before expiry deletes 0; purge after expiry deletes 1.
	nBefore, err := bridge.PurgeExpiredMessages(ctx, fixedTime.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("PurgeExpiredMessages before expiry: %v", err)
	}
	if nBefore != 0 {
		t.Fatalf("PurgeExpiredMessages before expiry removed %d, want 0", nBefore)
	}
	nAfter, err := bridge.PurgeExpiredMessages(ctx, fixedTime.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("PurgeExpiredMessages after expiry: %v", err)
	}
	if nAfter != 1 {
		t.Fatalf("PurgeExpiredMessages after expiry removed %d, want 1", nAfter)
	}
}

func TestAGWebPrivacyBridgeDeterministicMasterDerivation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "unused.db")
	m1 := bytes.Repeat([]byte{0x2a}, 32)
	m2 := bytes.Repeat([]byte{0x7c}, 32)

	b1 := newPrivacyWebBridgeWithMaster(dbPath, m1)
	defer b1.Close()
	b2 := newPrivacyWebBridgeWithMaster(dbPath, m1)
	defer b2.Close()
	b3 := newPrivacyWebBridgeWithMaster(dbPath, m2)
	defer b3.Close()

	id1, pub1 := b1.DisclosureIssuerInfo()
	id2, pub2 := b2.DisclosureIssuerInfo()
	_, pub3 := b3.DisclosureIssuerInfo()

	if id1 != webPrivacyIssuerID || id1 != id2 {
		t.Fatalf("issuer IDs mismatch: %q vs %q", id1, id2)
	}
	if pub1 == "" || pub1 != pub2 {
		t.Fatalf("deterministic derivation mismatch: %q vs %q", pub1, pub2)
	}
	if pub1 == pub3 {
		t.Fatal("distinct master keys must derive distinct issuer public keys")
	}
}

// TestAGWebPrivacyBridgeWiredInServeCompositionRoot verifies that init()
// registers the privacy bridge in extraWebOptionWirers and that newHandlers
// wires it into the live web handler so privacy routes serve active content.
func TestAGWebPrivacyBridgeWiredInServeCompositionRoot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := seedDatabaseAdminAndMember(t, dir)

	cfg := testConfigFor(dbPath)
	cfg.CookieSecure = false
	cfg.PublicBaseURL = ""
	cfg.StateDir = dir

	// Direct check of extraWebOptionWirers hook.
	opts := web.Options{CSRFKey: bytes.Repeat([]byte{0x33}, 32)}
	for _, wire := range extraWebOptionWirers {
		wire(cfg, nil, &opts)
	}
	if opts.Privacy == nil {
		t.Fatal("extraWebOptionWirers did not wire opts.Privacy")
	}

	// End-to-end check through serve.go's newHandlers composition root.
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		t.Fatalf("openDatabase: %v", err)
	}
	defer func() {
		cleanupSvc()
		_ = st.Close()
	}()

	apiH, webH, err := newHandlers(svc, cfg, discardLogger())
	if err != nil {
		t.Fatalf("newHandlers: %v", err)
	}
	defer api.CloseHandler(apiH)

	srv := httptest.NewServer(webH)
	defer srv.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}

	// Log in as member01 and fetch both privacy pages + export a disclosure bundle.
	loginBody := mustHTTPGet(t, client, srv.URL+"/login")
	csrf := mustExtractCSRF(t, loginBody)
	resp, err := client.PostForm(srv.URL+"/login", url.Values{
		"csrf":     {csrf},
		"login":    {"member01"},
		"password": {"correct horse battery"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d", resp.StatusCode)
	}

	discBody := mustHTTPGet(t, client, srv.URL+"/n/test-net/privacy/disclosure")
	if strings.Contains(discBody, "not configured on this server") {
		t.Fatal("disclosure page reports privacy bridge not configured in serve composition root")
	}
	if !strings.Contains(discBody, "Selective Disclosure Export Builder") || !strings.Contains(discBody, webPrivacyIssuerID) {
		t.Fatalf("disclosure page missing expected wired content")
	}

	msgBody := mustHTTPGet(t, client, srv.URL+"/n/test-net/privacy/messages")
	if strings.Contains(msgBody, "not configured on this server") {
		t.Fatal("messages page reports privacy bridge not configured in serve composition root")
	}
	if !strings.Contains(msgBody, "One-Time X25519 Key Pair Generator") {
		t.Fatalf("messages page missing expected wired content")
	}

	// Export a real signed disclosure bundle through the wired HTTP handler and decode JSON.
	discCSRF := mustExtractCSRF(t, discBody)
	expResp, err := client.PostForm(srv.URL+"/n/test-net/privacy/disclosure", url.Values{
		"csrf":     {discCSRF},
		"purpose":  {string(disclosure.PurposeBalanceAttestation)},
		"audience": {"serve-wiring-check-2026"},
		"fields":   {"pseudonym", "balance"},
		"consent":  {"1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	expBytes, err := io.ReadAll(expResp.Body)
	_ = expResp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("wired disclosure POST status = %d, body = %s", expResp.StatusCode, string(expBytes))
	}
	var bundle disclosure.DisclosureBundle
	if err := json.Unmarshal(expBytes, &bundle); err != nil {
		t.Fatalf("decode wired disclosure JSON: %v", err)
	}
	if bundle.SchemaVersion != disclosure.ProtocolVersionV1 || bundle.IssuerID != webPrivacyIssuerID {
		t.Fatalf("unexpected wired bundle header: schema=%q issuer=%q", bundle.SchemaVersion, bundle.IssuerID)
	}
}

func mustHTTPGet(t *testing.T, client *http.Client, targetURL string) string {
	t.Helper()
	resp, err := client.Get(targetURL)
	if err != nil {
		t.Fatalf("GET %s: %v", targetURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", targetURL, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, body = %s", targetURL, resp.StatusCode, string(raw))
	}
	return string(raw)
}

var bridgeTestCSRFRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func mustExtractCSRF(t *testing.T, body string) string {
	t.Helper()
	m := bridgeTestCSRFRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("missing csrf hidden input in rendered HTML")
	}
	return m[1]
}
