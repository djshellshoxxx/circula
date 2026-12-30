package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	maxPrivacyKeyFileBytes   int64 = 4096
	maxDisclosureBundleBytes int64 = 2 << 20 // 2 MiB
)

func init() {
	extraCommands["disclosure-export"] = cmdDisclosureExport
	extraCommands["disclosure-verify"] = cmdDisclosureVerify
	extraCommands["witness-anchor"] = cmdWitnessAnchor
	extraCommands["retention-enforce"] = cmdRetentionEnforce
	extraUsage = append(extraUsage,
		"  disclosure-export -network X -member M -purpose P -audience A -fields F -sign-key-file K -scope-key-file S [-delay D] [-subject-consent] [-out FILE] [-json]  export an authorized selective-disclosure bundle",
		"  disclosure-verify -in FILE -pubkey-hex HEX [-expected-purpose P] [-expected-audience A] [-expected-net-commit HEX] [-expected-issuer ID] [-json]  verify a disclosure bundle offline (no database)",
		"  witness-anchor -network X -scope-salt-hex HEX -witness-keys LIST -quorum N -store FILE [-json]  cosign and anchor a blinded witness checkpoint (read-only DB)",
		"  retention-enforce -class C -days N -operator NAME [-network X] [-dry-run] [-json]  prune expired records by explicit retention policy (audited)",
	)
}

func cmdDisclosureExport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		networkID         string
		memberID          string
		actorMemberID     string
		actorRoleStr      string
		purposeStr        string
		audience          string
		fieldsStr         string
		tradeID           string
		auditID           string
		unitCode          string
		signKeyFile       string
		scopeKeyFile      string
		issuerID          string
		delayDur          time.Duration
		ttlDur            time.Duration
		subjectConsent    bool
		breakGlass        bool
		mfaCompliant      bool
		reason            string
		secondaryApprover string
		secondaryTenured  bool
		outPath           string
		atStr             string
		asJSON            bool
	)
	cfg, rest, code, done := resolveFlags("disclosure-export", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&networkID, "network", "", "target network ID (required)")
		fs.StringVar(&memberID, "member", "", "subject member ID")
		fs.StringVar(&actorMemberID, "actor-member", "", "acting member ID (defaults to -member)")
		fs.StringVar(&actorRoleStr, "actor-role", "", "actor role (member, network_administrator, dispute_reviewer)")
		fs.StringVar(&purposeStr, "purpose", "", "disclosure purpose (balance_attestation, single_trade_proof, audit_inclusion_proof, conservation_proof, authorized_compliance_minimal)")
		fs.StringVar(&audience, "audience", "", "target verifier audience (required)")
		fs.StringVar(&fieldsStr, "fields", "", "comma-separated allowlisted field names (required)")
		fs.StringVar(&tradeID, "trade", "", "trade ID (for single_trade_proof or compliance)")
		fs.StringVar(&auditID, "audit", "", "audit event ID (for audit_inclusion_proof or compliance)")
		fs.StringVar(&unitCode, "unit-code", "", "optional unit code override")
		fs.StringVar(&signKeyFile, "sign-key-file", "", "path to 32-byte raw or 64-hex Ed25519 seed file (required)")
		fs.StringVar(&scopeKeyFile, "scope-key-file", "", "path to >=32-byte raw or hex pairwise pseudonym scope key file (required)")
		fs.StringVar(&issuerID, "issuer-id", "circula-issuer", "issuer identifier recorded in the bundle")
		fs.DurationVar(&delayDur, "delay", 0, "optional delayed-disclosure embargo duration (e.g. 24h)")
		fs.DurationVar(&ttlDur, "ttl", privacyapp.DefaultDisclosureTTL, "bundle validity duration after release")
		fs.BoolVar(&subjectConsent, "subject-consent", false, "record explicit subject consent (required for self-disclosure purposes)")
		fs.BoolVar(&breakGlass, "break-glass", false, "mark actor as break-glass (always refused fail-closed)")
		fs.BoolVar(&mfaCompliant, "mfa-compliant", false, "assert actor MFA compliance (cross-checked against DB)")
		fs.StringVar(&reason, "reason", "", "bounded reason for authorized_compliance_minimal")
		fs.StringVar(&secondaryApprover, "secondary-approver", "", "secondary admin member ID for multi-admin compliance dual control")
		fs.BoolVar(&secondaryTenured, "secondary-tenured", false, "whether secondary approver satisfies tenure")
		fs.StringVar(&outPath, "out", "", "optional output file path for signed circula.disclosure.v1 JSON bundle")
		fs.StringVar(&atStr, "at", "", "optional RFC3339 UTC timestamp override")
		fs.BoolVar(&asJSON, "json", false, "emit machine-readable JSON output")
	})
	if done {
		return code
	}
	if !noExtraArgs("disclosure-export", rest, stderr) {
		return exitUsage
	}

	purpose := disclosure.DisclosurePurpose(strings.TrimSpace(purposeStr))
	fields := splitCSV(fieldsStr)
	if networkID == "" || !purpose.Valid() || audience == "" || len(fields) == 0 || signKeyFile == "" || scopeKeyFile == "" {
		fmt.Fprintln(stderr, "circula: disclosure-export: -network, valid -purpose, -audience, -fields, -sign-key-file, and -scope-key-file are required")
		return exitUsage
	}
	now, err := parseOptionalRFC3339(atStr)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: invalid -at: %v\n", err)
		return exitUsage
	}

	if actorMemberID == "" {
		actorMemberID = memberID
	}
	role := disclosure.ActorRole(strings.TrimSpace(actorRoleStr))
	if role == "" {
		if purpose == disclosure.PurposeAuthorizedComplianceMinimal {
			role = disclosure.RoleNetworkAdministrator
		} else {
			role = disclosure.RoleMember
		}
	}

	signSeed, err := readPrivacyKeyFile(signKeyFile, ed25519.SeedSize, ed25519.SeedSize)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: sign key: %v\n", err)
		return exitFailure
	}
	defer clear(signSeed)

	signer, err := disclosure.NewBundleSigner(issuerID, signSeed)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: signer init: %v\n", err)
		return exitFailure
	}
	defer signer.Close()

	scopeKey, err := readPrivacyKeyFile(scopeKeyFile, disclosure.MinScopeKeySize, 0)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: scope key: %v\n", err)
		return exitFailure
	}
	defer clear(scopeKey)

	ctx, stop := withInterrupt(ctx)
	defer stop()

	if err := checkExistingCurrentSchema(ctx, cfg.Database); err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: %v\n", err)
		return exitFailure
	}
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: %v\n", err)
		return exitFailure
	}
	defer func() { _ = lock.Release() }()

	db, err := openRaw(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	res, err := privacyapp.ExportSelectiveDisclosure(ctx, db, privacyapp.SelectiveExportRequest{
		NetworkID:                networkID,
		Purpose:                  purpose,
		Audience:                 audience,
		RequestedFields:          fields,
		ScopeKey:                 scopeKey,
		TTL:                      ttlDur,
		DelayWindow:              delayDur,
		Authenticated:            true,
		ActorRole:                role,
		ActorMemberID:            actorMemberID,
		ActorIsBreakGlass:        breakGlass,
		MFACompliant:             mfaCompliant,
		SubjectMemberID:          memberID,
		SubjectConsent:           subjectConsent,
		Reason:                   reason,
		SecondaryApproverID:      secondaryApprover,
		SecondaryApproverTenured: secondaryTenured,
		TradeID:                  tradeID,
		AuditID:                  auditID,
		UnitCode:                 unitCode,
	}, signer, now)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-export: %v\n", err)
		return exitFailure
	}

	if outPath != "" {
		bundleBytes, err := json.MarshalIndent(res.Bundle, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "circula: disclosure-export: encode bundle: %v\n", err)
			return exitFailure
		}
		bundleBytes = append(bundleBytes, '\n')
		if err := writeAtomicPrivateFile(outPath, bundleBytes); err != nil {
			fmt.Fprintf(stderr, "circula: disclosure-export: write bundle: %v\n", err)
			return exitFailure
		}
	}

	if asJSON {
		var payload any = res
		if outPath == "" {
			payload = res.Bundle
		}
		if err := encodeJSONStdout(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "circula: disclosure-export: %v\n", err)
			return exitFailure
		}
		return exitOK
	}

	fmt.Fprintf(stdout, "disclosure bundle exported: purpose=%s audience=%s fields=%d fields_root=%s audit_log_id=%s",
		res.Bundle.Purpose, res.Bundle.Audience, res.DisclosedFieldCount, res.Bundle.FieldsRoot, res.AuditLogID)
	if res.DelayedUntilMs > 0 {
		fmt.Fprintf(stdout, " delayed_until_ms=%d", res.DelayedUntilMs)
	}
	if outPath != "" {
		fmt.Fprintf(stdout, " out=%s", outPath)
	}
	fmt.Fprintln(stdout)
	return exitOK
}

func cmdDisclosureVerify(_ context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		inPath          string
		pubKeyHex       string
		expectedPurpose string
		expectedAud     string
		expectedNetComm string
		expectedIssuer  string
		atStr           string
		asJSON          bool
	)
	fs := flag.NewFlagSet("disclosure-verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&inPath, "in", "", "path to circula.disclosure.v1 JSON bundle (required)")
	fs.StringVar(&pubKeyHex, "pubkey-hex", "", "64 lowercase hex Ed25519 issuer public key (required)")
	fs.StringVar(&expectedPurpose, "expected-purpose", "", "optional expected disclosure purpose")
	fs.StringVar(&expectedAud, "expected-audience", "", "expected verifier audience (required)")
	fs.StringVar(&expectedNetComm, "expected-net-commit", "", "optional pinned 64-hex network_commitment_id")
	fs.StringVar(&expectedIssuer, "expected-issuer", "", "optional expected issuer ID")
	fs.StringVar(&atStr, "at", "", "optional RFC3339 UTC timestamp override")
	fs.BoolVar(&asJSON, "json", false, "emit machine-readable JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("disclosure-verify", fs.Args(), stderr) {
		return exitUsage
	}
	if inPath == "" || pubKeyHex == "" || expectedAud == "" {
		fmt.Fprintln(stderr, "circula: disclosure-verify: -in, -pubkey-hex, and -expected-audience are required")
		return exitUsage
	}
	now, err := parseOptionalRFC3339(atStr)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-verify: invalid -at: %v\n", err)
		return exitUsage
	}
	pubRaw, err := statecommit.DecodeStrictLowerHex(strings.TrimSpace(pubKeyHex), ed25519.PublicKeySize)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-verify: invalid -pubkey-hex: %v\n", err)
		return exitUsage
	}
	var pub [ed25519.PublicKeySize]byte
	copy(pub[:], pubRaw)

	raw, err := readBoundedRegularFile(inPath, maxDisclosureBundleBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-verify: read bundle: %v\n", err)
		return exitFailure
	}
	var bundle disclosure.DisclosureBundle
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bundle); err != nil {
		fmt.Fprintf(stderr, "circula: disclosure-verify: decode bundle: %v\n", err)
		return exitFailure
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		fmt.Fprintln(stderr, "circula: disclosure-verify: trailing data after bundle JSON")
		return exitFailure
	}

	netPinned := expectedNetComm != ""
	pinnedNetComm := expectedNetComm
	if pinnedNetComm == "" {
		pinnedNetComm = bundle.NetworkCommitmentID
	}

	verifyErr := privacyapp.VerifySelectiveDisclosureBundle(&bundle, privacyapp.VerifyExportOptions{
		ExpectedPurpose:             disclosure.DisclosurePurpose(strings.TrimSpace(expectedPurpose)),
		ExpectedAudience:            expectedAud,
		ExpectedNetworkCommitmentID: pinnedNetComm,
		ExpectedIssuerID:            expectedIssuer,
		PublicKey:                   pub,
	}, now)

	result := struct {
		OK                  bool                         `json:"ok"`
		Purpose             disclosure.DisclosurePurpose `json:"purpose,omitempty"`
		Audience            string                       `json:"audience,omitempty"`
		IssuerID            string                       `json:"issuer_id,omitempty"`
		NetworkCommitmentID string                       `json:"network_commitment_id,omitempty"`
		NetworkPinned       bool                         `json:"network_pinned"`
		FieldsRoot          string                       `json:"fields_root,omitempty"`
		DisclosedFieldCount int                          `json:"disclosed_field_count"`
		Error               string                       `json:"error,omitempty"`
	}{
		OK:                  verifyErr == nil,
		Purpose:             bundle.Purpose,
		Audience:            bundle.Audience,
		IssuerID:            bundle.IssuerID,
		NetworkCommitmentID: bundle.NetworkCommitmentID,
		NetworkPinned:       netPinned,
		FieldsRoot:          bundle.FieldsRoot,
		DisclosedFieldCount: len(bundle.DisclosedFields),
	}
	if verifyErr != nil {
		result.Error = verifyErr.Error()
	}

	if asJSON {
		if err := encodeJSONStdout(stdout, result); err != nil {
			fmt.Fprintf(stderr, "circula: disclosure-verify: %v\n", err)
			return exitFailure
		}
	} else if verifyErr == nil {
		fmt.Fprintf(stdout, "disclosure bundle verified: purpose=%s audience=%s fields=%d fields_root=%s network_pinned=%t\n",
			result.Purpose, result.Audience, result.DisclosedFieldCount, result.FieldsRoot, result.NetworkPinned)
	} else {
		fmt.Fprintf(stderr, "circula: disclosure-verify: verification failed: %v\n", verifyErr)
	}
	if verifyErr != nil {
		return exitFailure
	}
	return exitOK
}

func cmdWitnessAnchor(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		networkID      string
		scopeSaltHex   string
		witnessKeysStr string
		quorum         int
		storePath      string
		atStr          string
		asJSON         bool
	)
	cfg, rest, code, done := resolveFlags("witness-anchor", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&networkID, "network", "", "target network ID (required; never exposed to witnesses)")
		fs.StringVar(&scopeSaltHex, "scope-salt-hex", "", "64 lowercase hex 32-byte non-zero scope salt (required)")
		fs.StringVar(&witnessKeysStr, "witness-keys", "", "comma-separated witnessID=seedFile entries (required)")
		fs.IntVar(&quorum, "quorum", privacyapp.DefaultWitnessQuorum, "required M-of-N witness cosignatures")
		fs.StringVar(&storePath, "store", "", "path to blinded FileAnchorStore file (required)")
		fs.StringVar(&atStr, "at", "", "optional RFC3339 UTC timestamp override")
		fs.BoolVar(&asJSON, "json", false, "emit machine-readable JSON output")
	})
	if done {
		return code
	}
	if !noExtraArgs("witness-anchor", rest, stderr) {
		return exitUsage
	}
	if networkID == "" || scopeSaltHex == "" || witnessKeysStr == "" || storePath == "" {
		fmt.Fprintln(stderr, "circula: witness-anchor: -network, -scope-salt-hex, -witness-keys, and -store are required")
		return exitUsage
	}
	now, err := parseOptionalRFC3339(atStr)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: invalid -at: %v\n", err)
		return exitUsage
	}
	scopeSalt, err := statecommit.DecodeStrictLowerHex(strings.TrimSpace(scopeSaltHex), disclosure.FieldSaltSize)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: invalid -scope-salt-hex: %v\n", err)
		return exitUsage
	}
	defer clear(scopeSalt)

	entries := splitCSV(witnessKeysStr)
	if len(entries) == 0 || quorum < 1 || quorum > len(entries) {
		fmt.Fprintf(stderr, "circula: witness-anchor: -quorum %d invalid for %d witness keys\n", quorum, len(entries))
		return exitUsage
	}

	trusted := make([]disclosure.TrustedWitness, 0, len(entries))
	cosigners := make([]disclosure.WitnessCosigner, 0, len(entries))
	closers := make([]*disclosure.Ed25519WitnessCosigner, 0, len(entries))
	defer func() {
		for _, c := range closers {
			c.Close()
		}
	}()

	for _, entry := range entries {
		id, path, ok := strings.Cut(entry, "=")
		id = strings.TrimSpace(id)
		path = strings.TrimSpace(path)
		if !ok || id == "" || path == "" {
			fmt.Fprintf(stderr, "circula: witness-anchor: invalid -witness-keys entry %q (want witnessID=seedFile)\n", entry)
			return exitUsage
		}
		seed, err := readPrivacyKeyFile(path, ed25519.SeedSize, ed25519.SeedSize)
		if err != nil {
			fmt.Fprintf(stderr, "circula: witness-anchor: witness %q key: %v\n", id, err)
			return exitFailure
		}
		w, err := disclosure.NewEd25519WitnessCosigner(id, seed)
		clear(seed)
		if err != nil {
			fmt.Fprintf(stderr, "circula: witness-anchor: witness %q: %v\n", id, err)
			return exitFailure
		}
		closers = append(closers, w)
		cosigners = append(cosigners, w)
		trusted = append(trusted, disclosure.TrustedWitness{
			WitnessID: w.WitnessID(),
			PublicKey: w.PublicKey(),
		})
	}

	coordinator, err := disclosure.NewQuorumWitnessCoordinator(quorum, trusted)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
		return exitFailure
	}
	store, err := disclosure.NewFileAnchorStore(storePath, coordinator, 0)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
		return exitFailure
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	if err := checkExistingCurrentSchema(ctx, cfg.Database); err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
		return exitFailure
	}
	db, err := openReadOnly(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	summary, err := privacyapp.CreateBlindedWitnessSummary(ctx, db, networkID, scopeSalt, 0, "", now)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
		return exitFailure
	}
	record, err := privacyapp.AnchorWithWitnessQuorum(ctx, summary, coordinator, cosigners, store)
	if err != nil {
		fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
		return exitFailure
	}

	if asJSON {
		if err := encodeJSONStdout(stdout, record); err != nil {
			fmt.Fprintf(stderr, "circula: witness-anchor: %v\n", err)
			return exitFailure
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "blinded witness anchor written: scope=%s ledger_seq=%d audit_seq=%d attestations=%d store=%s\n",
		record.Summary.BlindedScopeID, record.Summary.LedgerSeq, record.Summary.AuditSeq, len(record.Attestations), storePath)
	return exitOK
}

func cmdRetentionEnforce(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		classStr  string
		days      int
		operator  string
		networkID string
		dryRun    bool
		atStr     string
		asJSON    bool
	)
	cfg, rest, code, done := resolveFlags("retention-enforce", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&classStr, "class", "", "data class (ephemeral_messages, expired_sessions, expired_idempotency, resolved_abuse_signals)")
		fs.IntVar(&days, "days", 0, "explicit retention TTL in days (> 0, required)")
		fs.StringVar(&operator, "operator", "", "operator label recorded in retention_enforcement_runs (required)")
		fs.StringVar(&networkID, "network", "", "optional network ID filter (not supported for expired_sessions)")
		fs.BoolVar(&dryRun, "dry-run", false, "preview eligible row count without deleting rows")
		fs.StringVar(&atStr, "at", "", "optional RFC3339 UTC timestamp override")
		fs.BoolVar(&asJSON, "json", false, "emit machine-readable JSON output")
	})
	if done {
		return code
	}
	if !noExtraArgs("retention-enforce", rest, stderr) {
		return exitUsage
	}
	class := privacyapp.RetentionClass(strings.TrimSpace(classStr))
	if !class.Valid() || days <= 0 || strings.TrimSpace(operator) == "" {
		fmt.Fprintln(stderr, "circula: retention-enforce: valid -class, positive -days, and non-empty -operator are required")
		return exitUsage
	}
	now, err := parseOptionalRFC3339(atStr)
	if err != nil {
		fmt.Fprintf(stderr, "circula: retention-enforce: invalid -at: %v\n", err)
		return exitUsage
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	if err := checkExistingCurrentSchema(ctx, cfg.Database); err != nil {
		fmt.Fprintf(stderr, "circula: retention-enforce: %v\n", err)
		return exitFailure
	}
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		fmt.Fprintf(stderr, "circula: retention-enforce: %v\n", err)
		return exitFailure
	}
	defer func() { _ = lock.Release() }()

	db, err := openRaw(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: retention-enforce: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	rep, err := privacyapp.EnforceRetention(ctx, db, privacyapp.RetentionPolicy{
		NetworkID:     networkID,
		DataClass:     class,
		RetentionDays: days,
	}, strings.TrimSpace(operator), dryRun, now)
	if err != nil {
		fmt.Fprintf(stderr, "circula: retention-enforce: %v\n", err)
		return exitFailure
	}

	if asJSON {
		if err := encodeJSONStdout(stdout, rep); err != nil {
			fmt.Fprintf(stderr, "circula: retention-enforce: %v\n", err)
			return exitFailure
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "retention run %s: class=%s days=%d dry_run=%t records_pruned=%d cutoff_at_ms=%d\n",
		rep.RunID, rep.DataClass, rep.RetentionDays, rep.DryRun, rep.RecordsPruned, rep.CutoffAtMs)
	return exitOK
}

func checkExistingCurrentSchema(ctx context.Context, dbPath string) error {
	state, err := inspectSchema(ctx, dbPath)
	if err != nil {
		return err
	}
	if !state.Exists {
		return fmt.Errorf("database %s does not exist", dbPath)
	}
	if err := state.CheckNotNewer(); err != nil {
		return err
	}
	if state.Pending() > 0 {
		return fmt.Errorf("database has %d pending migration(s); run `circula migrate` first", state.Pending())
	}
	return nil
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseOptionalRFC3339(s string) (time.Time, error) {
	if strings.TrimSpace(s) == "" {
		return time.Now().UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func encodeJSONStdout(stdout io.Writer, v any) error {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func readPrivacyKeyFile(path string, minBytes, exactBytes int) ([]byte, error) {
	raw, err := readBoundedRegularFile(path, maxPrivacyKeyFileBytes)
	if err != nil {
		return nil, err
	}
	defer clear(raw)

	var key []byte
	if exactBytes > 0 && len(raw) == exactBytes {
		key = make([]byte, exactBytes)
		copy(key, raw)
	} else {
		trimmed := bytes.TrimSpace(raw)
		if isAllHex(trimmed) && len(trimmed)%2 == 0 {
			decoded := make([]byte, len(trimmed)/2)
			if _, err := hex.Decode(decoded, trimmed); err != nil {
				clear(decoded)
				return nil, fmt.Errorf("invalid hex key encoding: %w", err)
			}
			key = decoded
		} else {
			key = make([]byte, len(raw))
			copy(key, raw)
		}
	}

	if exactBytes > 0 && len(key) != exactBytes {
		clear(key)
		return nil, fmt.Errorf("key must be exactly %d bytes (got %d)", exactBytes, len(key))
	}
	if len(key) < minBytes {
		clear(key)
		return nil, fmt.Errorf("key must be at least %d bytes (got %d)", minBytes, len(key))
	}
	if statecommit.IsAllZeroBytes(key) {
		clear(key)
		return nil, errors.New("key must not be all zeros")
	}
	return key, nil
}

func isAllHex(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !ok {
			return false
		}
	}
	return true
}
