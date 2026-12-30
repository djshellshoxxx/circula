package verifyevidence

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

const (
	// DefaultMaxExportArchiveBytes is the default total uncompressed payload cap
	// enforced by VerifyExportPackage to defend against decompression bombs.
	DefaultMaxExportArchiveBytes int64 = 64 << 20 // 64 MiB

	// DefaultMaxExportFiles is the default maximum member file count allowed in
	// an export ZIP archive or extracted export directory.
	DefaultMaxExportFiles = 64

	// exportSchemaVersionV1 matches internal/service.ExportSchemaVersion (DAT-041).
	exportSchemaVersionV1 = 1

	warnExportOmitsAuditSubjects = "Circula export packages omit audit_subjects and audit_heads, so AuditHash preimages for subject-bearing events and tail-deletion head binding cannot be completely recomputed from the export alone; verify against an offline SQLite snapshot (sqlite-copy) and externally retained checkpoints"
	warnExportOmitsCreditWitness = "Circula export packages omit posting_credit_checks, so CPS-002 §9.1(5) historical credit-limit witness replay was not performed; verify against an offline SQLite snapshot (sqlite-copy) for full credit-limit coverage" //nolint:gosec // G101 false positive: warning message constant, not a credential
	warnExportMinePartialScope   = "mine-scope export contains only the requesting member's own transactions and entries; it cannot independently prove network-wide zero-sum conservation, counterparty balances, or full audit chain continuity without a public conservation bundle or external selective inclusion proof"
)

// ExportVerifyOptions configures offline verification of a Circula JSON export
// ZIP archive or extracted export directory.
type ExportVerifyOptions struct {
	MaxArchiveBytes int64
	MaxFiles        int
	AnchorJSON      []byte
	AnchorHMACKey   []byte
	ExpectedDBID    string
	Checkpoints     []CheckpointObservation
	SigVerifier     CheckpointSignatureVerifier
}

type exportManifestFile struct {
	Name   string `json:"name"`
	Rows   int64  `json:"rows"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type exportReconciliation struct {
	Entries      int64          `json:"entries"`
	EntrySum     int64          `json:"entry_sum"`
	BalanceTotal int64          `json:"balance_total"`
	Accounts     *AccountDigest `json:"accounts,omitempty"`
}

type exportManifest struct {
	SchemaVersion  int                   `json:"schema_version"`
	NetworkID      string                `json:"network_id"`
	Scope          string                `json:"scope"`
	Format         string                `json:"format"`
	Decimals       int                   `json:"decimals"`
	LedgerSeq      int64                 `json:"ledger_seq"`
	GeneratedAt    time.Time             `json:"generated_at"`
	Files          []exportManifestFile  `json:"files"`
	Reconciliation *exportReconciliation `json:"reconciliation,omitempty"`
}

type exportJSONDoc struct {
	SchemaVersion int                        `json:"schema_version"`
	NetworkID     string                     `json:"network_id"`
	Scope         string                     `json:"scope"`
	Decimals      int                        `json:"decimals"`
	LedgerSeq     int64                      `json:"ledger_seq"`
	GeneratedAt   time.Time                  `json:"generated_at"`
	Tables        map[string]json.RawMessage `json:"tables"`
}

type exportMemberRow struct {
	ID                     string  `json:"id"`
	DisplayName            string  `json:"display_name"`
	Status                 string  `json:"status"`
	JoinMethod             string  `json:"join_method"`
	DefaultFlag            int64   `json:"default_flag"`
	JoinedAt               int64   `json:"joined_at"`
	DepartedAt             *int64  `json:"departed_at"`
	LimitOverride          *int64  `json:"limit_override"`
	LimitOverrideFormatted *string `json:"limit_override_formatted"`
	LimitOverrideUntil     *int64  `json:"limit_override_until"`
}

type exportRoleRow struct {
	ID        string `json:"id"`
	MemberID  string `json:"member_id"`
	Role      string `json:"role"`
	GrantedAt int64  `json:"granted_at"`
	GrantedBy string `json:"granted_by"`
	RevokedAt *int64 `json:"revoked_at"`
}

type exportAccountRow struct {
	ID                     string  `json:"id"`
	MemberID               string  `json:"member_id"`
	IsSystem               int64   `json:"is_system"`
	Balance                int64   `json:"balance"`
	BalanceFormatted       *string `json:"balance_formatted"`
	LimitOverride          *int64  `json:"limit_override"`
	LimitOverrideFormatted *string `json:"limit_override_formatted"`
	LimitOverrideUntil     *int64  `json:"limit_override_until"`
}

type exportListingRow struct {
	ID             string  `json:"id"`
	MemberID       string  `json:"member_id"`
	Type           string  `json:"type"`
	Title          string  `json:"title"`
	Description    string  `json:"description"`
	Price          *int64  `json:"price"`
	PriceFormatted *string `json:"price_formatted"`
	Status         string  `json:"status"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`
}

type exportAdminTxRow struct {
	ID                     string  `json:"id"`
	Kind                   string  `json:"kind"`
	Status                 string  `json:"status"`
	PayerAccountID         string  `json:"payer_account_id"`
	PayeeAccountID         string  `json:"payee_account_id"`
	Amount                 int64   `json:"amount"`
	AmountFormatted        *string `json:"amount_formatted"`
	ListingID              string  `json:"listing_id"`
	Note                   string  `json:"note"`
	Reason                 string  `json:"reason"`
	OriginalTxID           string  `json:"original_tx_id"`
	CreatedBy              string  `json:"created_by"`
	AcceptedBy             string  `json:"accepted_by"`
	ReversedTotal          int64   `json:"reversed_total"`
	ReversedTotalFormatted *string `json:"reversed_total_formatted"`
	ProposedAt             int64   `json:"proposed_at"`
	ExpiresAt              *int64  `json:"expires_at"`
	CompletedAt            *int64  `json:"completed_at"`
	LedgerSeq              int64   `json:"ledger_seq"`
	RelatedTxID            string  `json:"related_tx_id"`
}

type exportMineTxRow struct {
	ID              string  `json:"id"`
	Kind            string  `json:"kind"`
	Status          string  `json:"status"`
	MyRole          string  `json:"my_role"`
	Amount          int64   `json:"amount"`
	AmountFormatted *string `json:"amount_formatted"`
	PayerName       *string `json:"payer_name"`
	PayeeName       *string `json:"payee_name"`
	Note            string  `json:"note"`
	Reason          string  `json:"reason"`
	OriginalTxID    string  `json:"original_tx_id"`
	ProposedAt      int64   `json:"proposed_at"`
	CompletedAt     *int64  `json:"completed_at"`
	LedgerSeq       int64   `json:"ledger_seq"`
	RelatedTxID     string  `json:"related_tx_id"`
}

type exportStatusEventRow struct {
	ID         string `json:"id"`
	TxID       string `json:"tx_id"`
	FromStatus string `json:"from_status"`
	ToStatus   string `json:"to_status"`
	ActorID    string `json:"actor_id"`
	RequestID  string `json:"request_id"`
	OccurredAt int64  `json:"occurred_at"`
}

type exportAdminEntryRow struct {
	ID              string  `json:"id"`
	TxID            string  `json:"tx_id"`
	AccountID       string  `json:"account_id"`
	Amount          int64   `json:"amount"`
	AmountFormatted *string `json:"amount_formatted"`
	LedgerSeq       int64   `json:"ledger_seq"`
	PostedAt        int64   `json:"posted_at"`
}

type exportMineEntryRow struct {
	ID              string  `json:"id"`
	TxID            string  `json:"tx_id"`
	Amount          int64   `json:"amount"`
	AmountFormatted *string `json:"amount_formatted"`
	LedgerSeq       int64   `json:"ledger_seq"`
	PostedAt        int64   `json:"posted_at"`
}

type exportDisputeRow struct {
	ID                      string  `json:"id"`
	TxID                    string  `json:"tx_id"`
	OpenedBy                string  `json:"opened_by"`
	Category                string  `json:"category"`
	Statement               string  `json:"statement"`
	Status                  string  `json:"status"`
	Outcome                 string  `json:"outcome"`
	ReversalAmount          int64   `json:"reversal_amount"`
	ReversalAmountFormatted *string `json:"reversal_amount_formatted"`
	ReviewerID              string  `json:"reviewer_id"`
	Rationale               string  `json:"rationale"`
	OpenedAt                int64   `json:"opened_at"`
	DecidedAt               *int64  `json:"decided_at"`
}

type exportPolicyRow struct {
	Version     int    `json:"version"`
	PolicyJSON  string `json:"policy_json"`
	ChangedBy   string `json:"changed_by"`
	Reason      string `json:"reason"`
	EffectiveAt int64  `json:"effective_at"`
}

type exportAuditRow struct {
	ID            string `json:"id"`
	Seq           int64  `json:"seq"`
	OccurredAt    int64  `json:"occurred_at"`
	ActorType     string `json:"actor_type"`
	ActorID       string `json:"actor_id"`
	Action        string `json:"action"`
	TargetType    string `json:"target_type"`
	TargetID      string `json:"target_id"`
	RequestID     string `json:"request_id"`
	IdemRef       string `json:"idem_ref"`
	SummaryBefore string `json:"summary_before"`
	SummaryAfter  string `json:"summary_after"`
	Reason        string `json:"reason"`
	PrevHash      string `json:"prev_hash"`
	Hash          string `json:"hash"`
}

type exportSignalRow struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	MemberID         string `json:"member_id"`
	OtherMemberID    string `json:"other_member_id"`
	PeriodStart      int64  `json:"period_start"`
	WindowMs         int64  `json:"window_ms"`
	Observed         int64  `json:"observed"`
	Threshold        int64  `json:"threshold"`
	RaisedAt         int64  `json:"raised_at"`
	ResolvedAt       *int64 `json:"resolved_at"`
	ResolvedBy       string `json:"resolved_by"`
	Outcome          string `json:"outcome"`
	ResolutionReason string `json:"resolution_reason"`
}

var expectedExportTables = map[string][]string{
	"mine":    {"transactions", "entries"},
	"ledger":  {"accounts", "transactions", "transaction_status_events", "entries"},
	"members": {"members", "role_assignments"},
	"audit":   {"audit_events"},
	"full": {
		"members", "role_assignments", "accounts", "listings", "transactions",
		"transaction_status_events", "entries", "disputes", "network_policies",
		"audit_events", "activity_signals",
	},
}

// VerifyExportPackage performs hardened offline verification of a Circula JSON
// export package (either a .zip archive or an extracted directory). It enforces
// archive/path safety, strict JSON decoding, manifest checksum/row/reconciliation
// checks, full LedgerSnapshot verification for full/ledger scopes, audit chain
// linkage checks, honest scope-bound trust assumptions, and optional external
// anchor or signed checkpoint binding.
func VerifyExportPackage(archivePath string, opts ExportVerifyOptions) *VerificationResult {
	res := newResult()
	res.addCheck("export.archive_safety")
	res.addTrustAssumption(WarnLocalHashChainOnly)
	res.addTrustAssumption("offline export verification evaluates only the files contained in the supplied export package")

	maxBytes := opts.MaxArchiveBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxExportArchiveBytes
	}
	maxFiles := opts.MaxFiles
	if maxFiles == 0 {
		maxFiles = DefaultMaxExportFiles
	}
	if maxBytes < 0 || maxFiles < 0 {
		res.addFailure(ErrInputInvalid, "input", "critical", "export", "export_package", filepath.Base(archivePath), "CPS-014",
			fmt.Sprintf("invalid export verification bounds (max_archive_bytes=%d, max_files=%d)", maxBytes, maxFiles))
		return res.finalize(GuaranteeFailed)
	}

	files, totalBytes, err := loadExportPackageFiles(archivePath, maxBytes, maxFiles)
	if err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", "export", "export_package", filepath.Base(archivePath), "CPS-014", err.Error())
		return res.finalize(GuaranteeFailed)
	}
	res.Stats["archive_files"] = int64(len(files))
	res.Stats["archive_bytes"] = totalBytes

	res.addCheck("export.manifest_and_checksums")
	manRaw, ok := files["manifest.json"]
	if !ok {
		res.addFailure(ErrInputInvalid, "input", "critical", "export", "manifest", "manifest.json", "DAT-039",
			"export package is missing required manifest.json")
		return res.finalize(GuaranteeFailed)
	}
	var man exportManifest
	if err := decodeStrictJSON(manRaw, &man); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", "export", "manifest", "manifest.json", "DAT-039",
			fmt.Sprintf("manifest.json strict JSON decode failed: %v", err))
		return res.finalize(GuaranteeFailed)
	}

	scope := scopeLabel(man.NetworkID)
	if man.SchemaVersion != exportSchemaVersionV1 {
		res.addFailure(ErrSchemaUnsupported, "input", "critical", scope, "manifest", "manifest.json", "DAT-041",
			fmt.Sprintf("unsupported export schema_version %d (expected %d)", man.SchemaVersion, exportSchemaVersionV1))
		return res.finalize(GuaranteeFailed)
	}
	if man.Format != "json" {
		res.addFailure(ErrSchemaUnsupported, "input", "critical", scope, "manifest", "manifest.json", "CPS-014",
			fmt.Sprintf("unsupported export format %q (expected \"json\")", man.Format))
		return res.finalize(GuaranteeFailed)
	}
	if strings.TrimSpace(man.NetworkID) == "" {
		res.addFailure(ErrInputInvalid, "input", "critical", "export", "manifest", "manifest.json", "ARC-007",
			"manifest network_id must be non-empty")
		return res.finalize(GuaranteeFailed)
	}
	if _, knownScope := expectedExportTables[man.Scope]; !knownScope {
		res.addFailure(ErrSchemaUnsupported, "input", "critical", scope, "manifest", "manifest.json", "CPS-014",
			fmt.Sprintf("unsupported export scope %q", man.Scope))
		return res.finalize(GuaranteeFailed)
	}
	if man.Decimals < 0 || man.Decimals > domain.MaxDecimals {
		res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "manifest", "manifest.json", "DEC-050",
			fmt.Sprintf("manifest decimals %d outside 0..%d", man.Decimals, domain.MaxDecimals))
	}
	if man.LedgerSeq < 0 {
		res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "manifest", "manifest.json", "DAT-016",
			fmt.Sprintf("manifest ledger_seq %d must be non-negative", man.LedgerSeq))
	}
	if man.GeneratedAt.IsZero() {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest", "manifest.json", "DAT-039",
			"manifest generated_at must be non-zero")
	}

	// Verify manifest file list, checksums, byte counts, and reject unlisted members.
	listed := make(map[string]exportManifestFile, len(man.Files))
	for _, mf := range man.Files {
		if err := validateExportMemberName(mf.Name); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "CPS-014", err.Error())
			continue
		}
		if mf.Name == "manifest.json" {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "DAT-039",
				"manifest.json must not list itself in files")
			continue
		}
		if _, dup := listed[mf.Name]; dup {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "DAT-039",
				"duplicate manifest file entry "+mf.Name)
			continue
		}
		listed[mf.Name] = mf
		if mf.Rows < 0 || mf.Bytes < 0 {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "DAT-040",
				fmt.Sprintf("manifest file %s has negative rows (%d) or bytes (%d)", mf.Name, mf.Rows, mf.Bytes))
		}
		data, exists := files[mf.Name]
		if !exists {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "DAT-040",
				fmt.Sprintf("manifest file %s is missing from archive", mf.Name))
			continue
		}
		if int64(len(data)) != mf.Bytes {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "DAT-040",
				fmt.Sprintf("file %s byte length %d != manifest bytes %d", mf.Name, len(data), mf.Bytes))
		}
		sum := sha256.Sum256(data)
		gotSHA := hex.EncodeToString(sum[:])
		if !validLowerHex64(mf.SHA256) || !ctEqualString(gotSHA, mf.SHA256) {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", mf.Name, "DAT-040",
				fmt.Sprintf("file %s SHA-256 mismatch (got %s, manifest %s)", mf.Name, gotSHA, mf.SHA256))
		}
	}

	// Reject any archive/directory member not declared by manifest.json.
	loadedNames := make([]string, 0, len(files))
	for name := range files {
		loadedNames = append(loadedNames, name)
	}
	sort.Strings(loadedNames)
	for _, name := range loadedNames {
		if name == "manifest.json" {
			continue
		}
		if _, ok := listed[name]; !ok {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_file", name, "DAT-039",
				fmt.Sprintf("unlisted archive member %q is not declared in manifest.json", name))
		}
	}

	expectedDataFile := man.Scope + ".json"
	if len(man.Files) != 1 || man.Files[0].Name != expectedDataFile {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest", "manifest.json", "DAT-039",
			fmt.Sprintf("JSON export of scope %q must list exactly one data file %q", man.Scope, expectedDataFile))
		return res.finalize(GuaranteeFailed)
	}
	dataRaw, ok := files[expectedDataFile]
	if !ok {
		return res.finalize(GuaranteeFailed)
	}

	// Decode <scope>.json strictly and check header & table set.
	res.addCheck("export.json_schema_and_rows")
	var doc exportJSONDoc
	if err := decodeStrictJSON(dataRaw, &doc); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_file", expectedDataFile, "DAT-039",
			fmt.Sprintf("%s strict JSON decode failed: %v", expectedDataFile, err))
		return res.finalize(GuaranteeFailed)
	}
	if doc.SchemaVersion != man.SchemaVersion || doc.NetworkID != man.NetworkID ||
		doc.Scope != man.Scope || doc.Decimals != man.Decimals || doc.LedgerSeq != man.LedgerSeq ||
		!doc.GeneratedAt.Equal(man.GeneratedAt) {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_file", expectedDataFile, "DAT-037",
			fmt.Sprintf("%s header does not match manifest.json metadata", expectedDataFile))
	}

	wantTables := expectedExportTables[man.Scope]
	wantSet := make(map[string]bool, len(wantTables))
	for _, t := range wantTables {
		wantSet[t] = true
		if _, present := doc.Tables[t]; !present {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", t, "CPS-014",
				fmt.Sprintf("%s is missing required table %q for scope %q", expectedDataFile, t, man.Scope))
		}
	}
	tableNames := make([]string, 0, len(doc.Tables))
	for k := range doc.Tables {
		tableNames = append(tableNames, k)
	}
	sort.Strings(tableNames)
	for _, k := range tableNames {
		if !wantSet[k] {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", k, "CPS-014",
				fmt.Sprintf("%s contains unexpected table %q for scope %q", expectedDataFile, k, man.Scope))
		}
	}
	if !res.OK {
		return res.finalize(GuaranteeFailed)
	}

	// Decode every table strictly according to scope and count total rows.
	var (
		totalRows   int64
		auditEvents []AuditEventSnapshot
	)
	hasAuditTable := man.Scope == "full" || man.Scope == "audit"

	switch man.Scope {
	case "full":
		res.addTrustAssumption(warnExportOmitsAuditSubjects)
		res.addTrustAssumption(warnExportOmitsCreditWitness)
		res.addResidualRisk(warnExportOmitsAuditSubjects)
		res.addResidualRisk(warnExportOmitsCreditWitness)
		rowsCount, audits := verifyFullOrLedgerExport(man, doc, true, res)
		totalRows = rowsCount
		auditEvents = audits

	case "ledger":
		res.addTrustAssumption(warnExportOmitsCreditWitness)
		res.addTrustAssumption("ledger-scope export omits network_policies, audit_events, audit_subjects, and audit_heads; policy bounds and audit chain continuity were not verified")
		res.addResidualRisk(warnExportOmitsCreditWitness)
		res.addResidualRisk("ledger-scope export omits network_policies and audit_events, so policy bounds and audit chain continuity cannot be verified from this package")
		rowsCount, _ := verifyFullOrLedgerExport(man, doc, false, res)
		totalRows = rowsCount

	case "audit":
		res.addTrustAssumption(warnExportOmitsAuditSubjects)
		res.addTrustAssumption("audit-scope export omits ledger tables (accounts, transactions, entries); ledger balance derivability and zero-sum conservation were not verified")
		res.addResidualRisk(warnExportOmitsAuditSubjects)
		res.addResidualRisk("audit-scope export omits ledger tables, so balance conservation and double-entry accounting cannot be verified from this package")
		if man.Reconciliation != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest", "manifest.json", "GOV-022",
				"audit-scope export must not include a ledger reconciliation summary")
		}
		var rows []exportAuditRow
		if err := decodeStrictTable(doc.Tables["audit_events"], &rows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "audit_events", "CPS-014", err.Error())
		} else {
			totalRows = int64(len(rows))
			auditEvents = convertExportAuditRows(man.NetworkID, rows)
			verifyExportedAuditEvents(man.NetworkID, auditEvents, res)
		}

	case "mine":
		res.addTrustAssumption(warnExportMinePartialScope)
		res.addResidualRisk(warnExportMinePartialScope)
		totalRows = verifyMineExport(man, doc, res)

	case "members":
		res.addTrustAssumption("members-scope export contains only members and role_assignments; ledger balances, entries, and audit history were not verified")
		res.addResidualRisk("members-scope export does not include ledger entries, account balances, or audit chain records")
		if man.Reconciliation != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest", "manifest.json", "GOV-022",
				"members-scope export must not include a ledger reconciliation summary")
		}
		totalRows = verifyMembersExport(man, doc, res)
	}

	if totalRows != man.Files[0].Rows {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest_file", expectedDataFile, "DAT-040",
			fmt.Sprintf("decoded total rows %d != manifest rows %d", totalRows, man.Files[0].Rows))
	}
	res.Stats["export_rows"] = totalRows

	// Optional external trust binding: audit-anchor v2 and/or checkpoints.
	bestLevel := GuaranteeSelfConsistentOnly
	if len(opts.AnchorJSON) > 0 {
		anchorLevel := crossCheckExportAnchor(man, auditEvents, hasAuditTable, opts, res)
		if guaranteeRank(anchorLevel) > guaranteeRank(bestLevel) {
			bestLevel = anchorLevel
		}
	}
	if len(opts.Checkpoints) > 0 {
		cpLevel := crossCheckExportCheckpoints(man, auditEvents, hasAuditTable, opts, res)
		if guaranteeRank(cpLevel) > guaranteeRank(bestLevel) {
			bestLevel = cpLevel
		}
	}

	if bestLevel == GuaranteeSelfConsistentOnly {
		res.addResidualRisk("export package was verified without cryptographic binding to an externally retained anchor or signed checkpoint; an operator with database write access could fabricate a self-consistent export")
	}
	return res.finalize(bestLevel)
}

func verifyFullOrLedgerExport(man exportManifest, doc exportJSONDoc, isFull bool, res *VerificationResult) (int64, []AuditEventSnapshot) {
	scope := scopeLabel(man.NetworkID)
	var totalRows int64

	var acctRows []exportAccountRow
	if err := decodeStrictTable(doc.Tables["accounts"], &acctRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "accounts", "CPS-014", err.Error())
		return 0, nil
	}
	totalRows += int64(len(acctRows))

	var txRows []exportAdminTxRow
	if err := decodeStrictTable(doc.Tables["transactions"], &txRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "transactions", "CPS-014", err.Error())
		return 0, nil
	}
	totalRows += int64(len(txRows))

	var statusRows []exportStatusEventRow
	if err := decodeStrictTable(doc.Tables["transaction_status_events"], &statusRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "transaction_status_events", "CPS-014", err.Error())
		return 0, nil
	}
	totalRows += int64(len(statusRows))

	var entryRows []exportAdminEntryRow
	if err := decodeStrictTable(doc.Tables["entries"], &entryRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "entries", "CPS-014", err.Error())
		return 0, nil
	}
	totalRows += int64(len(entryRows))

	var (
		policySnapshots []PolicySnapshot
		maxPolicyVer    = 1
		auditEvents     []AuditEventSnapshot
	)
	if isFull {
		var memberRows []exportMemberRow
		if err := decodeStrictTable(doc.Tables["members"], &memberRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "members", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(memberRows))

		var roleRows []exportRoleRow
		if err := decodeStrictTable(doc.Tables["role_assignments"], &roleRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "role_assignments", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(roleRows))

		var listingRows []exportListingRow
		if err := decodeStrictTable(doc.Tables["listings"], &listingRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "listings", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(listingRows))

		var disputeRows []exportDisputeRow
		if err := decodeStrictTable(doc.Tables["disputes"], &disputeRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "disputes", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(disputeRows))

		var policyRows []exportPolicyRow
		if err := decodeStrictTable(doc.Tables["network_policies"], &policyRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "network_policies", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(policyRows))
		maxPolicyVer = 0
		for _, pr := range policyRows {
			p, err := decodePolicyJSONStrictObject(pr.PolicyJSON)
			if err != nil {
				res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", pr.Version), "DOM-030",
					fmt.Sprintf("policy v%d policy_json invalid: %v", pr.Version, err))
				continue
			}
			if pr.Version > maxPolicyVer {
				maxPolicyVer = pr.Version
			}
			policySnapshots = append(policySnapshots, PolicySnapshot{
				Version:              pr.Version,
				Decimals:             p.Decimals,
				DefaultCreditLimit:   p.DefaultCreditLimit,
				MaxTxAmount:          p.MaxTxAmount,
				SignupGrant:          p.SignupGrant,
				DualControlThreshold: p.DualControlThreshold,
				EffectiveAtUnixMs:    pr.EffectiveAt,
			})
		}
		if len(policySnapshots) > 0 {
			for _, ps := range policySnapshots {
				if ps.Version == maxPolicyVer && ps.Decimals != man.Decimals {
					res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "manifest", "manifest.json", "DEC-050",
						fmt.Sprintf("manifest decimals %d does not match active policy v%d decimals %d", man.Decimals, ps.Version, ps.Decimals))
				}
			}
		}

		var auditRows []exportAuditRow
		if err := decodeStrictTable(doc.Tables["audit_events"], &auditRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "audit_events", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(auditRows))
		auditEvents = convertExportAuditRows(man.NetworkID, auditRows)

		var signalRows []exportSignalRow
		if err := decodeStrictTable(doc.Tables["activity_signals"], &signalRows); err != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "activity_signals", "CPS-014", err.Error())
			return 0, nil
		}
		totalRows += int64(len(signalRows))
	}

	// Convert accounts, transactions, and entries; verify formatted display twins.
	accounts := make([]AccountSnapshot, 0, len(acctRows))
	var balanceTotal, entrySum, tmp big.Int
	for _, a := range acctRows {
		if a.IsSystem != 0 && a.IsSystem != 1 {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "account", a.ID, "DAT-002",
				fmt.Sprintf("account %s has invalid is_system value %d", a.ID, a.IsSystem))
		}
		checkFormattedTwin(res, scope, "account", a.ID, "balance", a.Balance, a.BalanceFormatted, man.Decimals)
		checkOptionalFormattedTwin(res, scope, "account", a.ID, "limit_override", a.LimitOverride, a.LimitOverrideFormatted, man.Decimals)
		balanceTotal.Add(&balanceTotal, tmp.SetInt64(a.Balance))
		accounts = append(accounts, AccountSnapshot{
			ID:                       a.ID,
			NetworkID:                man.NetworkID,
			MemberID:                 a.MemberID,
			IsSystem:                 a.IsSystem == 1,
			Balance:                  a.Balance,
			LimitOverride:            a.LimitOverride,
			LimitOverrideUntilUnixMs: a.LimitOverrideUntil,
		})
	}

	txs := make([]TransactionSnapshot, 0, len(txRows))
	for _, tx := range txRows {
		checkFormattedTwin(res, scope, "transaction", tx.ID, "amount", tx.Amount, tx.AmountFormatted, man.Decimals)
		checkFormattedTwin(res, scope, "transaction", tx.ID, "reversed_total", tx.ReversedTotal, tx.ReversedTotalFormatted, man.Decimals)
		txs = append(txs, TransactionSnapshot{
			ID:                tx.ID,
			NetworkID:         man.NetworkID,
			Kind:              tx.Kind,
			Status:            tx.Status,
			PayerAccountID:    tx.PayerAccountID,
			PayeeAccountID:    tx.PayeeAccountID,
			Amount:            tx.Amount,
			OriginalTxID:      tx.OriginalTxID,
			ReversedTotal:     tx.ReversedTotal,
			LedgerSeq:         tx.LedgerSeq,
			CompletedAtUnixMs: tx.CompletedAt,
		})
	}

	entries := make([]EntrySnapshot, 0, len(entryRows))
	for _, e := range entryRows {
		checkFormattedTwin(res, scope, "entry", e.ID, "amount", e.Amount, e.AmountFormatted, man.Decimals)
		entrySum.Add(&entrySum, tmp.SetInt64(e.Amount))
		entries = append(entries, EntrySnapshot{
			ID:             e.ID,
			NetworkID:      man.NetworkID,
			TxID:           e.TxID,
			AccountID:      e.AccountID,
			Amount:         e.Amount,
			LedgerSeq:      e.LedgerSeq,
			PostedAtUnixMs: e.PostedAt,
		})
	}

	// Recompute manifest Reconciliation (entries, entry_sum, balance_total, accounts digest).
	res.addCheck("export.reconciliation")
	computedDigest := ComputeAccountDigest(accounts)
	var expectedDigest *AccountDigest
	if man.Reconciliation == nil {
		res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
			fmt.Sprintf("export scope %q is missing required reconciliation summary", man.Scope))
	} else {
		if man.Reconciliation.Entries != int64(len(entries)) {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
				fmt.Sprintf("reconciliation entries %d != exported entries %d", man.Reconciliation.Entries, len(entries)))
		}
		if tmp.SetInt64(man.Reconciliation.EntrySum).Cmp(&entrySum) != 0 {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
				fmt.Sprintf("reconciliation entry_sum %d != recomputed exact entry sum %s", man.Reconciliation.EntrySum, entrySum.String()))
		}
		if tmp.SetInt64(man.Reconciliation.BalanceTotal).Cmp(&balanceTotal) != 0 {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
				fmt.Sprintf("reconciliation balance_total %d != recomputed exact balance total %s", man.Reconciliation.BalanceTotal, balanceTotal.String()))
		}
		if man.Reconciliation.Accounts == nil {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
				fmt.Sprintf("export scope %q reconciliation is missing accounts digest", man.Scope))
		} else {
			if !validLowerHex64(man.Reconciliation.Accounts.SHA256) ||
				man.Reconciliation.Accounts.NonZero != computedDigest.NonZero ||
				!ctEqualString(man.Reconciliation.Accounts.SHA256, computedDigest.SHA256) {
				res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
					fmt.Sprintf("reconciliation accounts digest (nonzero=%d sha256=%s) != recomputed (nonzero=%d sha256=%s)",
						man.Reconciliation.Accounts.NonZero, man.Reconciliation.Accounts.SHA256, computedDigest.NonZero, computedDigest.SHA256))
			}
			cp := *man.Reconciliation.Accounts
			expectedDigest = &cp
		}
	}

	// Run full VerifySnapshot over exported ledger tables.
	snap := LedgerSnapshot{
		SchemaVersion:                    EvidenceSchemaVersion,
		NetworkID:                        man.NetworkID,
		NetworkLedgerSeq:                 man.LedgerSeq,
		PolicyVersion:                    maxPolicyVer,
		Policies:                         policySnapshots,
		Accounts:                         accounts,
		Transactions:                     txs,
		Entries:                          entries,
		ExpectedAccountDigest:            expectedDigest,
		LegacyAuditWithoutHead:           true,
		LegacyCreditLimitsWithoutWitness: true,
	}
	snapRes := VerifySnapshot(snap)
	res.merge(snapRes)

	// For full scope, verify exported audit_events linkage, contiguity, and delimiters.
	if isFull {
		verifyExportedAuditEvents(man.NetworkID, auditEvents, res)
	}
	return totalRows, auditEvents
}

func verifyMineExport(man exportManifest, doc exportJSONDoc, res *VerificationResult) int64 {
	scope := scopeLabel(man.NetworkID)
	res.addCheck("export.mine_scoped_consistency")

	var txRows []exportMineTxRow
	if err := decodeStrictTable(doc.Tables["transactions"], &txRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "transactions", "CPS-014", err.Error())
		return 0
	}
	var entryRows []exportMineEntryRow
	if err := decodeStrictTable(doc.Tables["entries"], &entryRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "entries", "CPS-014", err.Error())
		return 0
	}

	txByID := make(map[string]exportMineTxRow, len(txRows))
	for _, tx := range txRows {
		if tx.ID == "" {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", "", "DAT-002", "exported mine transaction has empty id")
			continue
		}
		if _, dup := txByID[tx.ID]; dup {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "DAT-002", "duplicate exported mine transaction "+tx.ID)
			continue
		}
		if tx.MyRole != "payer" && tx.MyRole != "payee" {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "CPS-014",
				fmt.Sprintf("mine transaction %s has invalid my_role %q", tx.ID, tx.MyRole))
		}
		if tx.Amount <= 0 {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-7",
				fmt.Sprintf("mine transaction %s amount %d must be positive", tx.ID, tx.Amount))
		}
		if !isValidPersistedTxStatus(tx.Status) {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "DOM-010",
				fmt.Sprintf("mine transaction %s has unknown status %q", tx.ID, tx.Status))
		}
		if !isValidTxKind(tx.Kind) {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "DOM-009",
				fmt.Sprintf("mine transaction %s has unknown kind %q", tx.ID, tx.Kind))
		}
		checkFormattedTwin(res, scope, "transaction", tx.ID, "amount", tx.Amount, tx.AmountFormatted, man.Decimals)
		txByID[tx.ID] = tx
	}

	entriesByTx := make(map[string][]exportMineEntryRow, len(txRows))
	seenEntry := make(map[string]bool, len(entryRows))
	var entrySum, tmp big.Int
	var maxEntrySeq int64
	for _, e := range entryRows {
		if e.ID == "" {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "entry", "", "DAT-002", "exported mine entry has empty id")
			continue
		}
		if seenEntry[e.ID] {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "entry", e.ID, "DAT-002", "duplicate exported mine entry "+e.ID)
			continue
		}
		seenEntry[e.ID] = true
		if e.Amount == 0 {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "entry", e.ID, "LED-7",
				fmt.Sprintf("mine entry %s amount must be non-zero", e.ID))
		}
		if e.LedgerSeq <= 0 || e.LedgerSeq > man.LedgerSeq {
			res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "entry", e.ID, "DAT-016",
				fmt.Sprintf("mine entry %s ledger_seq %d outside 1..%d", e.ID, e.LedgerSeq, man.LedgerSeq))
		}
		if e.LedgerSeq > maxEntrySeq {
			maxEntrySeq = e.LedgerSeq
		}
		checkFormattedTwin(res, scope, "entry", e.ID, "amount", e.Amount, e.AmountFormatted, man.Decimals)
		tx, ok := txByID[e.TxID]
		if !ok {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "entry", e.ID, "LED-1",
				fmt.Sprintf("mine entry %s references missing transaction %s", e.ID, e.TxID))
		} else {
			wantAmt := tx.Amount
			if tx.MyRole == "payer" {
				wantAmt = -tx.Amount
			}
			if e.Amount != wantAmt {
				res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "entry", e.ID, "LED-1",
					fmt.Sprintf("mine entry %s amount %d does not match transaction %s (%s, amount %d)", e.ID, e.Amount, tx.ID, tx.MyRole, tx.Amount))
			}
			if tx.LedgerSeq > 0 && e.LedgerSeq != tx.LedgerSeq {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "entry", e.ID, "DAT-016",
					fmt.Sprintf("mine entry %s ledger_seq %d != transaction %s ledger_seq %d", e.ID, e.LedgerSeq, tx.ID, tx.LedgerSeq))
			}
		}
		entriesByTx[e.TxID] = append(entriesByTx[e.TxID], e)
		entrySum.Add(&entrySum, tmp.SetInt64(e.Amount))
	}

	for _, tx := range txRows {
		es := entriesByTx[tx.ID]
		if isSnapshotPostedStatus(tx.Status) {
			if len(es) != 1 {
				res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
					fmt.Sprintf("posted mine transaction %s (%s) must have 1 member entry, found %d", tx.ID, tx.Status, len(es)))
			}
			if tx.LedgerSeq <= 0 || tx.LedgerSeq > man.LedgerSeq {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "transaction", tx.ID, "DAT-016",
					fmt.Sprintf("posted mine transaction %s ledger_seq %d outside 1..%d", tx.ID, tx.LedgerSeq, man.LedgerSeq))
			}
		} else {
			if len(es) != 0 {
				res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
					fmt.Sprintf("unposted mine transaction %s (%s) must have 0 entries, found %d", tx.ID, tx.Status, len(es)))
			}
			if tx.LedgerSeq != 0 {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "transaction", tx.ID, "DAT-016",
					fmt.Sprintf("unposted mine transaction %s (%s) must have ledger_seq 0, found %d", tx.ID, tx.Status, tx.LedgerSeq))
			}
		}
	}

	res.addCheck("export.reconciliation")
	if man.Reconciliation == nil {
		res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
			"mine-scope export is missing required reconciliation summary")
	} else {
		if man.Reconciliation.Entries != int64(len(entryRows)) {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
				fmt.Sprintf("mine reconciliation entries %d != exported entries %d", man.Reconciliation.Entries, len(entryRows)))
		}
		if tmp.SetInt64(man.Reconciliation.EntrySum).Cmp(&entrySum) != 0 {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "GOV-022",
				fmt.Sprintf("mine reconciliation entry_sum %d != recomputed exact sum %s", man.Reconciliation.EntrySum, entrySum.String()))
		}
		if tmp.SetInt64(man.Reconciliation.BalanceTotal).Cmp(&entrySum) != 0 {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "manifest", "manifest.json", "LED-3",
				fmt.Sprintf("mine reconciliation balance_total %d != member entry sum %s", man.Reconciliation.BalanceTotal, entrySum.String()))
		}
		if man.Reconciliation.Accounts != nil {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "manifest", "manifest.json", "GOV-022",
				"mine-scope export must not carry a network-wide accounts digest")
		}
	}
	if maxEntrySeq > man.LedgerSeq {
		res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "manifest", "manifest.json", "DAT-016",
			fmt.Sprintf("mine max entry ledger_seq %d exceeds manifest ledger_seq %d", maxEntrySeq, man.LedgerSeq))
	}
	res.Stats["transactions"] = int64(len(txRows))
	res.Stats["entries"] = int64(len(entryRows))
	return int64(len(txRows) + len(entryRows))
}

func verifyMembersExport(man exportManifest, doc exportJSONDoc, res *VerificationResult) int64 {
	scope := scopeLabel(man.NetworkID)
	res.addCheck("export.members_consistency")
	var memberRows []exportMemberRow
	if err := decodeStrictTable(doc.Tables["members"], &memberRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "members", "CPS-014", err.Error())
		return 0
	}
	var roleRows []exportRoleRow
	if err := decodeStrictTable(doc.Tables["role_assignments"], &roleRows); err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "export_table", "role_assignments", "CPS-014", err.Error())
		return 0
	}
	membersByID := make(map[string]bool, len(memberRows))
	for _, m := range memberRows {
		if m.ID == "" {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "member", "", "DAT-002", "exported member has empty id")
			continue
		}
		if membersByID[m.ID] {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "member", m.ID, "DAT-002", "duplicate exported member "+m.ID)
			continue
		}
		checkOptionalFormattedTwin(res, scope, "member", m.ID, "limit_override", m.LimitOverride, m.LimitOverrideFormatted, man.Decimals)
		membersByID[m.ID] = true
	}
	for _, r := range roleRows {
		if !membersByID[r.MemberID] {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "role_assignment", r.ID, "DAT-002",
				fmt.Sprintf("role assignment %s references unknown member %s", r.ID, r.MemberID))
		}
		if r.Role != string(domain.RoleAdmin) && r.Role != string(domain.RoleReviewer) {
			res.addFailure(ErrInputInvalid, "input", "critical", scope, "role_assignment", r.ID, "DOM-004",
				fmt.Sprintf("role assignment %s has invalid role %q", r.ID, r.Role))
		}
	}
	res.Stats["members"] = int64(len(memberRows))
	res.Stats["role_assignments"] = int64(len(roleRows))
	return int64(len(memberRows) + len(roleRows))
}

func convertExportAuditRows(netID string, rows []exportAuditRow) []AuditEventSnapshot {
	out := make([]AuditEventSnapshot, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditEventSnapshot{
			ID:               r.ID,
			NetworkID:        netID,
			Seq:              r.Seq,
			OccurredAtUnixMs: r.OccurredAt,
			ActorType:        r.ActorType,
			ActorID:          r.ActorID,
			Action:           r.Action,
			TargetType:       r.TargetType,
			TargetID:         r.TargetID,
			RequestID:        r.RequestID,
			IdemRef:          r.IdemRef,
			SummaryBefore:    r.SummaryBefore,
			SummaryAfter:     r.SummaryAfter,
			Reason:           r.Reason,
			PrevHash:         r.PrevHash,
			Hash:             r.Hash,
		})
	}
	return out
}

// verifyExportedAuditEvents verifies sequence contiguity, prev_hash linkage,
// hash format, and CPS-013 §2.2 delimiter safety on exported audit_events.
// Because Circula's export schema omits audit_subjects, content hashes for
// subject-bearing events cannot be recomputed from the export alone; zero-subject
// hash matches are tracked in stats without falsely rejecting valid exports.
func verifyExportedAuditEvents(netID string, events []AuditEventSnapshot, res *VerificationResult) {
	scope := scopeLabel(netID)
	res.addCheck("export.audit_chain_linkage_and_delimiters")

	var after int64
	prev := ""
	var zeroSubjectMatches int64
	for _, ev := range events {
		entityID := ev.ID
		if entityID == "" {
			entityID = fmt.Sprintf("%s:%d", scope, ev.Seq)
			res.addFailure(ErrInputInvalid, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("exported audit event seq %d has empty id", ev.Seq))
		}
		if badField := findAuditDelimiterViolation(ev); badField != "" {
			res.addFailure(ErrAuditDelimiterViolation, "audit", "critical", scope, "audit_event", entityID, "CPS-013§2.2",
				fmt.Sprintf("exported audit event %s contains forbidden framing delimiter in field %s", entityID, badField))
		}
		if ev.Seq != after+1 {
			res.addFailure(ErrAuditSequenceGap, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("exported audit sequence gap: got seq %d, expected %d", ev.Seq, after+1))
		}
		if !ctEqualString(ev.PrevHash, prev) {
			res.addFailure(ErrAuditChainBroken, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("exported audit event %d prev_hash does not match previous event hash", ev.Seq))
		}
		if !validLowerHex64(ev.Hash) {
			res.addFailure(ErrAuditHashMismatch, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("exported audit event %d hash is not 64 lowercase hex characters", ev.Seq))
		} else if ctEqualString(integrity.AuditHash(ev.toDomain()), ev.Hash) {
			zeroSubjectMatches++
		}
		after, prev = ev.Seq, ev.Hash
	}
	res.Stats["audit_events"] = int64(len(events))
	res.Stats["audit_events_zero_subject_hash_matched"] = zeroSubjectMatches
}

func crossCheckExportAnchor(
	man exportManifest,
	auditEvents []AuditEventSnapshot,
	hasAuditTable bool,
	opts ExportVerifyOptions,
	res *VerificationResult,
) GuaranteeLevel {
	scope := scopeLabel(man.NetworkID)
	res.addCheck("export.external_anchor_v2")

	var anchor *AuditAnchorV2
	if err := decodeStrictJSON(opts.AnchorJSON, &anchor); err != nil || anchor == nil {
		msg := "audit anchor is not a valid JSON object"
		if err != nil {
			msg = fmt.Sprintf("audit anchor JSON decode failed: %v", err)
		}
		res.addFailure(ErrInputInvalid, "anchor", "critical", scope, "audit_anchor", "", "CPS-013§4.1", msg)
		return GuaranteeFailed
	}
	if anchor.Version != 2 {
		res.addFailure(ErrSchemaUnsupported, "anchor", "critical", scope, "audit_anchor", "", "CPS-013§4.1",
			fmt.Sprintf("unsupported audit anchor version %d (expected 2)", anchor.Version))
		return GuaranteeFailed
	}
	if anchor.Platform == nil || !validAnchorCheckpoint(*anchor.Platform) {
		res.addFailure(ErrInputInvalid, "anchor", "critical", "platform", "audit_anchor", "", "CPS-013§4.1",
			"version 2 audit anchor has missing or invalid platform checkpoint")
	}

	keyedOK := false
	if len(opts.AnchorHMACKey) > 0 {
		if anchor.MAC == "" {
			res.addFailure(ErrAnchorMACInvalid, "anchor", "critical", scope, "audit_anchor", "", "CPS-013§4.1",
				"audit anchor has no MAC while an HMAC key was supplied")
		} else {
			wantMAC, err := ComputeAnchorMAC(*anchor, opts.AnchorHMACKey)
			if err != nil || !validLowerHex64(anchor.MAC) || !hmac.Equal([]byte(wantMAC), []byte(anchor.MAC)) {
				res.addFailure(ErrAnchorMACInvalid, "anchor", "critical", scope, "audit_anchor", "", "CPS-013§4.1",
					"audit anchor HMAC-SHA256 verification failed: anchor altered or key differs")
			} else {
				keyedOK = true
			}
		}
		res.addTrustAssumption(WarnHMACKeyHolderRisk)
		res.addResidualRisk("an operator holding the symmetric audit-anchor HMAC key could rewrite both the export and anchor file")
	} else {
		res.addTrustAssumption(WarnUnkeyedAnchor)
		res.addResidualRisk(WarnUnkeyedAnchor)
		if anchor.MAC != "" {
			res.addResidualRisk("anchor carries a mac field that was NOT verified because no HMAC key was supplied")
		}
	}

	if opts.ExpectedDBID != "" && anchor.DBID != "" && !ctEqualString(anchor.DBID, opts.ExpectedDBID) {
		res.addFailure(ErrAnchorDBIDMismatch, "anchor", "critical", scope, "audit_anchor", anchor.DBID, "CPS-013§4.1",
			fmt.Sprintf("anchor db_id %q does not match expected %q", anchor.DBID, opts.ExpectedDBID))
	}

	var matchedNet *AnchorNetwork
	seenNets := make(map[string]bool, len(anchor.Networks))
	for i := range anchor.Networks {
		n := &anchor.Networks[i]
		if n.NetworkID == "" || seenNets[n.NetworkID] || !validAnchorCheckpoint(AnchorCheckpoint{Seq: n.Seq, Hash: n.Hash}) {
			res.addFailure(ErrInputInvalid, "anchor", "critical", scopeLabel(n.NetworkID), "audit_anchor", n.NetworkID, "CPS-013§4.1",
				fmt.Sprintf("invalid or duplicate network entry %q in audit anchor", n.NetworkID))
			continue
		}
		seenNets[n.NetworkID] = true
		if n.NetworkID == man.NetworkID {
			matchedNet = n
		}
	}
	if matchedNet == nil {
		res.addFailure(ErrAnchorHistoryMismatch, "anchor", "critical", scope, "audit_anchor", man.NetworkID, "CPS-013§4.1",
			fmt.Sprintf("audit anchor does not include exported network %q", man.NetworkID))
		return GuaranteeFailed
	}

	if anchor.Platform != nil && anchor.Platform.Seq > 0 {
		res.addResidualRisk("single-network export cannot verify the platform-scope checkpoint in the supplied audit-anchor v2 file")
	}
	if len(anchor.Networks) > 1 {
		res.addResidualRisk("single-network export only cross-checked its own network against the multi-network audit-anchor v2 file")
	}

	if matchedNet.Seq == 0 {
		return GuaranteeSelfConsistentOnly
	}
	if !hasAuditTable {
		res.addFailure(ErrAnchorHistoryMismatch, "anchor", "critical", scope, "audit_anchor", man.NetworkID, "CPS-013§4.1",
			fmt.Sprintf("export scope %q omits audit_events; cannot verify anchored event seq %d", man.Scope, matchedNet.Seq))
		return GuaranteeFailed
	}
	bySeq := make(map[int64]string, len(auditEvents))
	var maxSeq int64
	for _, ev := range auditEvents {
		bySeq[ev.Seq] = ev.Hash
		if ev.Seq > maxSeq {
			maxSeq = ev.Seq
		}
	}
	gotHash, exists := bySeq[matchedNet.Seq]
	if !exists {
		res.addFailure(ErrAnchorHistoryMismatch, "anchor", "critical", scope, "audit_anchor", man.NetworkID, "CPS-013§4.1",
			fmt.Sprintf("anchored audit event seq %d is missing from exported audit history (max seq %d)", matchedNet.Seq, maxSeq))
		return GuaranteeFailed
	}
	if !ctEqualString(gotHash, matchedNet.Hash) {
		res.addFailure(ErrAnchorHistoryMismatch, "anchor", "critical", scope, "audit_anchor", man.NetworkID, "CPS-013§4.1",
			fmt.Sprintf("exported audit event seq %d hash differs from external audit anchor", matchedNet.Seq))
		return GuaranteeFailed
	}
	if keyedOK {
		return GuaranteeHMACAnchored
	}
	return GuaranteeSelfConsistentOnly
}

func crossCheckExportCheckpoints(
	man exportManifest,
	auditEvents []AuditEventSnapshot,
	hasAuditTable bool,
	opts ExportVerifyOptions,
	res *VerificationResult,
) GuaranteeLevel {
	scope := scopeLabel(man.NetworkID)
	res.addCheck("export.external_checkpoints")

	hRes := DetectInconsistentHistoriesWithChain(opts.Checkpoints, auditEvents, opts.SigVerifier)
	res.merge(hRes)

	var maxAuditSeq int64
	for _, ev := range auditEvents {
		if ev.Seq > maxAuditSeq {
			maxAuditSeq = ev.Seq
		}
	}

	boundToExport := false
	for i, cp := range opts.Checkpoints {
		p := cp.Payload
		id := checkpointLabel(cp, i)
		if p.NetworkID != man.NetworkID {
			res.addFailure(ErrAnchorHistoryMismatch, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
				fmt.Sprintf("checkpoint %s targets network %q, expected exported network %q", id, scopeLabel(p.NetworkID), man.NetworkID))
			continue
		}
		if p.LedgerSeq > man.LedgerSeq {
			res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
				fmt.Sprintf("export ledger_seq %d is behind checkpoint %s ledger_seq %d", man.LedgerSeq, id, p.LedgerSeq))
			continue
		}
		if !hasAuditTable {
			if p.AuditSeq > 0 {
				res.addFailure(ErrAnchorHistoryMismatch, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
					fmt.Sprintf("export scope %q omits audit_events; cannot cryptographically bind checkpoint %s (audit_seq=%d)", man.Scope, id, p.AuditSeq))
			}
			continue
		}
		if p.AuditSeq == maxAuditSeq && p.LedgerSeq != man.LedgerSeq {
			res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", id, "LED-6",
				fmt.Sprintf("export ledger_seq %d conflicts with checkpoint %s ledger_seq %d at identical audit_seq %d",
					man.LedgerSeq, id, p.LedgerSeq, p.AuditSeq))
			continue
		}
		if p.AuditSeq > 0 {
			boundToExport = true
		}
	}

	if !hRes.OK || !boundToExport {
		return GuaranteeSelfConsistentOnly
	}
	return hRes.GuaranteeLevel
}

func loadExportPackageFiles(archivePath string, maxBytes int64, maxFiles int) (map[string][]byte, int64, error) {
	if strings.TrimSpace(archivePath) == "" {
		return nil, 0, fmt.Errorf("export archive path is required")
	}
	linfo, err := os.Lstat(archivePath)
	if err != nil {
		return nil, 0, fmt.Errorf("stat export package %s: %w", filepath.Base(archivePath), err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, 0, fmt.Errorf("export package %s must not be a symlink", filepath.Base(archivePath))
	}
	if linfo.IsDir() {
		return loadExportDirectory(archivePath, maxBytes, maxFiles)
	}
	if !linfo.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("export package %s must be a regular zip file or directory", filepath.Base(archivePath))
	}
	return loadExportZip(archivePath, linfo, maxBytes, maxFiles)
}

func loadExportZip(zipPath string, linfo os.FileInfo, maxBytes int64, maxFiles int) (map[string][]byte, int64, error) {
	if linfo.Size() > maxBytes {
		return nil, 0, fmt.Errorf("export zip %s exceeds maximum size (%d bytes)", filepath.Base(zipPath), maxBytes)
	}
	f, err := os.Open(zipPath)
	if err != nil {
		return nil, 0, fmt.Errorf("open export zip %s: %w", filepath.Base(zipPath), err)
	}
	defer func() { _ = f.Close() }()

	finfo, err := f.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("stat open export zip %s: %w", filepath.Base(zipPath), err)
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, 0, fmt.Errorf("export zip %s changed during open or is not a regular file", filepath.Base(zipPath))
	}
	if finfo.Size() > maxBytes {
		return nil, 0, fmt.Errorf("export zip %s exceeds maximum size (%d bytes)", filepath.Base(zipPath), maxBytes)
	}

	zr, err := zip.NewReader(f, finfo.Size())
	if err != nil {
		return nil, 0, fmt.Errorf("invalid zip archive %s: %w", filepath.Base(zipPath), err)
	}
	if len(zr.File) == 0 {
		return nil, 0, fmt.Errorf("export zip %s contains no files", filepath.Base(zipPath))
	}
	if len(zr.File) > maxFiles {
		return nil, 0, fmt.Errorf("export zip %s contains %d files, exceeding limit %d", filepath.Base(zipPath), len(zr.File), maxFiles)
	}

	files := make(map[string][]byte, len(zr.File))
	var totalBytes int64
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			return nil, 0, fmt.Errorf("export zip contains forbidden directory entry %q", zf.Name)
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			return nil, 0, fmt.Errorf("export zip contains forbidden symlink entry %q", zf.Name)
		}
		if zf.Mode()&os.ModeType != 0 {
			return nil, 0, fmt.Errorf("export zip contains non-regular entry %q", zf.Name)
		}
		if err := validateExportMemberName(zf.Name); err != nil {
			return nil, 0, fmt.Errorf("export zip member %q rejected: %w", zf.Name, err)
		}
		if _, dup := files[zf.Name]; dup {
			return nil, 0, fmt.Errorf("export zip contains duplicate member %q", zf.Name)
		}
		remaining := maxBytes - totalBytes
		if remaining < 0 {
			return nil, 0, fmt.Errorf("export zip exceeds maximum uncompressed size (%d bytes)", maxBytes)
		}
		if zf.UncompressedSize64 > uint64(remaining) { //nolint:gosec // G115: remaining is verified >= 0 above
			return nil, 0, fmt.Errorf("export zip member %q exceeds maximum uncompressed size (%d bytes)", zf.Name, maxBytes)
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, 0, fmt.Errorf("open zip member %q: %w", zf.Name, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, remaining+1))
		closeErr := rc.Close()
		if readErr != nil {
			return nil, 0, fmt.Errorf("read zip member %q: %w", zf.Name, readErr)
		}
		if closeErr != nil {
			return nil, 0, fmt.Errorf("close zip member %q: %w", zf.Name, closeErr)
		}
		if int64(len(data)) > remaining {
			return nil, 0, fmt.Errorf("export zip member %q exceeds maximum uncompressed size (%d bytes)", zf.Name, maxBytes)
		}
		totalBytes += int64(len(data))
		files[zf.Name] = data
	}
	return files, totalBytes, nil
}

func loadExportDirectory(dirPath string, maxBytes int64, maxFiles int) (map[string][]byte, int64, error) {
	root, err := os.OpenRoot(dirPath)
	if err != nil {
		return nil, 0, fmt.Errorf("open export directory %s: %w", filepath.Base(dirPath), err)
	}
	defer func() { _ = root.Close() }()

	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, 0, fmt.Errorf("read export directory %s: %w", filepath.Base(dirPath), err)
	}
	if len(entries) == 0 {
		return nil, 0, fmt.Errorf("export directory %s is empty", filepath.Base(dirPath))
	}
	if len(entries) > maxFiles {
		return nil, 0, fmt.Errorf("export directory %s contains %d entries, exceeding limit %d", filepath.Base(dirPath), len(entries), maxFiles)
	}

	files := make(map[string][]byte, len(entries))
	var totalBytes int64
	for _, entry := range entries {
		name := entry.Name()
		if err := validateExportMemberName(name); err != nil {
			return nil, 0, fmt.Errorf("export directory entry %q rejected: %w", name, err)
		}
		linfo, err := root.Lstat(name)
		if err != nil {
			return nil, 0, fmt.Errorf("lstat export file %q: %w", name, err)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			return nil, 0, fmt.Errorf("export directory contains forbidden symlink %q", name)
		}
		if !linfo.Mode().IsRegular() {
			return nil, 0, fmt.Errorf("export directory entry %q is not a regular file", name)
		}
		remaining := maxBytes - totalBytes
		if linfo.Size() > remaining {
			return nil, 0, fmt.Errorf("export file %q exceeds maximum total size (%d bytes)", name, maxBytes)
		}
		f, err := root.Open(name)
		if err != nil {
			return nil, 0, fmt.Errorf("open export file %q: %w", name, err)
		}
		finfo, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return nil, 0, fmt.Errorf("stat export file %q: %w", name, statErr)
		}
		if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
			_ = f.Close()
			return nil, 0, fmt.Errorf("export file %q changed during open or is not a regular file", name)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, remaining+1))
		closeErr := f.Close()
		if readErr != nil {
			return nil, 0, fmt.Errorf("read export file %q: %w", name, readErr)
		}
		if closeErr != nil {
			return nil, 0, fmt.Errorf("close export file %q: %w", name, closeErr)
		}
		if int64(len(data)) > remaining {
			return nil, 0, fmt.Errorf("export file %q exceeds maximum total size (%d bytes)", name, maxBytes)
		}
		totalBytes += int64(len(data))
		files[name] = data
	}
	return files, totalBytes, nil
}

// validateExportMemberName enforces flat, traversal-free member names matching
// Circula's export layout (internal/service/export.go checkFileName).
func validateExportMemberName(name string) error {
	if name == "" {
		return fmt.Errorf("empty export member name")
	}
	if strings.ContainsAny(name, "/\\:\x00") {
		return fmt.Errorf("export member %q contains forbidden path separator or colon", name)
	}
	if strings.HasPrefix(name, ".") || strings.Contains(name, "..") {
		return fmt.Errorf("export member %q contains forbidden dot/traversal segment", name)
	}
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" || filepath.Base(name) != name {
		return fmt.Errorf("export member %q is not a flat relative filename", name)
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] == 0x7f {
			return fmt.Errorf("export member %q contains control character", name)
		}
	}
	return nil
}

func decodeStrictTable[T any](raw json.RawMessage, dst *[]T) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return fmt.Errorf("table payload must be a JSON array")
	}
	return decodeStrictJSON(trimmed, dst)
}

func decodePolicyJSONStrictObject(raw string) (domain.Policy, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return domain.Policy{}, err
	}
	if fields == nil {
		return domain.Policy{}, fmt.Errorf("policy_json must be a JSON object")
	}
	for name, value := range fields {
		if strings.EqualFold(name, "default_credit_limit") && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return domain.Policy{}, fmt.Errorf("policy_json default_credit_limit must not be null")
		}
	}
	p := domain.DefaultPolicy()
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return domain.Policy{}, err
	}
	return p, nil
}

func checkFormattedTwin(res *VerificationResult, scope, entityType, entityID, col string, raw int64, formatted *string, decimals int) {
	if formatted == nil {
		res.addFailure(ErrInputInvalid, "input", "error", scope, entityType, entityID, "FR-090",
			fmt.Sprintf("%s %s missing %s_formatted twin", entityType, entityID, col))
		return
	}
	want := domain.FormatAmount(raw, decimals)
	if *formatted != want {
		res.addFailure(ErrBalanceMismatch, "ledger", "error", scope, entityType, entityID, "FR-090",
			fmt.Sprintf("%s %s %s_formatted %q != expected %q for %d", entityType, entityID, col, *formatted, want, raw))
	}
}

func checkOptionalFormattedTwin(res *VerificationResult, scope, entityType, entityID, col string, raw *int64, formatted *string, decimals int) {
	if raw == nil {
		if formatted != nil {
			res.addFailure(ErrInputInvalid, "input", "error", scope, entityType, entityID, "FR-090",
				fmt.Sprintf("%s %s has %s_formatted %q while %s is null", entityType, entityID, col, *formatted, col))
		}
		return
	}
	checkFormattedTwin(res, scope, entityType, entityID, col, *raw, formatted, decimals)
}
