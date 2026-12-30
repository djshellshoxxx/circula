package web

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/privacy/disclosure", s.netH(s.agDisclosurePage))
		s.mux.HandleFunc("POST /n/{slug}/privacy/disclosure", s.netH(s.agDisclosureExportPost))
		s.mux.HandleFunc("GET /n/{slug}/privacy/messages", s.netH(s.agMessagesPage))
		s.mux.HandleFunc("POST /n/{slug}/privacy/messages/keygen", s.netH(s.agMessagesKeygenPost))
		s.mux.HandleFunc("POST /n/{slug}/privacy/messages/send", s.netH(s.agMessagesSendPost))
		s.mux.HandleFunc("POST /n/{slug}/privacy/messages/decrypt", s.netH(s.agMessagesDecryptPost))
		s.mux.HandleFunc("POST /n/{slug}/privacy/messages/purge", s.netH(s.agMessagesPurgePost))
	})
}

// agDisclosureIssuerInfo is optionally implemented by PrivacyWebBridge
// providers to display public issuer verification metadata without exposing
// signing key material.
type agDisclosureIssuerInfo interface {
	DisclosureIssuerInfo() (issuerID, publicKeyHex string)
}

type agDisclosureFieldOption struct {
	ID      string
	Name    string
	Label   string
	Checked bool
}

type agDisclosureFieldGroup struct {
	Heading string
	Fields  []agDisclosureFieldOption
}

type agAmountBucketRow struct {
	Range string
	Count int64
}

type agDelayedSummaryVM struct {
	SchemaVersion        string
	BlindedScopeID       string
	AsOfBucketDate       string
	DelayWindowLabel     string
	MinCohort            int
	CohortSuppressed     bool
	ConservationVerified bool
	ActiveMemberCohort   int
	DelayedTradeCount    int64
	DelayedVolume        string
	OpenDisputeCount     int64
	LedgerSeqAtCutoff    int64
	Buckets              []agAmountBucketRow
}

type agDisclosureData struct {
	Available       bool
	IsBreakGlass    bool
	Purposes        []option
	FieldGroups     []agDisclosureFieldGroup
	Trades          []option
	DelayOptions    []option
	ConsentChecked  bool
	Summary         *agDelayedSummaryVM
	SummaryErr      string
	IssuerID        string
	IssuerPubKeyHex string
}

type agGeneratedKeypair struct {
	PublicHex  string
	PrivateHex string
}

type agMessageEnvelopeVM struct {
	ID          string
	Sender      string
	Created     template.HTML
	Expires     template.HTML
	HasExpiry   bool
	Fingerprint string
}

type agDecryptedMessage struct {
	ID        string
	Sender    string
	Created   template.HTML
	Expires   template.HTML
	HasExpiry bool
	Plaintext string
}

type agMessagesData struct {
	Available       bool
	CanSend         bool
	GeneratedKey    *agGeneratedKeypair
	Envelopes       []agMessageEnvelopeVM
	EnvelopeOptions []option
	Decrypted       *agDecryptedMessage
	Recipients      []option
	HasRecipients   bool
	TTLOptions      []option
	ListErr         string
}

func agDisclosurePurposes() []option {
	return []option{
		{string(disclosure.PurposeBalanceAttestation), "Balance attestation (balance, effective limit, pairwise pseudonym)"},
		{string(disclosure.PurposeSingleTradeProof), "Single completed trade proof (trade reference, amount, status)"},
		{string(disclosure.PurposeAuditInclusionProof), "Audit inclusion proof (audit sequence, hash chain link, action)"},
		{string(disclosure.PurposeConservationProof), "Network conservation proof (aggregate zero-sum check, no personal fields)"},
	}
}

func agIsAllowedMemberPurpose(p disclosure.DisclosurePurpose) bool {
	switch p {
	case disclosure.PurposeBalanceAttestation,
		disclosure.PurposeSingleTradeProof,
		disclosure.PurposeAuditInclusionProof,
		disclosure.PurposeConservationProof:
		return true
	default:
		return false
	}
}

func agDisclosureDelayOptions() []option {
	return []option{
		{"0", "Immediate release (no embargo delay)"},
		{"1", "1 hour embargo delay"},
		{"24", "24 hours embargo delay"},
	}
}

func agDisclosureFieldGroups(selected map[string]bool) []agDisclosureFieldGroup {
	mk := func(id, name, label string) agDisclosureFieldOption {
		return agDisclosureFieldOption{
			ID:      id,
			Name:    name,
			Label:   label,
			Checked: selected[name],
		}
	}
	return []agDisclosureFieldGroup{
		{
			Heading: "Balance attestation fields",
			Fields: []agDisclosureFieldOption{
				mk("f-fields", "pseudonym", "Audience-scoped pairwise pseudonym (balance attestation, single trade proof)"),
				mk("f-field-balance", "balance", "Current account balance (balance attestation)"),
				mk("f-field-effective_limit", "effective_limit", "Effective credit limit (balance attestation)"),
				mk("f-field-ledger_seq", "ledger_seq", "Ledger sequence number (balance, single trade, conservation)"),
				mk("f-field-as_of_ms", "as_of_ms", "Snapshot timestamp in milliseconds (balance, conservation)"),
			},
		},
		{
			Heading: "Single completed trade proof fields",
			Fields: []agDisclosureFieldOption{
				mk("f-field-trade_ref", "trade_ref", "Audience-scoped trade reference (single trade proof)"),
				mk("f-field-counterparty_pseudonym", "counterparty_pseudonym", "Counterparty pairwise pseudonym (single trade proof)"),
				mk("f-field-amount", "amount", "Trade amount (single trade proof)"),
				mk("f-field-unit_code", "unit_code", "Unit name (single trade proof)"),
				mk("f-field-status", "status", "Trade status (single trade proof)"),
				mk("f-field-completed_at_ms", "completed_at_ms", "Trade completion timestamp (single trade proof)"),
			},
		},
		{
			Heading: "Audit inclusion proof fields",
			Fields: []agDisclosureFieldOption{
				mk("f-field-audit_seq", "audit_seq", "Audit sequence number (audit inclusion proof)"),
				mk("f-field-audit_hash", "audit_hash", "Audit event hash (audit inclusion proof)"),
				mk("f-field-prev_hash", "prev_hash", "Previous audit hash (audit inclusion proof)"),
				mk("f-field-action", "action", "Audit action (audit inclusion proof)"),
				mk("f-field-target_type", "target_type", "Audit target type (audit inclusion proof)"),
				mk("f-field-occurred_at_ms", "occurred_at_ms", "Audit timestamp (audit inclusion proof)"),
				mk("f-field-subject_pseudonym", "subject_pseudonym", "Subject pairwise pseudonym (audit inclusion proof)"),
			},
		},
		{
			Heading: "Network conservation proof fields",
			Fields: []agDisclosureFieldOption{
				mk("f-field-network_commitment_id", "network_commitment_id", "Blinded network commitment ID (conservation proof)"),
				mk("f-field-account_count", "account_count", "Account count (conservation proof)"),
				mk("f-field-entry_count", "entry_count", "Ledger entry count (conservation proof)"),
				mk("f-field-net_sum_zero", "net_sum_zero", "Zero-sum conservation verified flag (conservation proof)"),
				mk("f-field-limits_verified", "limits_verified", "Credit limits verified flag (conservation proof)"),
				mk("f-field-audit_chain_verified", "audit_chain_verified", "Audit hash chain verified flag (conservation proof)"),
			},
		},
	}
}

func agFormatDelaySeconds(sec int64) string {
	if sec <= 0 {
		return "None"
	}
	if sec%3600 == 0 {
		h := sec / 3600
		if h == 1 {
			return "1 hour"
		}
		return fmt.Sprintf("%d hours", h)
	}
	if sec%60 == 0 {
		m := sec / 60
		if m == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", m)
	}
	return fmt.Sprintf("%d seconds", sec)
}

func (s *server) agBuildDisclosureData(r *http.Request, c *rc, selected map[string]bool, consentChecked bool) *agDisclosureData {
	d := &agDisclosureData{
		Available:      s.opts.Privacy != nil,
		IsBreakGlass:   c.isBGAdmin(),
		Purposes:       agDisclosurePurposes(),
		FieldGroups:    agDisclosureFieldGroups(selected),
		DelayOptions:   agDisclosureDelayOptions(),
		ConsentChecked: consentChecked,
		Trades:         []option{{Value: "", Label: "None (only required for single trade proof)"}},
	}

	// Strictly read-only list of the viewer's own completed trades for single_trade_proof selection.
	if txs, err := s.svc.ListTransactions(r.Context(), c.actor, c.netID(),
		[]domain.TxStatus{domain.TxCompleted, domain.TxDisputed}, service.Page{Limit: 50}); err == nil {
		for _, tx := range txs {
			if tx.Kind != domain.KindTrade {
				continue
			}
			amt := domain.FormatAmount(tx.Amount, c.Net.Policy.Decimals)
			unit := unitFor(c.Net.Policy.CurrencyName, tx.Amount, c.Net.Policy.Decimals)
			d.Trades = append(d.Trades, option{
				Value: tx.ID,
				Label: fmt.Sprintf("%s %s (%s)", amt, unit, tx.ID),
			})
		}
	}

	if s.opts.Privacy == nil {
		return d
	}

	if info, ok := s.opts.Privacy.(agDisclosureIssuerInfo); ok {
		d.IssuerID, d.IssuerPubKeyHex = info.DisclosureIssuerInfo()
	}

	sum, err := s.opts.Privacy.DelayedSummary(r.Context(), c.netID(), s.opts.Clock.Now())
	if err != nil {
		s.log.Warn("delayed activity summary unavailable", "request_id", reqID(r), "err", err)
		d.SummaryErr = "The delayed activity summary is temporarily unavailable."
		return d
	}
	if sum != nil {
		vm := &agDelayedSummaryVM{
			SchemaVersion:        sum.SchemaVersion,
			BlindedScopeID:       sum.BlindedScopeID,
			AsOfBucketDate:       sum.AsOfBucketDate,
			DelayWindowLabel:     agFormatDelaySeconds(sum.DelayWindowSeconds),
			MinCohort:            sum.MinCohort,
			CohortSuppressed:     sum.CohortSuppressed,
			ConservationVerified: sum.ConservationVerified,
			ActiveMemberCohort:   sum.ActiveMemberCohort,
			DelayedTradeCount:    sum.DelayedTradeCount,
			DelayedVolume:        fmt.Sprintf("%s %s", domain.FormatAmount(sum.DelayedVolumeMinor, c.Net.Policy.Decimals), unitFor(c.Net.Policy.CurrencyName, sum.DelayedVolumeMinor, c.Net.Policy.Decimals)),
			OpenDisputeCount:     sum.OpenDisputeCount,
			LedgerSeqAtCutoff:    sum.LedgerSeqAtCutoff,
		}
		if !sum.CohortSuppressed && sum.AmountBuckets != nil {
			for _, bucket := range []string{"<100", "100-999", "1000+"} {
				vm.Buckets = append(vm.Buckets, agAmountBucketRow{
					Range: bucket,
					Count: sum.AmountBuckets[bucket],
				})
			}
		}
		d.Summary = vm
	}
	return d
}

// agDisclosurePage renders the read-only Selective Disclosure export builder
// and Delayed Activity Summary screen. It never writes to storage (SEC-004).
func (s *server) agDisclosurePage(w http.ResponseWriter, r *http.Request, c *rc) {
	v := map[string]string{
		"purpose":     string(disclosure.PurposeBalanceAttestation),
		"delay_hours": "0",
	}
	d := s.agBuildDisclosureData(r, c, nil, false)
	s.render(w, r, c, "ag_disclosure", http.StatusOK, &page{
		Title: "Selective Disclosure and Delayed Activity Summary",
		V:     v,
		D:     d,
	})
}

func (s *server) agDisclosureExportPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.opts.Privacy == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}
	// Fail-closed unconditional refusal for break-glass sessions (A3-F02).
	if c.isBGAdmin() {
		s.renderError(w, r, http.StatusForbidden)
		return
	}

	v := formValues(r)
	purposeStr := strings.TrimSpace(v["purpose"])
	purpose := disclosure.DisclosurePurpose(purposeStr)
	audience := strings.TrimSpace(v["audience"])
	tradeID := strings.TrimSpace(v["trade_id"])
	auditID := strings.TrimSpace(v["audit_id"])
	delayStr := strings.TrimSpace(v["delay_hours"])
	if delayStr == "" {
		delayStr = "0"
		v["delay_hours"] = "0"
	}
	consentRaw := strings.TrimSpace(v["consent"])
	consent := consentRaw == "1" || strings.EqualFold(consentRaw, "on") || strings.EqualFold(consentRaw, "true")

	rawFields := r.PostForm["fields"]
	selectedMap := make(map[string]bool, len(rawFields))
	fields := make([]string, 0, len(rawFields))
	for _, f := range rawFields {
		f = strings.TrimSpace(f)
		if f == "" || selectedMap[f] {
			continue
		}
		selectedMap[f] = true
		fields = append(fields, f)
	}

	var errs []fieldErr
	if !agIsAllowedMemberPurpose(purpose) {
		errs = append(errs, fieldErr{Field: "purpose", Text: "Choose a supported disclosure purpose."})
	}
	if audience == "" || len(audience) > 256 || agHasControlChars(audience) {
		errs = append(errs, fieldErr{Field: "audience", Text: "Enter an audience scope (1 to 256 printable characters, such as credit-union-audit-2026)."})
	}
	if len(fields) == 0 {
		errs = append(errs, fieldErr{Field: "fields", Text: "Select at least one allowlisted field to include in the disclosure bundle."})
	} else {
		for _, f := range fields {
			if disclosure.IsForbiddenField(f) {
				errs = append(errs, fieldErr{Field: "fields", Text: fmt.Sprintf("Field %q is unconditionally prohibited from disclosure.", f)})
				break
			}
			if agIsAllowedMemberPurpose(purpose) {
				if err := disclosure.ValidateDisclosedField(purpose, f); err != nil {
					errs = append(errs, fieldErr{Field: "fields", Text: fmt.Sprintf("Field %q is not allowlisted for purpose %q.", f, purpose)})
					break
				}
			}
		}
	}
	if purpose == disclosure.PurposeSingleTradeProof && tradeID == "" {
		errs = append(errs, fieldErr{Field: "trade_id", Text: "Choose one of your completed trades for a single trade proof."})
	}
	if purpose == disclosure.PurposeAuditInclusionProof && auditID == "" {
		errs = append(errs, fieldErr{Field: "audit_id", Text: "Enter an audit event ID from your audit trail for an audit inclusion proof."})
	}

	var delayWindow time.Duration
	switch delayStr {
	case "0":
		delayWindow = 0
	case "1":
		delayWindow = time.Hour
	case "24":
		delayWindow = 24 * time.Hour
	default:
		errs = append(errs, fieldErr{Field: "delay_hours", Text: "Choose a supported embargo delay window."})
	}

	if !consent {
		errs = append(errs, fieldErr{Field: "consent", Text: "Confirm explicit authorization before exporting selected fields."})
	}

	renderInvalid := func(status int, summary string, fe []fieldErr) {
		d := s.agBuildDisclosureData(r, c, selectedMap, consent)
		s.render(w, r, c, "ag_disclosure", status, &page{
			Title:   "Selective Disclosure and Delayed Activity Summary",
			Summary: summary,
			Errors:  fe,
			V:       v,
			D:       d,
		})
	}

	if len(errs) > 0 {
		renderInvalid(http.StatusUnprocessableEntity, "Review the selective disclosure settings below before exporting.", errs)
		return
	}

	role := disclosure.RoleMember
	if c.isAdmin() {
		role = disclosure.RoleNetworkAdministrator
	} else if c.isReviewer() {
		role = disclosure.RoleDisputeReviewer
	}

	res, err := s.opts.Privacy.ExportDisclosure(r.Context(), privacyapp.SelectiveExportRequest{
		NetworkID:         c.netID(),
		Purpose:           purpose,
		Audience:          audience,
		RequestedFields:   fields,
		DelayWindow:       delayWindow,
		Authenticated:     true,
		ActorRole:         role,
		ActorMemberID:     c.Me.ID,
		ActorNetworkID:    c.netID(),
		ActorIsBreakGlass: c.isBGAdmin(),
		SubjectMemberID:   c.Me.ID,
		SubjectConsent:    consent,
		TradeID:           tradeID,
		AuditID:           auditID,
	}, s.opts.Clock.Now())
	if err != nil {
		var authzErr *privacyapp.AuthorizationError
		if errors.As(err, &authzErr) {
			switch authzErr.Decision.DenialCode {
			case disclosure.DeniedBreakGlass,
				disclosure.DeniedUnauthorizedScope,
				disclosure.DeniedUnauthenticated,
				disclosure.DeniedMFARequired,
				disclosure.DeniedConflictOfInterest,
				disclosure.DeniedDualApprovalRequired:
				s.renderError(w, r, http.StatusForbidden)
				return
			case disclosure.DeniedConsentRequired:
				renderInvalid(http.StatusUnprocessableEntity, "Explicit member authorization is required to export a disclosure bundle.", []fieldErr{
					{Field: "consent", Text: "Confirm explicit authorization before exporting selected fields."},
				})
				return
			case disclosure.DeniedForbiddenField, disclosure.DeniedPurposeMismatch:
				renderInvalid(http.StatusUnprocessableEntity, "The selected fields are not permitted for the chosen disclosure purpose.", []fieldErr{
					{Field: "fields", Text: "Choose only fields allowlisted for the selected disclosure purpose."},
				})
				return
			default:
				s.renderError(w, r, http.StatusForbidden)
				return
			}
		}
		if errors.Is(err, privacyapp.ErrNotFound) {
			field := "purpose"
			msg := "The requested record could not be found in your account."
			if purpose == disclosure.PurposeSingleTradeProof {
				field = "trade_id"
				msg = "That trade was not found in your membership records."
			} else if purpose == disclosure.PurposeAuditInclusionProof {
				field = "audit_id"
				msg = "That audit event was not found in your membership records."
			}
			renderInvalid(http.StatusUnprocessableEntity, msg, []fieldErr{{Field: field, Text: msg}})
			return
		}
		if errors.Is(err, privacyapp.ErrInvalidRequest) ||
			errors.Is(err, disclosure.ErrForbiddenField) ||
			errors.Is(err, disclosure.ErrFieldNotAllowlisted) ||
			errors.Is(err, disclosure.ErrInvalidPurpose) {
			renderInvalid(http.StatusUnprocessableEntity, "The selective disclosure request could not be completed with the supplied parameters.", []fieldErr{
				{Field: "fields", Text: "Check the selected purpose and allowlisted fields and try again."},
			})
			return
		}
		s.fail(w, r, err)
		return
	}

	payload, err := json.MarshalIndent(res.Bundle, "", "  ")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	payload = append(payload, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="circula-disclosure.json"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func agMessageTTLOptions() []option {
	return []option{
		{"1h", "1 hour"},
		{"24h", "24 hours"},
		{"168h", "7 days (168 hours)"},
	}
}

func agCiphertextFingerprint(ciphertextB64 string) string {
	sum := sha256.Sum256([]byte(ciphertextB64))
	return hex.EncodeToString(sum[:8])
}

func (s *server) agBuildMessagesData(
	r *http.Request,
	c *rc,
	generated *agGeneratedKeypair,
	decrypted *agDecryptedMessage,
) *agMessagesData {
	d := &agMessagesData{
		Available:  s.opts.Privacy != nil,
		CanSend:    c.isActive(),
		TTLOptions: agMessageTTLOptions(),
	}
	if generated != nil {
		d.GeneratedKey = generated
	}
	if decrypted != nil {
		d.Decrypted = decrypted
	}
	if c.isActive() {
		recs := append([]option{{Value: "", Label: "Choose an active member"}}, c.counterpartyOptions()...)
		d.Recipients = recs
		d.HasRecipients = len(recs) > 1
	}
	if s.opts.Privacy == nil {
		return d
	}

	msgs, err := s.opts.Privacy.ListMessages(r.Context(), c.netID(), c.Me.ID, s.opts.Clock.Now())
	if err != nil {
		s.log.Warn("encrypted message inbox unavailable", "request_id", reqID(r), "err", err)
		d.ListErr = "Encrypted envelopes are temporarily unavailable."
		return d
	}

	names := c.memberNames()
	d.EnvelopeOptions = []option{{Value: "", Label: "Choose a received encrypted message"}}
	for _, m := range msgs {
		sender := names.of(m.SenderMemberID)
		vm := agMessageEnvelopeVM{
			ID:          m.ID,
			Sender:      sender,
			Created:     c.when(time.UnixMilli(m.CreatedAtMs)),
			HasExpiry:   m.ExpiresAtMs > 0,
			Fingerprint: agCiphertextFingerprint(m.CiphertextB64),
		}
		if m.ExpiresAtMs > 0 {
			vm.Expires = c.when(time.UnixMilli(m.ExpiresAtMs))
		}
		d.Envelopes = append(d.Envelopes, vm)
		d.EnvelopeOptions = append(d.EnvelopeOptions, option{
			Value: m.ID,
			Label: fmt.Sprintf("%s — %s", sender, m.ID),
		})
	}
	return d
}

// agMessagesPage renders the read-only Forward-Secret Ephemeral Messaging
// screen. It never writes to storage or stores private keys (SEC-004).
func (s *server) agMessagesPage(w http.ResponseWriter, r *http.Request, c *rc) {
	d := s.agBuildMessagesData(r, c, nil, nil)
	s.render(w, r, c, "ag_messages", http.StatusOK, &page{
		Title: "Forward-Secret Ephemeral Messages",
		V:     map[string]string{"ttl": "24h"},
		D:     d,
	})
}

// agMessagesKeygenPost generates a fresh X25519 key pair strictly in memory,
// renders it once with Cache-Control: no-store, and persists nothing.
func (s *server) agMessagesKeygenPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.opts.Privacy == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}
	privRaw := make([]byte, 32)
	if _, err := rand.Read(privRaw); err != nil {
		s.fail(w, r, err)
		return
	}
	defer clear(privRaw)
	priv, err := ecdh.X25519().NewPrivateKey(privRaw)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	gen := &agGeneratedKeypair{
		PublicHex:  hex.EncodeToString(priv.PublicKey().Bytes()),
		PrivateHex: hex.EncodeToString(priv.Bytes()),
	}
	clear(privRaw)

	w.Header().Set("Cache-Control", "no-store")
	d := s.agBuildMessagesData(r, c, gen, nil)
	s.render(w, r, c, "ag_messages", http.StatusOK, &page{
		Title: "Forward-Secret Ephemeral Messages",
		V:     map[string]string{"ttl": "24h"},
		D:     d,
	})
}

func (s *server) agMessagesSendPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.opts.Privacy == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can send encrypted messages"))
		return
	}

	v := formValues(r)
	recipientID := strings.TrimSpace(v["recipient_member_id"])
	pubHex := strings.TrimSpace(v["recipient_pubkey_hex"])
	plaintextStr := v["plaintext"]
	ttlStr := strings.TrimSpace(v["ttl"])
	if ttlStr == "" {
		ttlStr = "24h"
		v["ttl"] = ttlStr
	}

	// Never echo plaintext or private keys back in form state on error.
	safeV := map[string]string{
		"recipient_member_id":  recipientID,
		"recipient_pubkey_hex": pubHex,
		"ttl":                  ttlStr,
	}

	var errs []fieldErr
	if recipientID == "" {
		errs = append(errs, fieldErr{Field: "recipient_member_id", Text: "Choose an active recipient member."})
	} else if _, ok := c.activeOther(recipientID); !ok {
		errs = append(errs, fieldErr{Field: "recipient_member_id", Text: "Recipient must be another active member of this network."})
	}

	var recipientPub *ecdh.PublicKey
	pubBytes, pubErr := agParseX25519Hex(pubHex)
	if pubErr != nil {
		errs = append(errs, fieldErr{Field: "recipient_pubkey_hex", Text: "Enter a valid 64-character hexadecimal X25519 public key."})
	} else {
		pk, err := ecdh.X25519().NewPublicKey(pubBytes)
		if err != nil {
			errs = append(errs, fieldErr{Field: "recipient_pubkey_hex", Text: "Enter a valid 64-character hexadecimal X25519 public key."})
		} else {
			recipientPub = pk
		}
	}

	if strings.TrimSpace(plaintextStr) == "" {
		errs = append(errs, fieldErr{Field: "plaintext", Text: "Enter a message to encrypt and send."})
	} else if len([]byte(plaintextStr)) > privacyapp.MaxEphemeralMessageBytes {
		errs = append(errs, fieldErr{Field: "plaintext", Text: fmt.Sprintf("Message must not exceed %d bytes.", privacyapp.MaxEphemeralMessageBytes)})
	}

	var ttl time.Duration
	switch ttlStr {
	case "1h":
		ttl = time.Hour
	case "24h":
		ttl = 24 * time.Hour
	case "168h":
		ttl = 168 * time.Hour
	default:
		errs = append(errs, fieldErr{Field: "ttl", Text: "Choose an expiry window of 1 hour, 24 hours, or 7 days."})
	}

	renderSendErr := func(summary string, fe []fieldErr) {
		d := s.agBuildMessagesData(r, c, nil, nil)
		if !d.HasRecipients {
			fe = nil
		}
		s.render(w, r, c, "ag_messages", http.StatusUnprocessableEntity, &page{
			Title:   "Forward-Secret Ephemeral Messages",
			Summary: summary,
			Errors:  fe,
			V:       safeV,
			D:       d,
		})
	}

	if len(errs) > 0 {
		renderSendErr("Fix the highlighted fields before sending your encrypted message.", errs)
		return
	}

	plainBytes := []byte(plaintextStr)
	defer clear(plainBytes)

	msg, err := s.opts.Privacy.SendMessage(r.Context(), privacyapp.SendMessageRequest{
		NetworkID:         c.netID(),
		SenderMemberID:    c.Me.ID,
		RecipientMemberID: recipientID,
		RecipientPubKey:   recipientPub,
		Plaintext:         plainBytes,
		TTL:               ttl,
	}, s.opts.Clock.Now())
	clear(plainBytes)
	if err != nil {
		if errors.Is(err, privacyapp.ErrInvalidRecipientKey) {
			renderSendErr("The recipient X25519 public key was rejected.", []fieldErr{
				{Field: "recipient_pubkey_hex", Text: "Enter a valid non-zero 64-hex X25519 public key."},
			})
			return
		}
		if errors.Is(err, privacyapp.ErrNotFound) {
			renderSendErr("The recipient could not receive this message.", []fieldErr{
				{Field: "recipient_member_id", Text: "Recipient must be an active member in this network."},
			})
			return
		}
		if errors.Is(err, privacyapp.ErrInvalidRequest) {
			renderSendErr("The encrypted message request could not be processed.", nil)
			return
		}
		s.fail(w, r, err)
		return
	}

	expText := messages.DateTime(c.at(time.UnixMilli(msg.ExpiresAtMs)))
	s.setFlash(w, r, fmt.Sprintf("Encrypted message sent (ID: %s). Expires %s.", msg.ID, expText))
	http.Redirect(w, r, c.base()+"/privacy/messages", http.StatusSeeOther)
}

func (s *server) agMessagesDecryptPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.opts.Privacy == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	msgID := strings.TrimSpace(r.PostFormValue("message_id"))
	privHex := strings.TrimSpace(r.PostFormValue("private_key_hex"))

	// Never echo private_key_hex back into any rendered form value.
	safeV := map[string]string{
		"message_id": msgID,
		"ttl":        "24h",
	}

	var errs []fieldErr
	if msgID == "" {
		errs = append(errs, fieldErr{Field: "message_id", Text: "Choose or enter a received message ID to decrypt."})
	}

	var privKey *ecdh.PrivateKey
	privBytes, privErr := agParseX25519Hex(privHex)
	defer clear(privBytes)
	if privErr != nil {
		errs = append(errs, fieldErr{Field: "private_key_hex", Text: "Enter your 64-character hexadecimal X25519 private key."})
	} else {
		pk, err := ecdh.X25519().NewPrivateKey(privBytes)
		clear(privBytes)
		if err != nil {
			errs = append(errs, fieldErr{Field: "private_key_hex", Text: "Enter a valid 64-character hexadecimal X25519 private key."})
		} else {
			privKey = pk
		}
	}

	renderErr := func(summary string, fe []fieldErr) {
		d := s.agBuildMessagesData(r, c, nil, nil)
		s.render(w, r, c, "ag_messages", http.StatusUnprocessableEntity, &page{
			Title:   "Forward-Secret Ephemeral Messages",
			Summary: summary,
			Errors:  fe,
			V:       safeV,
			D:       d,
		})
	}

	if len(errs) > 0 {
		renderErr("Check the decryption inputs and try again.", errs)
		return
	}

	now := s.opts.Clock.Now()
	// Look up strictly within the caller's own received envelopes to prevent cross-member ID oracles.
	msgs, err := s.opts.Privacy.ListMessages(r.Context(), c.netID(), c.Me.ID, now)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var target *privacyapp.EncryptedMessage
	for i := range msgs {
		if msgs[i].ID == msgID {
			target = &msgs[i]
			break
		}
	}
	if target == nil {
		renderErr("That message was not found in your received inbox or has expired.", []fieldErr{
			{Field: "message_id", Text: "Choose an unexpired message from your own received inbox."},
		})
		return
	}

	plainBytes, err := s.opts.Privacy.DecryptMessage(*target, privKey, now)
	defer clear(plainBytes)
	if err != nil {
		if errors.Is(err, privacyapp.ErrMessageExpired) {
			renderErr("This encrypted message has expired and can no longer be decrypted.", []fieldErr{
				{Field: "message_id", Text: "Message expired before decryption."},
			})
			return
		}
		if errors.Is(err, privacyapp.ErrMessageDecryptionFailed) ||
			errors.Is(err, privacyapp.ErrAADVerificationFailed) ||
			errors.Is(err, privacyapp.ErrInvalidRecipientKey) {
			renderErr("Decryption authentication failed. The supplied X25519 private key does not match this envelope or the ciphertext failed integrity verification.", []fieldErr{
				{Field: "private_key_hex", Text: "Authentication failed: check that you pasted the matching recipient private key."},
			})
			return
		}
		s.fail(w, r, err)
		return
	}

	plaintext := string(plainBytes)
	clear(plainBytes)

	names := c.memberNames()
	dec := &agDecryptedMessage{
		ID:        target.ID,
		Sender:    names.of(target.SenderMemberID),
		Created:   c.when(time.UnixMilli(target.CreatedAtMs)),
		HasExpiry: target.ExpiresAtMs > 0,
		Plaintext: plaintext,
	}
	if target.ExpiresAtMs > 0 {
		dec.Expires = c.when(time.UnixMilli(target.ExpiresAtMs))
	}

	d := s.agBuildMessagesData(r, c, nil, dec)
	s.render(w, r, c, "ag_messages", http.StatusOK, &page{
		Title: "Forward-Secret Ephemeral Messages",
		V:     safeV,
		D:     d,
	})
}

func (s *server) agMessagesPurgePost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.opts.Privacy == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}
	removed, err := s.opts.Privacy.PurgeExpiredMessages(r.Context(), s.opts.Clock.Now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if removed == 1 {
		s.setFlash(w, r, "Purged 1 expired encrypted message.")
	} else {
		s.setFlash(w, r, fmt.Sprintf("Purged %d expired encrypted messages.", removed))
	}
	http.Redirect(w, r, c.base()+"/privacy/messages", http.StatusSeeOther)
}

func agParseX25519Hex(raw string) ([]byte, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	b, err := statecommit.DecodeStrictLowerHex(norm, 32)
	if err != nil {
		return nil, err
	}
	if statecommit.IsAllZeroBytes(b) {
		clear(b)
		return nil, privacyapp.ErrInvalidRecipientKey
	}
	return b, nil
}

func agHasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
