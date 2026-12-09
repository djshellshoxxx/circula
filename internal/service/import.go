package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// ActNetworkImported is the audit action emitted after a single-network import
// commits into an empty target database (GOV-022).
const ActNetworkImported = "network.imported"

// Resource limits enforced on untrusted import ZIP archives before touching
// the database (GOV-022).
const (
	importMaxZipBytes          int64 = 32 << 20
	importMaxUncompressedBytes int64 = 64 << 20
	importMaxSingleFileBytes   int64 = 64 << 20
	importMaxManifestBytes     int64 = 1 << 20
	importMaxFiles                   = 32
	importMaxRows              int64 = 500_000
	importBalanceBound         int64 = 1 << 62
)

// ImportResult reports summary counts and source manifest identity after a
// successful single-network import.
type ImportResult struct {
	NetworkID      string       `json:"network_id"`
	Slug           string       `json:"slug"`
	Name           string       `json:"name"`
	Decimals       int          `json:"decimals"`
	Format         ExportFormat `json:"format"`
	SchemaVersion  int          `json:"schema_version"`
	LedgerSeq      int64        `json:"ledger_seq"`
	ManifestSHA256 string       `json:"manifest_sha256"`
	Members        int          `json:"members"`
	Accounts       int          `json:"accounts"`
	Listings       int          `json:"listings"`
	Transactions   int          `json:"transactions"`
	Entries        int          `json:"entries"`
	Disputes       int          `json:"disputes"`
	Policies       int          `json:"policies"`
	AuditEvents    int          `json:"audit_events"`
	Signals        int          `json:"signals"`
	Objections     int          `json:"objections"`
}

// ImportNetwork validates and imports a single ExportFull ZIP archive produced
// by Service.Export (FormatJSON or FormatCSV) into an empty target database in
// a single all-or-nothing transaction (GOV-022, Option A).
func (s *Service) ImportNetwork(ctx context.Context, actor domain.Actor, r io.ReaderAt, size int64) (*ImportResult, error) {
	if !actor.System {
		return nil, domain.Forbidden("system actor required")
	}
	if r == nil || size <= 0 || size > importMaxZipBytes {
		return nil, domain.Invalid("archive", "must be a non-empty zip archive within size bounds")
	}

	files, err := readImportArchive(r, size)
	if err != nil {
		return nil, err
	}
	man, manifestSHA, err := parseAndVerifyManifest(files)
	if err != nil {
		return nil, err
	}
	tables, err := decodeExportTables(man, files)
	if err != nil {
		return nil, err
	}
	bundle, counts, err := buildImportBundle(man, tables)
	if err != nil {
		return nil, err
	}

	netID := bundle.Network.ID
	err = s.update(ctx, func(tx store.Tx) error {
		empty, err := tx.IsDatabaseEmpty()
		if err != nil {
			return err
		}
		if !empty {
			return domain.InvalidState("target database is not empty")
		}
		if err := tx.ImportNetwork(bundle); err != nil {
			return err
		}

		repLedger, err := integrity.CheckLedger(tx, netID, integrity.Options{})
		if err != nil {
			return err
		}
		if len(repLedger.Findings) > 0 {
			return domain.Invalid("ledger", strings.Join(repLedger.Findings, "; "))
		}
		repAudit, err := integrity.CheckAudit(tx, netID, integrity.Options{})
		if err != nil {
			return err
		}
		if len(repAudit.Findings) > 0 {
			return domain.Invalid("audit", strings.Join(repAudit.Findings, "; "))
		}

		if err := s.emit(tx, netID, "", actor.RequestID, auditEntry{
			Type:       domain.ActorSystem,
			Action:     ActNetworkImported,
			TargetType: "network",
			TargetID:   netID,
			Reason:     "network import",
			After: map[string]any{
				"network_id":      netID,
				"manifest_sha256": manifestSHA,
				"ledger_seq":      man.LedgerSeq,
				"format":          string(man.Format),
			},
		}); err != nil {
			return err
		}

		repFinal, err := integrity.CheckAudit(tx, netID, integrity.Options{})
		if err != nil {
			return err
		}
		if len(repFinal.Findings) > 0 {
			return domain.Invalid("audit", strings.Join(repFinal.Findings, "; "))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	counts.NetworkID = netID
	counts.Slug = bundle.Network.Slug
	counts.Name = bundle.Network.Name
	counts.Decimals = man.Decimals
	counts.Format = man.Format
	counts.SchemaVersion = man.SchemaVersion
	counts.LedgerSeq = man.LedgerSeq
	counts.ManifestSHA256 = manifestSHA
	return &counts, nil
}

type archiveEntry struct {
	data   []byte
	sha256 string
}

func readImportArchive(r io.ReaderAt, size int64) (map[string]archiveEntry, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, domain.Invalid("archive", fmt.Sprintf("invalid zip archive: %v", err))
	}
	if len(zr.File) == 0 || len(zr.File) > importMaxFiles {
		return nil, domain.Invalid("archive", "unexpected archive entry count")
	}

	out := make(map[string]archiveEntry, len(zr.File))
	var totalUncompressed int64
	for _, zf := range zr.File {
		if err := validateArchiveEntryHeader(zf); err != nil {
			return nil, err
		}
		if _, dup := out[zf.Name]; dup {
			return nil, domain.Invalid("archive", fmt.Sprintf("duplicate archive entry %q", zf.Name))
		}
		remaining := importMaxUncompressedBytes - totalUncompressed
		limit := min(importMaxSingleFileBytes, remaining)
		if zf.Name == "manifest.json" {
			limit = min(limit, importMaxManifestBytes)
		}
		if limit <= 0 || zf.UncompressedSize64 > uint64(limit) {
			return nil, domain.Invalid("archive", fmt.Sprintf("entry %q exceeds uncompressed size bounds", zf.Name))
		}

		rc, err := zf.Open()
		if err != nil {
			return nil, domain.Invalid("archive", fmt.Sprintf("open %q: %v", zf.Name, err))
		}
		data, err := io.ReadAll(io.LimitReader(rc, limit+1))
		_ = rc.Close()
		if err != nil {
			return nil, domain.Invalid("archive", fmt.Sprintf("read %q: %v", zf.Name, err))
		}
		if int64(len(data)) > limit {
			return nil, domain.Invalid("archive", fmt.Sprintf("entry %q exceeds uncompressed size limit", zf.Name))
		}
		totalUncompressed += int64(len(data))
		if totalUncompressed > importMaxUncompressedBytes {
			return nil, domain.Invalid("archive", "archive total uncompressed size exceeds limit")
		}
		sum := sha256.Sum256(data)
		out[zf.Name] = archiveEntry{data: data, sha256: hex.EncodeToString(sum[:])}
	}
	return out, nil
}

func validateArchiveEntryHeader(zf *zip.File) error {
	name := zf.Name
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsRune(name, '\x00') {
		return domain.Invalid("archive", fmt.Sprintf("unsafe entry name %q", name))
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] == 0x7f {
			return domain.Invalid("archive", fmt.Sprintf("control character in entry name %q", name))
		}
	}
	if strings.Contains(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") || filepath.Base(name) != name {
		return domain.Invalid("archive", fmt.Sprintf("path traversal in entry name %q", name))
	}
	fi := zf.FileInfo()
	if fi.IsDir() || zf.Mode()&fs.ModeSymlink != 0 {
		return domain.Invalid("archive", fmt.Sprintf("unsupported entry type %q", name))
	}
	return nil
}

var coreExportTables = []store.ExportTable{
	store.TblMembers,
	store.TblRoles,
	store.TblAccounts,
	store.TblListings,
	store.TblTransactions,
	store.TblStatusEvents,
	store.TblEntries,
	store.TblDisputes,
	store.TblPolicies,
	store.TblAudit,
}

var allowedExportTables = map[store.ExportTable]bool{
	store.TblMembers:      true,
	store.TblRoles:        true,
	store.TblAccounts:     true,
	store.TblListings:     true,
	store.TblTransactions: true,
	store.TblStatusEvents: true,
	store.TblEntries:      true,
	store.TblDisputes:     true,
	store.TblPolicies:     true,
	store.TblAudit:        true,
	store.TblSignals:      true,
	store.TblObjections:   true,
}

func parseAndVerifyManifest(files map[string]archiveEntry) (*Manifest, string, error) {
	mfEntry, ok := files["manifest.json"]
	if !ok {
		return nil, "", domain.Invalid("manifest", "missing manifest.json")
	}
	var man Manifest
	if err := decodeStrictJSON(mfEntry.data, &man); err != nil {
		return nil, "", domain.Invalid("manifest", fmt.Sprintf("invalid manifest.json: %v", err))
	}
	if man.SchemaVersion != ExportSchemaVersion {
		return nil, "", domain.Invalid("manifest.schema_version", fmt.Sprintf("unsupported schema version %d", man.SchemaVersion))
	}
	if man.Scope != ExportFull {
		return nil, "", domain.Invalid("manifest.scope", fmt.Sprintf("unsupported scope %q; full export required", man.Scope))
	}
	if man.Format != FormatJSON && man.Format != FormatCSV {
		return nil, "", domain.Invalid("manifest.format", fmt.Sprintf("unsupported format %q", man.Format))
	}
	if strings.TrimSpace(man.NetworkID) == "" || strings.ContainsAny(man.NetworkID, " \t\r\n") {
		return nil, "", domain.Invalid("manifest.network_id", "invalid network_id")
	}
	if man.Decimals < 0 || man.Decimals > domain.MaxDecimals {
		return nil, "", domain.Invalid("manifest.decimals", "decimals out of range")
	}
	if man.LedgerSeq < 0 || man.GeneratedAt.IsZero() {
		return nil, "", domain.Invalid("manifest", "invalid ledger_seq or generated_at")
	}
	if man.Reconciliation == nil || man.Reconciliation.Accounts == nil {
		return nil, "", domain.Invalid("manifest.reconciliation", "full export requires reconciliation")
	}
	if len(man.Files) == 0 {
		return nil, "", domain.Invalid("manifest.files", "no files listed")
	}

	listed := make(map[string]ManifestFile, len(man.Files))
	var totalRows int64
	for _, mf := range man.Files {
		if mf.Name == "" || mf.Name == "manifest.json" {
			return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("invalid file entry %q", mf.Name))
		}
		if _, dup := listed[mf.Name]; dup {
			return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("duplicate file entry %q", mf.Name))
		}
		if mf.Rows < 0 || mf.Rows > importMaxRows {
			return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("row count out of bounds for %q", mf.Name))
		}
		totalRows += mf.Rows
		if totalRows > importMaxRows {
			return nil, "", domain.Invalid("manifest.files", "total row count exceeds limit")
		}
		ae, exists := files[mf.Name]
		if !exists {
			return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("missing file %q", mf.Name))
		}
		if int64(len(ae.data)) != mf.Bytes {
			return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("byte length mismatch for %q", mf.Name))
		}
		if !strings.EqualFold(ae.sha256, mf.SHA256) {
			return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("sha256 mismatch for %q", mf.Name))
		}
		listed[mf.Name] = mf
	}

	for name := range files {
		if name == "manifest.json" {
			continue
		}
		if _, ok := listed[name]; !ok {
			return nil, "", domain.Invalid("archive", fmt.Sprintf("unexpected archive file %q", name))
		}
	}

	switch man.Format {
	case FormatJSON:
		if len(listed) != 1 {
			return nil, "", domain.Invalid("manifest.files", "json full export must contain only full.json")
		}
		if _, ok := listed["full.json"]; !ok {
			return nil, "", domain.Invalid("manifest.files", "missing full.json")
		}
	case FormatCSV:
		for _, tbl := range coreExportTables {
			if _, ok := listed[string(tbl)+".csv"]; !ok {
				return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("missing %s.csv", tbl))
			}
		}
		for name := range listed {
			if !strings.HasSuffix(name, ".csv") {
				return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("unexpected non-csv entry %q", name))
			}
			tbl := store.ExportTable(strings.TrimSuffix(name, ".csv"))
			if !allowedExportTables[tbl] {
				return nil, "", domain.Invalid("manifest.files", fmt.Sprintf("unexpected table file %q", name))
			}
		}
	}

	return &man, mfEntry.sha256, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing JSON tokens")
	}
	return nil
}

type tableCell struct {
	text  string
	num   *int64
	isNil bool
}

type importRow map[string]tableCell

type fullJSONDoc struct {
	SchemaVersion int                          `json:"schema_version"`
	NetworkID     string                       `json:"network_id"`
	Scope         ExportScope                  `json:"scope"`
	Decimals      int                          `json:"decimals"`
	LedgerSeq     int64                        `json:"ledger_seq"`
	GeneratedAt   time.Time                    `json:"generated_at"`
	Tables        map[string][]json.RawMessage `json:"tables"`
}

func decodeExportTables(man *Manifest, files map[string]archiveEntry) (map[store.ExportTable][]importRow, error) {
	if man.Format == FormatJSON {
		return decodeFullJSON(man, files["full.json"].data)
	}
	return decodeCSVTables(man, files)
}

func decodeFullJSON(man *Manifest, data []byte) (map[store.ExportTable][]importRow, error) {
	if !utf8.Valid(data) {
		return nil, domain.Invalid("full.json", "must be valid UTF-8")
	}
	var doc fullJSONDoc
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, domain.Invalid("full.json", fmt.Sprintf("malformed json: %v", err))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, domain.Invalid("full.json", "trailing JSON data")
	}
	if doc.SchemaVersion != man.SchemaVersion || doc.NetworkID != man.NetworkID ||
		doc.Scope != man.Scope || doc.Decimals != man.Decimals || doc.LedgerSeq != man.LedgerSeq {
		return nil, domain.Invalid("full.json", "header metadata does not match manifest")
	}

	for _, tbl := range coreExportTables {
		if _, ok := doc.Tables[string(tbl)]; !ok {
			return nil, domain.Invalid("full.json", fmt.Sprintf("missing table %q", tbl))
		}
	}

	var totalRows int64
	out := make(map[store.ExportTable][]importRow, len(doc.Tables))
	for tblName, rawRows := range doc.Tables {
		tbl := store.ExportTable(tblName)
		if !allowedExportTables[tbl] {
			return nil, domain.Invalid("full.json", fmt.Sprintf("unexpected table %q", tblName))
		}
		totalRows += int64(len(rawRows))
		if totalRows > importMaxRows {
			return nil, domain.Invalid("full.json", "row count exceeds limit")
		}
		parsed := make([]importRow, 0, len(rawRows))
		for _, rr := range rawRows {
			row, err := decodeJSONRow(tbl, man.NetworkID, rr)
			if err != nil {
				return nil, err
			}
			parsed = append(parsed, row)
		}
		out[tbl] = parsed
	}
	if totalRows != man.Files[0].Rows {
		return nil, domain.Invalid("full.json", "row count does not match manifest")
	}
	return out, nil
}

func decodeJSONRow(tbl store.ExportTable, netID string, raw json.RawMessage) (importRow, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, domain.Invalid(string(tbl), fmt.Sprintf("malformed row: %v", err))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, domain.Invalid(string(tbl), "trailing JSON tokens in row")
	}
	if m == nil {
		return nil, domain.Invalid(string(tbl), "null row")
	}
	spec := tableSpecs[tbl]
	row := make(importRow, len(m))
	for k, v := range m {
		if k == "network_id" {
			s, ok := v.(string)
			if !ok || s != netID {
				return nil, domain.Invalid(string(tbl), fmt.Sprintf("foreign network_id %v", v))
			}
			continue
		}
		kind, known := spec.colKind(k)
		if !known {
			return nil, domain.Invalid(string(tbl), fmt.Sprintf("unexpected column %q", k))
		}
		cell, err := parseJSONCell(tbl, k, kind, v)
		if err != nil {
			return nil, err
		}
		row[k] = cell
	}
	for _, req := range spec.required {
		if _, ok := row[req]; !ok {
			return nil, domain.Invalid(string(tbl), fmt.Sprintf("missing column %q", req))
		}
	}
	return row, nil
}

func parseJSONCell(tbl store.ExportTable, col string, kind colKind, v any) (tableCell, error) {
	if v == nil {
		if !kind.nullable() {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q cannot be null", col))
		}
		return tableCell{isNil: true}, nil
	}
	switch kind {
	case colStr, colAuditStr, colFormatted:
		s, ok := v.(string)
		if !ok {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q must be string", col))
		}
		return tableCell{text: s}, nil
	case colFormattedNullable:
		s, ok := v.(string)
		if !ok {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q must be string or null", col))
		}
		return tableCell{text: s}, nil
	case colInt, colIntNullable:
		num, ok := v.(json.Number)
		if !ok {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q must be integer", col))
		}
		n, err := parseStrictInt64(num.String())
		if err != nil {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q invalid integer %q", col, num.String()))
		}
		return tableCell{num: &n}, nil
	default:
		return tableCell{}, domain.Invalid(string(tbl), "unknown column kind")
	}
}

func decodeCSVTables(man *Manifest, files map[string]archiveEntry) (map[store.ExportTable][]importRow, error) {
	out := make(map[store.ExportTable][]importRow, len(man.Files))
	var totalRows int64
	for _, mf := range man.Files {
		tbl := store.ExportTable(strings.TrimSuffix(mf.Name, ".csv"))
		data := files[mf.Name].data
		if !utf8.Valid(data) {
			return nil, domain.Invalid(mf.Name, "must be valid UTF-8")
		}
		cr := csv.NewReader(bytes.NewReader(data))
		recs, err := cr.ReadAll()
		if err != nil || len(recs) == 0 {
			return nil, domain.Invalid(mf.Name, fmt.Sprintf("invalid csv: %v", err))
		}
		dataRows := int64(len(recs) - 1)
		if dataRows != mf.Rows {
			return nil, domain.Invalid(mf.Name, "row count does not match manifest")
		}
		totalRows += dataRows
		if totalRows > importMaxRows {
			return nil, domain.Invalid(mf.Name, "row count exceeds limit")
		}
		parsed, err := decodeCSVRecords(tbl, man.NetworkID, recs[0], recs[1:])
		if err != nil {
			return nil, err
		}
		out[tbl] = parsed
	}
	return out, nil
}

func decodeCSVRecords(tbl store.ExportTable, netID string, header []string, records [][]string) ([]importRow, error) {
	spec := tableSpecs[tbl]
	if len(header) == 0 {
		return nil, domain.Invalid(string(tbl), "empty csv header")
	}
	seen := make(map[string]bool, len(header))
	kinds := make([]colKind, len(header))
	isNetCol := make([]bool, len(header))
	for i, col := range header {
		if seen[col] {
			return nil, domain.Invalid(string(tbl), fmt.Sprintf("duplicate column %q", col))
		}
		seen[col] = true
		if col == "network_id" {
			isNetCol[i] = true
			continue
		}
		k, ok := spec.colKind(col)
		if !ok {
			return nil, domain.Invalid(string(tbl), fmt.Sprintf("unexpected column %q", col))
		}
		kinds[i] = k
	}
	for _, req := range spec.required {
		if !seen[req] {
			return nil, domain.Invalid(string(tbl), fmt.Sprintf("missing column %q", req))
		}
	}

	out := make([]importRow, 0, len(records))
	for _, rec := range records {
		row := make(importRow, len(header))
		for i, col := range header {
			raw := rec[i]
			if isNetCol[i] {
				if raw != netID {
					return nil, domain.Invalid(string(tbl), fmt.Sprintf("foreign network_id %q", raw))
				}
				continue
			}
			cell, err := parseCSVCell(tbl, col, kinds[i], raw)
			if err != nil {
				return nil, err
			}
			row[col] = cell
		}
		out = append(out, row)
	}
	return out, nil
}

func parseCSVCell(tbl store.ExportTable, col string, kind colKind, raw string) (tableCell, error) {
	switch kind {
	case colStr, colFormatted:
		return tableCell{text: unneutralizeCSVCell(raw)}, nil
	case colAuditStr:
		// Keep raw value intact so AuditHash resolves formula-neutralized vs literal leading quotes.
		return tableCell{text: raw}, nil
	case colFormattedNullable:
		if raw == "" {
			return tableCell{isNil: true}, nil
		}
		return tableCell{text: unneutralizeCSVCell(raw)}, nil
	case colInt:
		if raw == "" {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q cannot be empty", col))
		}
		n, err := parseStrictInt64(raw)
		if err != nil {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q invalid integer %q", col, raw))
		}
		return tableCell{num: &n}, nil
	case colIntNullable:
		if raw == "" {
			return tableCell{isNil: true}, nil
		}
		n, err := parseStrictInt64(raw)
		if err != nil {
			return tableCell{}, domain.Invalid(string(tbl), fmt.Sprintf("column %q invalid integer %q", col, raw))
		}
		return tableCell{num: &n}, nil
	default:
		return tableCell{}, domain.Invalid(string(tbl), "unknown column kind")
	}
}

func unneutralizeCSVCell(s string) string {
	if len(s) < 2 || s[0] != '\'' {
		return s
	}
	rest := s[1:]
	if !plainNumber(rest) && (rest[0] == '=' || rest[0] == '+' || rest[0] == '-' || rest[0] == '@' || rest[0] == '\t' || rest[0] == '\r') {
		return rest
	}
	return s
}

func parseStrictInt64(s string) (int64, error) {
	if s == "" {
		return 0, errors.New("empty integer")
	}
	start := 0
	if s[0] == '-' {
		start = 1
	}
	if start == len(s) {
		return 0, errors.New("not an integer")
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("non-digit character")
		}
	}
	return strconv.ParseInt(s, 10, 64)
}

type colKind int

const (
	colStr colKind = iota + 1
	colAuditStr
	colInt
	colIntNullable
	colFormatted
	colFormattedNullable
)

func (k colKind) nullable() bool {
	return k == colIntNullable || k == colFormattedNullable
}

type tableSchema struct {
	required []string
	cols     map[string]colKind
}

func (s tableSchema) colKind(name string) (colKind, bool) {
	k, ok := s.cols[name]
	return k, ok
}

var tableSpecs = map[store.ExportTable]tableSchema{
	store.TblMembers: {
		required: []string{"id", "display_name", "status", "join_method", "default_flag", "joined_at", "departed_at"},
		cols: map[string]colKind{
			"id":                       colStr,
			"display_name":             colStr,
			"status":                   colStr,
			"join_method":              colStr,
			"default_flag":             colInt,
			"joined_at":                colInt,
			"departed_at":              colIntNullable,
			"limit_override":           colIntNullable,
			"limit_override_formatted": colFormattedNullable,
			"limit_override_until":     colIntNullable,
		},
	},
	store.TblRoles: {
		required: []string{"id", "member_id", "role", "granted_at", "granted_by", "revoked_at"},
		cols: map[string]colKind{
			"id":         colStr,
			"member_id":  colStr,
			"role":       colStr,
			"granted_at": colInt,
			"granted_by": colStr,
			"revoked_at": colIntNullable,
		},
	},
	store.TblAccounts: {
		required: []string{"id", "member_id", "is_system", "balance", "limit_override", "limit_override_until"},
		cols: map[string]colKind{
			"id":                       colStr,
			"member_id":                colStr,
			"is_system":                colInt,
			"balance":                  colInt,
			"balance_formatted":        colFormatted,
			"limit_override":           colIntNullable,
			"limit_override_formatted": colFormattedNullable,
			"limit_override_until":     colIntNullable,
		},
	},
	store.TblListings: {
		required: []string{"id", "member_id", "type", "title", "description", "price", "status", "created_at", "updated_at"},
		cols: map[string]colKind{
			"id":              colStr,
			"member_id":       colStr,
			"type":            colStr,
			"title":           colStr,
			"description":     colStr,
			"price":           colIntNullable,
			"price_formatted": colFormattedNullable,
			"status":          colStr,
			"created_at":      colInt,
			"updated_at":      colInt,
		},
	},
	store.TblTransactions: {
		required: []string{
			"id", "kind", "status", "payer_account_id", "payee_account_id",
			"amount", "listing_id", "note", "reason", "original_tx_id",
			"created_by", "accepted_by", "reversed_total", "proposed_at",
			"expires_at", "completed_at", "ledger_seq",
		},
		cols: map[string]colKind{
			"id":                       colStr,
			"kind":                     colStr,
			"status":                   colStr,
			"payer_account_id":         colStr,
			"payee_account_id":         colStr,
			"amount":                   colInt,
			"amount_formatted":         colFormatted,
			"listing_id":               colStr,
			"note":                     colStr,
			"reason":                   colStr,
			"original_tx_id":           colStr,
			"related_tx_id":            colStr,
			"created_by":               colStr,
			"accepted_by":              colStr,
			"reversed_total":           colInt,
			"reversed_total_formatted": colFormatted,
			"proposed_at":              colInt,
			"expires_at":               colIntNullable,
			"completed_at":             colIntNullable,
			"ledger_seq":               colInt,
		},
	},
	store.TblStatusEvents: {
		required: []string{"id", "tx_id", "from_status", "to_status", "actor_id", "request_id", "occurred_at"},
		cols: map[string]colKind{
			"id":          colStr,
			"tx_id":       colStr,
			"from_status": colStr,
			"to_status":   colStr,
			"actor_id":    colStr,
			"request_id":  colStr,
			"occurred_at": colInt,
		},
	},
	store.TblEntries: {
		required: []string{"id", "tx_id", "account_id", "amount", "ledger_seq", "posted_at"},
		cols: map[string]colKind{
			"id":               colStr,
			"tx_id":            colStr,
			"account_id":       colStr,
			"amount":           colInt,
			"amount_formatted": colFormatted,
			"ledger_seq":       colInt,
			"posted_at":        colInt,
		},
	},
	store.TblDisputes: {
		required: []string{
			"id", "tx_id", "opened_by", "category", "statement", "status",
			"outcome", "reversal_amount", "reviewer_id", "rationale",
			"opened_at", "decided_at",
		},
		cols: map[string]colKind{
			"id":                        colStr,
			"tx_id":                     colStr,
			"opened_by":                 colStr,
			"category":                  colStr,
			"statement":                 colStr,
			"status":                    colStr,
			"outcome":                   colStr,
			"reversal_amount":           colInt,
			"reversal_amount_formatted": colFormatted,
			"reviewer_id":               colStr,
			"rationale":                 colStr,
			"opened_at":                 colInt,
			"decided_at":                colIntNullable,
		},
	},
	store.TblPolicies: {
		required: []string{"version", "policy_json", "changed_by", "reason", "effective_at"},
		cols: map[string]colKind{
			"version":      colInt,
			"policy_json":  colStr,
			"changed_by":   colStr,
			"reason":       colStr,
			"effective_at": colInt,
		},
	},
	store.TblAudit: {
		required: []string{
			"id", "seq", "occurred_at", "actor_type", "actor_id", "action",
			"target_type", "target_id", "request_id", "idem_ref",
			"summary_before", "summary_after", "reason", "prev_hash", "hash",
		},
		cols: map[string]colKind{
			"id":             colStr,
			"seq":            colInt,
			"occurred_at":    colInt,
			"actor_type":     colStr,
			"actor_id":       colStr,
			"action":         colStr,
			"target_type":    colStr,
			"target_id":      colStr,
			"request_id":     colStr,
			"idem_ref":       colStr,
			"summary_before": colAuditStr,
			"summary_after":  colAuditStr,
			"reason":         colAuditStr,
			"prev_hash":      colStr,
			"hash":           colStr,
		},
	},
	store.TblSignals: {
		required: []string{
			"id", "kind", "member_id", "other_member_id", "period_start",
			"window_ms", "observed", "threshold", "raised_at",
			"resolved_at", "resolved_by", "outcome", "resolution_reason",
		},
		cols: map[string]colKind{
			"id":                colStr,
			"kind":              colStr,
			"member_id":         colStr,
			"other_member_id":   colStr,
			"period_start":      colInt,
			"window_ms":         colInt,
			"observed":          colInt,
			"threshold":         colInt,
			"raised_at":         colInt,
			"resolved_at":       colIntNullable,
			"resolved_by":       colStr,
			"outcome":           colStr,
			"resolution_reason": colStr,
		},
	},
	store.TblObjections: {
		required: []string{"id", "policy_version", "member_id", "reason", "created_at"},
		cols: map[string]colKind{
			"id":             colStr,
			"policy_version": colInt,
			"member_id":      colStr,
			"reason":         colStr,
			"created_at":     colInt,
		},
	},
}

func (r importRow) str(k string) string { return r[k].text }

func (r importRow) i64(k string) int64 { return *r[k].num }

func (r importRow) i64Ptr(k string) *int64 {
	c := r[k]
	if c.isNil || c.num == nil {
		return nil
	}
	v := *c.num
	return &v
}

func (r importRow) timeMS(k string) time.Time { return time.UnixMilli(*r[k].num).UTC() }

func (r importRow) timePtr(k string) *time.Time {
	c := r[k]
	if c.isNil || c.num == nil {
		return nil
	}
	t := time.UnixMilli(*c.num).UTC()
	return &t
}

type policyRecord struct {
	row store.ImportedPolicy
	pol domain.Policy
}

func buildImportBundle(man *Manifest, tables map[store.ExportTable][]importRow) (store.ImportBundle, ImportResult, error) {
	var res ImportResult
	netID := man.NetworkID

	policies, polByVer, policyAt, err := parsePolicies(man, tables[store.TblPolicies])
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	members, persons, memberIDs, memberPerson, err := parseMembers(netID, tables[store.TblMembers])
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	roles, err := parseRoles(tables[store.TblRoles], memberIDs)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	accounts, accMap, accToMember, err := parseAccounts(tables[store.TblAccounts], memberIDs)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	listings, listingIDs, err := parseListings(tables[store.TblListings], memberIDs)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	rawTxs, rawTxMap, err := parseTransactions(tables[store.TblTransactions], accMap, listingIDs, memberIDs)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	rawEntries, entriesByTx, err := parseEntries(man, tables[store.TblEntries], accMap, rawTxMap)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	statusEvents, err := parseStatusEvents(tables[store.TblStatusEvents], rawTxMap)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	signals, signalMap, err := parseSignals(tables[store.TblSignals], memberIDs)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	objections, objMap, err := parseObjections(tables[store.TblObjections], memberIDs, polByVer)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	rawDisputes, dispMap, err := parseRawDisputes(tables[store.TblDisputes], rawTxMap, memberIDs)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	auditEvents, erasures, limitHistory, disputePolVer, netMeta, err := parseAndVerifyAudit(
		man, tables[store.TblAudit], memberIDs, memberPerson, accToMember, rawTxMap, dispMap, signalMap, objMap,
	)
	if err != nil {
		return store.ImportBundle{}, res, err
	}
	// Mark erased person rows with !erased placeholder credentials.
	erasedSet := make(map[string]bool, len(erasures))
	for _, er := range erasures {
		erasedSet[er.PersonID] = true
	}
	for i := range persons {
		if erasedSet[persons[i].ID] {
			persons[i].Login = "erased-" + persons[i].ID
			persons[i].PasswordHash = "!erased"
		}
	}

	disputes, err := bindDisputePolicies(rawDisputes, disputePolVer, polByVer, policyAt)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	orderedTxs, err := validateAndAssembleTransactions(man, rawTxs, entriesByTx, accMap, policyAt)
	if err != nil {
		return store.ImportBundle{}, res, err
	}

	if err := verifyReconciliationAndAttachCreditChecks(man, accounts, accMap, rawEntries, orderedTxs, limitHistory, policyAt); err != nil {
		return store.ImportBundle{}, res, err
	}

	slug := netMeta.slug
	if slug == "" {
		short := strings.ReplaceAll(netID, "-", "")
		if len(short) > 8 {
			short = short[:8]
		}
		slug = "imported-" + strings.ToLower(short)
	}
	createdAt := netMeta.createdAt
	if createdAt.IsZero() {
		createdAt = policies[0].EffectiveAt
	}
	status := netMeta.status
	if status == "" {
		status = domain.NetworkSetup
		for _, tx := range orderedTxs {
			if tx.LedgerSeq > 0 {
				status = domain.NetworkActive
				break
			}
		}
	}

	bundle := store.ImportBundle{
		Network: &domain.Network{
			ID:        netID,
			Name:      slug,
			Slug:      slug,
			Status:    status,
			LedgerSeq: man.LedgerSeq,
			CreatedAt: createdAt,
		},
		Policies:     policies,
		Persons:      persons,
		Members:      members,
		Erasures:     erasures,
		Roles:        roles,
		Accounts:     accounts,
		Listings:     listings,
		Transactions: orderedTxs,
		StatusEvents: statusEvents,
		Disputes:     disputes,
		AuditEvents:  auditEvents,
		Signals:      signals,
		Objections:   objections,
	}

	res.Members = len(members)
	res.Accounts = len(accounts)
	res.Listings = len(listings)
	res.Transactions = len(orderedTxs)
	res.Entries = len(rawEntries)
	res.Disputes = len(disputes)
	res.Policies = len(policies)
	res.AuditEvents = len(auditEvents)
	res.Signals = len(signals)
	res.Objections = len(objections)
	return bundle, res, nil
}

type policyLookupFn func(time.Time) (domain.Policy, int, bool)

func parsePolicies(man *Manifest, rows []importRow) ([]store.ImportedPolicy, map[int]policyRecord, policyLookupFn, error) {
	if len(rows) == 0 {
		return nil, nil, nil, domain.Invalid("network_policies", "at least one policy version is required")
	}
	out := make([]store.ImportedPolicy, 0, len(rows))
	byVer := make(map[int]policyRecord, len(rows))
	for _, r := range rows {
		v64 := r.i64("version")
		if v64 <= 0 || v64 > 1_000_000 {
			return nil, nil, nil, domain.Invalid("network_policies.version", "invalid policy version")
		}
		v := int(v64)
		if _, dup := byVer[v]; dup {
			return nil, nil, nil, domain.Invalid("network_policies.version", fmt.Sprintf("duplicate policy version %d", v))
		}
		pj := r.str("policy_json")
		pol := domain.DefaultPolicy()
		if err := json.Unmarshal([]byte(pj), &pol); err != nil {
			return nil, nil, nil, domain.Invalid("network_policies.policy_json", fmt.Sprintf("invalid json for v%d: %v", v, err))
		}
		if pol.Decimals != man.Decimals {
			return nil, nil, nil, domain.Invalid("network_policies.decimals", fmt.Sprintf("v%d decimals %d != manifest %d", v, pol.Decimals, man.Decimals))
		}
		if err := pol.Validate(); err != nil {
			return nil, nil, nil, domain.Invalid("network_policies.policy_json", fmt.Sprintf("v%d invalid policy: %v", v, err))
		}
		ip := store.ImportedPolicy{
			Version:     v,
			PolicyJSON:  pj,
			ChangedBy:   r.str("changed_by"),
			Reason:      r.str("reason"),
			EffectiveAt: r.timeMS("effective_at"),
		}
		out = append(out, ip)
		byVer[v] = policyRecord{row: ip, pol: pol}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })

	lookup := func(at time.Time) (domain.Policy, int, bool) {
		atMS := at.UTC().UnixMilli()
		for i := len(out) - 1; i >= 0; i-- {
			if out[i].EffectiveAt.UTC().UnixMilli() <= atMS {
				rec := byVer[out[i].Version]
				return rec.pol, out[i].Version, true
			}
		}
		return domain.Policy{}, 0, false
	}
	return out, byVer, lookup, nil
}

func deterministicPersonID(netID, memberID string) string {
	h := sha256.Sum256([]byte("circula-import-person\x00" + netID + "\x00" + memberID))
	h[6] = (h[6] & 0x0f) | 0x70
	h[8] = (h[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

func parseMembers(netID string, rows []importRow) ([]store.ImportedMember, []store.ImportedPerson, map[string]bool, map[string]string, error) {
	members := make([]store.ImportedMember, 0, len(rows))
	persons := make([]store.ImportedPerson, 0, len(rows))
	ids := make(map[string]bool, len(rows))
	memToPerson := make(map[string]string, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" || ids[id] {
			return nil, nil, nil, nil, domain.Invalid("members.id", fmt.Sprintf("invalid or duplicate member id %q", id))
		}
		ids[id] = true
		status := domain.MemberStatus(r.str("status"))
		switch status {
		case domain.MemberPending, domain.MemberActive, domain.MemberSuspended, domain.MemberDeparted:
		default:
			return nil, nil, nil, nil, domain.Invalid("members.status", fmt.Sprintf("invalid status %q", status))
		}
		df := r.i64("default_flag")
		if df != 0 && df != 1 {
			return nil, nil, nil, nil, domain.Invalid("members.default_flag", "must be 0 or 1")
		}
		joinedAt := r.timeMS("joined_at")
		pid := deterministicPersonID(netID, id)
		memToPerson[id] = pid
		persons = append(persons, store.ImportedPerson{
			ID:                 pid,
			Login:              "imported-" + strings.ToLower(id),
			PasswordHash:       "!imported",
			CreatedAt:          joinedAt,
			MustChangePassword: true,
		})
		members = append(members, store.ImportedMember{
			ID:          id,
			PersonID:    pid,
			DisplayName: r.str("display_name"),
			Status:      status,
			JoinMethod:  r.str("join_method"),
			DefaultFlag: df == 1,
			JoinedAt:    joinedAt,
			DepartedAt:  r.timePtr("departed_at"),
		})
	}
	return members, persons, ids, memToPerson, nil
}

func parseRoles(rows []importRow, memberIDs map[string]bool) ([]store.ImportedRole, error) {
	seen := make(map[string]bool, len(rows))
	out := make([]store.ImportedRole, 0, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" || seen[id] {
			return nil, domain.Invalid("role_assignments.id", fmt.Sprintf("invalid or duplicate role id %q", id))
		}
		seen[id] = true
		mid := r.str("member_id")
		if !memberIDs[mid] {
			return nil, domain.Invalid("role_assignments.member_id", fmt.Sprintf("unknown member %q", mid))
		}
		role := domain.Role(r.str("role"))
		if role != domain.RoleAdmin && role != domain.RoleReviewer {
			return nil, domain.Invalid("role_assignments.role", fmt.Sprintf("invalid role %q", role))
		}
		out = append(out, store.ImportedRole{
			ID:        id,
			MemberID:  mid,
			Role:      role,
			GrantedAt: r.timeMS("granted_at"),
			GrantedBy: r.str("granted_by"),
			RevokedAt: r.timePtr("revoked_at"),
		})
	}
	return out, nil
}

func parseAccounts(rows []importRow, memberIDs map[string]bool) ([]store.ImportedAccount, map[string]*store.ImportedAccount, map[string]string, error) {
	out := make([]store.ImportedAccount, 0, len(rows))
	byID := make(map[string]*store.ImportedAccount, len(rows))
	accToMem := make(map[string]string, len(rows))
	memAcc := make(map[string]bool, len(rows))
	sysCount := 0
	for _, r := range rows {
		id := r.str("id")
		if id == "" || byID[id] != nil {
			return nil, nil, nil, domain.Invalid("accounts.id", fmt.Sprintf("invalid or duplicate account id %q", id))
		}
		isSys := r.i64("is_system")
		if isSys != 0 && isSys != 1 {
			return nil, nil, nil, domain.Invalid("accounts.is_system", "must be 0 or 1")
		}
		mid := r.str("member_id")
		if isSys == 1 {
			if mid != "" {
				return nil, nil, nil, domain.Invalid("accounts.member_id", "system account must have empty member_id")
			}
			sysCount++
		} else {
			if !memberIDs[mid] {
				return nil, nil, nil, domain.Invalid("accounts.member_id", fmt.Sprintf("unknown member %q", mid))
			}
			if memAcc[mid] {
				return nil, nil, nil, domain.Invalid("accounts.member_id", fmt.Sprintf("duplicate account for member %q", mid))
			}
			memAcc[mid] = true
			accToMem[id] = mid
		}
		bal := r.i64("balance")
		if bal > importBalanceBound || bal < -importBalanceBound {
			return nil, nil, nil, domain.Invalid("accounts.balance", "balance out of bounds")
		}
		ov := r.i64Ptr("limit_override")
		if ov != nil && *ov < 0 {
			return nil, nil, nil, domain.Invalid("accounts.limit_override", "cannot be negative")
		}
		ovUntil := r.timePtr("limit_override_until")
		if ovUntil != nil && ov == nil {
			return nil, nil, nil, domain.Invalid("accounts.limit_override_until", "requires limit_override")
		}
		ia := store.ImportedAccount{
			ID:                 id,
			MemberID:           mid,
			IsSystem:           isSys == 1,
			Balance:            bal,
			LimitOverride:      ov,
			LimitOverrideUntil: ovUntil,
		}
		out = append(out, ia)
		cp := ia
		byID[id] = &cp
	}
	if sysCount != 1 {
		return nil, nil, nil, domain.Invalid("accounts", fmt.Sprintf("expected exactly 1 system account, got %d", sysCount))
	}
	return out, byID, accToMem, nil
}

func parseListings(rows []importRow, memberIDs map[string]bool) ([]store.ImportedListing, map[string]bool, error) {
	seen := make(map[string]bool, len(rows))
	out := make([]store.ImportedListing, 0, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" || seen[id] {
			return nil, nil, domain.Invalid("listings.id", fmt.Sprintf("invalid or duplicate listing id %q", id))
		}
		seen[id] = true
		mid := r.str("member_id")
		if !memberIDs[mid] {
			return nil, nil, domain.Invalid("listings.member_id", fmt.Sprintf("unknown member %q", mid))
		}
		lt := domain.ListingType(r.str("type"))
		if lt != domain.ListingOffer && lt != domain.ListingRequest {
			return nil, nil, domain.Invalid("listings.type", fmt.Sprintf("invalid listing type %q", lt))
		}
		st := domain.ListingStatus(r.str("status"))
		if st != domain.ListingActive && st != domain.ListingPaused && st != domain.ListingArchived {
			return nil, nil, domain.Invalid("listings.status", fmt.Sprintf("invalid listing status %q", st))
		}
		price := r.i64Ptr("price")
		if price != nil && *price <= 0 {
			return nil, nil, domain.Invalid("listings.price", "price must be positive")
		}
		out = append(out, store.ImportedListing{
			ID:          id,
			MemberID:    mid,
			Type:        lt,
			Title:       r.str("title"),
			Description: r.str("description"),
			Price:       price,
			Status:      st,
			CreatedAt:   r.timeMS("created_at"),
			UpdatedAt:   r.timeMS("updated_at"),
		})
	}
	return out, seen, nil
}

func parseTransactions(rows []importRow, accMap map[string]*store.ImportedAccount, listingIDs, memberIDs map[string]bool) ([]store.ImportedTx, map[string]store.ImportedTx, error) {
	out := make([]store.ImportedTx, 0, len(rows))
	byID := make(map[string]store.ImportedTx, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" {
			return nil, nil, domain.Invalid("transactions.id", "empty transaction id")
		}
		if _, dup := byID[id]; dup {
			return nil, nil, domain.Invalid("transactions.id", fmt.Sprintf("duplicate transaction id %q", id))
		}
		kind := domain.TxKind(r.str("kind"))
		switch kind {
		case domain.KindTrade, domain.KindReversal, domain.KindAdjustment, domain.KindGrant:
		default:
			return nil, nil, domain.Invalid("transactions.kind", fmt.Sprintf("invalid kind %q", kind))
		}
		st := domain.TxStatus(r.str("status"))
		switch st {
		case domain.TxProposed, domain.TxCompleted, domain.TxDeclined, domain.TxCancelled,
			domain.TxExpired, domain.TxDisputed, domain.TxReversed:
		default:
			return nil, nil, domain.Invalid("transactions.status", fmt.Sprintf("invalid status %q", st))
		}
		payer, payee := r.str("payer_account_id"), r.str("payee_account_id")
		if accMap[payer] == nil || accMap[payee] == nil || payer == payee {
			return nil, nil, domain.Invalid("transactions", fmt.Sprintf("invalid accounts on transaction %q", id))
		}
		amount := r.i64("amount")
		revTotal := r.i64("reversed_total")
		if amount <= 0 || revTotal < 0 || revTotal > amount {
			return nil, nil, domain.Invalid("transactions", fmt.Sprintf("invalid amount/reversed_total on %q", id))
		}
		listingID := r.str("listing_id")
		if listingID != "" && !listingIDs[listingID] {
			return nil, nil, domain.Invalid("transactions.listing_id", fmt.Sprintf("unknown listing %q", listingID))
		}
		createdBy := r.str("created_by")
		if createdBy != "" && !memberIDs[createdBy] {
			return nil, nil, domain.Invalid("transactions.created_by", fmt.Sprintf("unknown member %q", createdBy))
		}
		acceptedBy := r.str("accepted_by")
		if acceptedBy != "" && !memberIDs[acceptedBy] {
			return nil, nil, domain.Invalid("transactions.accepted_by", fmt.Sprintf("unknown member %q", acceptedBy))
		}
		reason := r.str("reason")
		if kind != domain.KindTrade && reason == "" {
			return nil, nil, domain.Invalid("transactions.reason", fmt.Sprintf("reason required for kind %q", kind))
		}
		origID := r.str("original_tx_id")
		if (kind == domain.KindReversal) != (origID != "") {
			return nil, nil, domain.Invalid("transactions.original_tx_id", fmt.Sprintf("invalid original_tx_id for kind %q", kind))
		}
		relID := r.str("related_tx_id")
		if relID != "" && (kind != domain.KindAdjustment || relID == id) {
			return nil, nil, domain.Invalid("transactions.related_tx_id", fmt.Sprintf("invalid related_tx_id on %q", id))
		}
		itx := store.ImportedTx{
			ID:             id,
			Kind:           kind,
			Status:         st,
			PayerAccountID: payer,
			PayeeAccountID: payee,
			Amount:         amount,
			ListingID:      listingID,
			Note:           r.str("note"),
			Reason:         reason,
			OriginalTxID:   origID,
			RelatedTxID:    relID,
			CreatedBy:      createdBy,
			AcceptedBy:     acceptedBy,
			ReversedTotal:  revTotal,
			ProposedAt:     r.timeMS("proposed_at"),
			ExpiresAt:      r.timePtr("expires_at"),
			CompletedAt:    r.timePtr("completed_at"),
			LedgerSeq:      r.i64("ledger_seq"),
		}
		out = append(out, itx)
		byID[id] = itx
	}
	return out, byID, nil
}

func parseEntries(man *Manifest, rows []importRow, accMap map[string]*store.ImportedAccount, txMap map[string]store.ImportedTx) ([]store.ImportedEntry, map[string][]store.ImportedEntry, error) {
	seen := make(map[string]bool, len(rows))
	all := make([]store.ImportedEntry, 0, len(rows))
	byTx := make(map[string][]store.ImportedEntry, len(txMap))
	for _, r := range rows {
		id := r.str("id")
		if id == "" || seen[id] {
			return nil, nil, domain.Invalid("entries.id", fmt.Sprintf("invalid or duplicate entry id %q", id))
		}
		seen[id] = true
		txID := r.str("tx_id")
		if _, ok := txMap[txID]; !ok {
			return nil, nil, domain.Invalid("entries.tx_id", fmt.Sprintf("unknown tx %q", txID))
		}
		accID := r.str("account_id")
		if accMap[accID] == nil {
			return nil, nil, domain.Invalid("entries.account_id", fmt.Sprintf("unknown account %q", accID))
		}
		amt := r.i64("amount")
		if amt == 0 {
			return nil, nil, domain.Invalid("entries.amount", "entry amount cannot be 0")
		}
		seq := r.i64("ledger_seq")
		if seq <= 0 || seq > man.LedgerSeq {
			return nil, nil, domain.Invalid("entries.ledger_seq", fmt.Sprintf("ledger_seq %d out of range [1, %d]", seq, man.LedgerSeq))
		}
		ie := store.ImportedEntry{
			ID:        id,
			AccountID: accID,
			Amount:    amt,
			LedgerSeq: seq,
			PostedAt:  r.timeMS("posted_at"),
		}
		all = append(all, ie)
		byTx[txID] = append(byTx[txID], ie)
	}
	return all, byTx, nil
}

func statusOrderPhase(to string) int {
	switch to {
	case "proposed":
		return 0
	case "accepted":
		return 1
	case "completed", "declined", "cancelled", "expired":
		return 2
	case "disputed":
		return 3
	case "reversed":
		return 4
	default:
		return 5
	}
}

func parseStatusEvents(rows []importRow, txMap map[string]store.ImportedTx) ([]store.ImportedStatusEvent, error) {
	seen := make(map[string]bool, len(rows))
	out := make([]store.ImportedStatusEvent, 0, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" || seen[id] {
			return nil, domain.Invalid("transaction_status_events.id", fmt.Sprintf("invalid or duplicate id %q", id))
		}
		seen[id] = true
		txID := r.str("tx_id")
		if _, ok := txMap[txID]; !ok {
			return nil, domain.Invalid("transaction_status_events.tx_id", fmt.Sprintf("unknown tx %q", txID))
		}
		out = append(out, store.ImportedStatusEvent{
			ID:         id,
			TxID:       txID,
			FromStatus: r.str("from_status"),
			ToStatus:   r.str("to_status"),
			ActorID:    r.str("actor_id"),
			RequestID:  r.str("request_id"),
			OccurredAt: r.timeMS("occurred_at"),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].OccurredAt.Before(out[j].OccurredAt)
		}
		pi, pj := statusOrderPhase(out[i].ToStatus), statusOrderPhase(out[j].ToStatus)
		if pi != pj {
			return pi < pj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func parseSignals(rows []importRow, memberIDs map[string]bool) ([]store.ImportedSignal, map[string]store.ImportedSignal, error) {
	out := make([]store.ImportedSignal, 0, len(rows))
	byID := make(map[string]store.ImportedSignal, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" {
			return nil, nil, domain.Invalid("activity_signals.id", "empty signal id")
		}
		if _, dup := byID[id]; dup {
			return nil, nil, domain.Invalid("activity_signals.id", fmt.Sprintf("duplicate signal id %q", id))
		}
		kind := r.str("kind")
		if kind != domain.SignalVelocity && kind != domain.SignalReciprocal {
			return nil, nil, domain.Invalid("activity_signals.kind", fmt.Sprintf("invalid kind %q", kind))
		}
		mid, other := r.str("member_id"), r.str("other_member_id")
		if !memberIDs[mid] {
			return nil, nil, domain.Invalid("activity_signals.member_id", fmt.Sprintf("unknown member %q", mid))
		}
		if (kind == domain.SignalVelocity) != (other == "") {
			return nil, nil, domain.Invalid("activity_signals.other_member_id", "invalid other_member_id for kind")
		}
		if other != "" && (!memberIDs[other] || mid >= other) {
			return nil, nil, domain.Invalid("activity_signals.other_member_id", "invalid counterparty member")
		}
		winMS, obs, thr := r.i64("window_ms"), r.i64("observed"), r.i64("threshold")
		if winMS <= 0 || thr <= 0 || obs <= thr {
			return nil, nil, domain.Invalid("activity_signals", "invalid window_ms, observed, or threshold")
		}
		resolvedAt := r.timePtr("resolved_at")
		resolvedBy := r.str("resolved_by")
		outcome := r.str("outcome")
		resReason := r.str("resolution_reason")
		if resolvedAt != nil {
			if !memberIDs[resolvedBy] || (outcome != "no-action" && outcome != "action-taken") || strings.TrimSpace(resReason) == "" {
				return nil, nil, domain.Invalid("activity_signals", "incomplete resolved signal metadata")
			}
		} else if resolvedBy != "" || outcome != "" || resReason != "" {
			return nil, nil, domain.Invalid("activity_signals", "open signal has resolution metadata")
		}
		is := store.ImportedSignal{
			ID:               id,
			Kind:             kind,
			MemberID:         mid,
			OtherMemberID:    other,
			PeriodStart:      r.timeMS("period_start"),
			WindowMS:         winMS,
			Observed:         int(obs),
			Threshold:        int(thr),
			RaisedAt:         r.timeMS("raised_at"),
			ResolvedAt:       resolvedAt,
			ResolvedBy:       resolvedBy,
			Outcome:          outcome,
			ResolutionReason: resReason,
		}
		out = append(out, is)
		byID[id] = is
	}
	return out, byID, nil
}

func parseObjections(rows []importRow, memberIDs map[string]bool, polByVer map[int]policyRecord) ([]store.ImportedObjection, map[string]store.ImportedObjection, error) {
	out := make([]store.ImportedObjection, 0, len(rows))
	byID := make(map[string]store.ImportedObjection, len(rows))
	for _, r := range rows {
		id := r.str("id")
		if id == "" {
			return nil, nil, domain.Invalid("policy_objections.id", "empty objection id")
		}
		if _, dup := byID[id]; dup {
			return nil, nil, domain.Invalid("policy_objections.id", fmt.Sprintf("duplicate objection id %q", id))
		}
		mid := r.str("member_id")
		if !memberIDs[mid] {
			return nil, nil, domain.Invalid("policy_objections.member_id", fmt.Sprintf("unknown member %q", mid))
		}
		ver := int(r.i64("policy_version"))
		if _, ok := polByVer[ver]; !ok {
			return nil, nil, domain.Invalid("policy_objections.policy_version", fmt.Sprintf("unknown policy version %d", ver))
		}
		ioj := store.ImportedObjection{
			ID:            id,
			PolicyVersion: ver,
			MemberID:      mid,
			Reason:        r.str("reason"),
			CreatedAt:     r.timeMS("created_at"),
		}
		out = append(out, ioj)
		byID[id] = ioj
	}
	return out, byID, nil
}

func parseRawDisputes(rows []importRow, txMap map[string]store.ImportedTx, memberIDs map[string]bool) ([]store.ImportedDispute, map[string]store.ImportedDispute, error) {
	out := make([]store.ImportedDispute, 0, len(rows))
	byID := make(map[string]store.ImportedDispute, len(rows))
	liveTx := make(map[string]bool)
	for _, r := range rows {
		id := r.str("id")
		if id == "" {
			return nil, nil, domain.Invalid("disputes.id", "empty dispute id")
		}
		if _, dup := byID[id]; dup {
			return nil, nil, domain.Invalid("disputes.id", fmt.Sprintf("duplicate dispute id %q", id))
		}
		txID := r.str("tx_id")
		if _, ok := txMap[txID]; !ok {
			return nil, nil, domain.Invalid("disputes.tx_id", fmt.Sprintf("unknown tx %q", txID))
		}
		openedBy := r.str("opened_by")
		if !memberIDs[openedBy] {
			return nil, nil, domain.Invalid("disputes.opened_by", fmt.Sprintf("unknown member %q", openedBy))
		}
		st := domain.DisputeStatus(r.str("status"))
		switch st {
		case domain.DisputeOpen, domain.DisputeUnderReview, domain.DisputePostingPending:
			if liveTx[txID] {
				return nil, nil, domain.Invalid("disputes", fmt.Sprintf("multiple live disputes for tx %q", txID))
			}
			liveTx[txID] = true
		case domain.DisputeResolved, domain.DisputeWithdrawn:
		default:
			return nil, nil, domain.Invalid("disputes.status", fmt.Sprintf("invalid status %q", st))
		}
		var outPtr *domain.DisputeOutcome
		if outStr := r.str("outcome"); outStr != "" {
			o := domain.DisputeOutcome(outStr)
			switch o {
			case domain.OutcomeDismissed, domain.OutcomeUpheld, domain.OutcomePartiallyUpheld:
			default:
				return nil, nil, domain.Invalid("disputes.outcome", fmt.Sprintf("invalid outcome %q", o))
			}
			outPtr = &o
		}
		revAmt := r.i64("reversal_amount")
		if revAmt < 0 {
			return nil, nil, domain.Invalid("disputes.reversal_amount", "cannot be negative")
		}
		idisp := store.ImportedDispute{
			ID:             id,
			TxID:           txID,
			OpenedBy:       openedBy,
			Category:       r.str("category"),
			Statement:      r.str("statement"),
			Status:         st,
			Outcome:        outPtr,
			ReversalAmount: revAmt,
			ReviewerID:     r.str("reviewer_id"),
			Rationale:      r.str("rationale"),
			OpenedAt:       r.timeMS("opened_at"),
			DecidedAt:      r.timePtr("decided_at"),
		}
		out = append(out, idisp)
		byID[id] = idisp
	}
	return out, byID, nil
}

type limitChangeEvent struct {
	occurredAt     time.Time
	effectiveLimit int64
	hasOverride    bool
	hasExpiry      bool
}

type importedNetMeta struct {
	slug      string
	status    domain.NetworkStatus
	createdAt time.Time
}

func parseAndVerifyAudit(
	man *Manifest,
	rows []importRow,
	memberIDs map[string]bool,
	memberPerson map[string]string,
	accToMember map[string]string,
	txMap map[string]store.ImportedTx,
	dispMap map[string]store.ImportedDispute,
	signalMap map[string]store.ImportedSignal,
	objMap map[string]store.ImportedObjection,
) ([]*domain.AuditEvent, []store.ImportedErasure, map[string][]limitChangeEvent, map[string]int, importedNetMeta, error) {
	events := make([]*domain.AuditEvent, 0, len(rows))
	var erasures []store.ImportedErasure
	erasedSeen := map[string]bool{}
	limitHist := map[string][]limitChangeEvent{}
	disputePol := map[string]int{}
	paTarget := map[string]string{}
	var netMeta importedNetMeta

	sortedMembers := make([]string, 0, len(memberIDs))
	for id := range memberIDs {
		sortedMembers = append(sortedMembers, id)
	}
	sort.Strings(sortedMembers)

	seenIDs := make(map[string]bool, len(rows))
	prevHash := ""
	var expectedSeq int64 = 1

	for _, r := range rows {
		id := r.str("id")
		if id == "" || seenIDs[id] {
			return nil, nil, nil, nil, netMeta, domain.Invalid("audit_events.id", fmt.Sprintf("invalid or duplicate audit id %q", id))
		}
		seenIDs[id] = true
		seq := r.i64("seq")
		if seq != expectedSeq {
			return nil, nil, nil, nil, netMeta, domain.Invalid("audit_events.seq", fmt.Sprintf("expected seq %d, got %d", expectedSeq, seq))
		}
		expectedSeq++
		if r.str("prev_hash") != prevHash {
			return nil, nil, nil, nil, netMeta, domain.Invalid("audit_events.prev_hash", fmt.Sprintf("broken hash chain at seq %d", seq))
		}

		ev := &domain.AuditEvent{
			ID:            id,
			NetworkID:     man.NetworkID,
			Seq:           seq,
			OccurredAt:    r.timeMS("occurred_at"),
			ActorType:     domain.ActorType(r.str("actor_type")),
			ActorID:       r.str("actor_id"),
			Action:        r.str("action"),
			TargetType:    r.str("target_type"),
			TargetID:      r.str("target_id"),
			RequestID:     r.str("request_id"),
			IdemRef:       r.str("idem_ref"),
			SummaryBefore: r.str("summary_before"),
			SummaryAfter:  r.str("summary_after"),
			Reason:        r.str("reason"),
			PrevHash:      prevHash,
			Hash:          r.str("hash"),
		}

		if !resolveAuditEventHash(ev, man.Format, sortedMembers, accToMember, txMap, dispMap, signalMap, objMap, paTarget) {
			return nil, nil, nil, nil, netMeta, domain.Invalid("audit_events.hash", fmt.Sprintf("hash mismatch at seq %d (%s)", seq, ev.Action))
		}
		prevHash = ev.Hash
		events = append(events, ev)

		switch ev.Action {
		case domain.ActNetworkCreated:
			if ev.TargetID == man.NetworkID {
				netMeta.createdAt = ev.OccurredAt
				netMeta.status = domain.NetworkSetup
				if after, ok := parseJSONMap(ev.SummaryAfter); ok {
					if sl, ok := after["slug"].(string); ok && sl != "" {
						netMeta.slug = sl
					}
					if st, ok := after["status"].(string); ok && st != "" {
						netMeta.status = domain.NetworkStatus(st)
					}
				}
			}
		case domain.ActNetworkActivated:
			netMeta.status = domain.NetworkActive
		case domain.ActNetworkClosed:
			netMeta.status = domain.NetworkClosed
		case domain.ActAdjustmentPending:
			if after, ok := parseJSONMap(ev.SummaryAfter); ok {
				if m, ok := after["member"].(string); ok && m != "" {
					paTarget[ev.TargetID] = m
				}
			}
		case domain.ActMemberAnonymised:
			if ev.TargetType == "member" && memberIDs[ev.TargetID] && !erasedSeen[ev.TargetID] {
				erasedSeen[ev.TargetID] = true
				personErased := true
				if after, ok := parseJSONMap(ev.SummaryAfter); ok {
					if pe, ok := after["person_erased"].(bool); ok {
						personErased = pe
					}
				}
				erasures = append(erasures, store.ImportedErasure{
					MemberID:     ev.TargetID,
					PersonID:     memberPerson[ev.TargetID],
					ErasedAt:     ev.OccurredAt,
					PersonErased: personErased,
				})
			}
		case domain.ActLimitChanged:
			if ev.TargetType == "account" {
				if after, ok := parseJSONMap(ev.SummaryAfter); ok {
					eff, okEff := jsonInt64(after["effective_limit"])
					hasOv, okOv := after["override"].(bool)
					hasExp, okExp := after["expires"].(bool)
					if okEff && okOv && okExp {
						limitHist[ev.TargetID] = append(limitHist[ev.TargetID], limitChangeEvent{
							occurredAt:     ev.OccurredAt,
							effectiveLimit: eff,
							hasOverride:    hasOv,
							hasExpiry:      hasExp,
						})
					}
				}
			}
		case domain.ActDisputeOpened:
			if ev.TargetType == "dispute" {
				if after, ok := parseJSONMap(ev.SummaryAfter); ok {
					if pv, ok := jsonInt64(after["policy_version"]); ok && pv > 0 {
						disputePol[ev.TargetID] = int(pv)
					}
				}
			}
		}
	}
	return events, erasures, limitHist, disputePol, netMeta, nil
}

func resolveAuditEventHash(
	ev *domain.AuditEvent,
	format ExportFormat,
	sortedMembers []string,
	accToMember map[string]string,
	txMap map[string]store.ImportedTx,
	dispMap map[string]store.ImportedDispute,
	signalMap map[string]store.ImportedSignal,
	objMap map[string]store.ImportedObjection,
	paTarget map[string]string,
) bool {
	type textCombo struct{ before, after, reason string }
	combos := []textCombo{{ev.SummaryBefore, ev.SummaryAfter, ev.Reason}}
	if format == FormatCSV {
		ub, ua, ur := unneutralizeCSVCell(ev.SummaryBefore), unneutralizeCSVCell(ev.SummaryAfter), unneutralizeCSVCell(ev.Reason)
		if ub != ev.SummaryBefore || ua != ev.SummaryAfter || ur != ev.Reason {
			// Try un-neutralized variant first, then raw literal.
			combos = []textCombo{{ub, ua, ur}, {ev.SummaryBefore, ev.SummaryAfter, ev.Reason}}
		}
	}

	candidates := auditSubjectCandidates(ev, accToMember, txMap, dispMap, signalMap, objMap, paTarget)
	for _, tc := range combos {
		ev.SummaryBefore, ev.SummaryAfter, ev.Reason = tc.before, tc.after, tc.reason
		for _, subjs := range candidates {
			ev.SubjectIDs = subjs
			if integrity.AuditHash(ev) == ev.Hash {
				return true
			}
		}
		if len(sortedMembers) <= 500 {
			for _, mID := range sortedMembers {
				ev.SubjectIDs = []string{mID}
				if integrity.AuditHash(ev) == ev.Hash {
					return true
				}
			}
		}
	}
	return false
}

func auditSubjectCandidates(
	ev *domain.AuditEvent,
	accToMember map[string]string,
	txMap map[string]store.ImportedTx,
	dispMap map[string]store.ImportedDispute,
	signalMap map[string]store.ImportedSignal,
	objMap map[string]store.ImportedObjection,
	paTarget map[string]string,
) [][]string {
	out := [][]string{nil}
	addTxMembers := func(txID string) {
		tx, ok := txMap[txID]
		if !ok {
			return
		}
		pm, ym := accToMember[tx.PayerAccountID], accToMember[tx.PayeeAccountID]
		var pair []string
		if pm != "" {
			pair = append(pair, pm)
		}
		if ym != "" && ym != pm {
			pair = append(pair, ym)
		}
		if len(pair) > 0 {
			out = append(out, pair)
		}
		if len(pair) == 2 {
			out = append(out, []string{pair[0]}, []string{pair[1]})
		}
		if tx.CreatedBy != "" {
			out = append(out, []string{tx.CreatedBy})
		}
	}

	switch ev.TargetType {
	case "member":
		if ev.TargetID != "" {
			out = append(out, []string{ev.TargetID})
		}
	case "account":
		if m := accToMember[ev.TargetID]; m != "" {
			out = append(out, []string{m})
		}
	case "transaction":
		addTxMembers(ev.TargetID)
	case "dispute":
		if d, ok := dispMap[ev.TargetID]; ok {
			addTxMembers(d.TxID)
		}
	case "policy_objection":
		if o, ok := objMap[ev.TargetID]; ok {
			out = append(out, []string{o.MemberID})
		}
	case "pending_adjustment":
		if m := paTarget[ev.TargetID]; m != "" {
			out = append(out, []string{m})
		}
	case "activity_signal":
		if sig, ok := signalMap[ev.TargetID]; ok {
			if sig.OtherMemberID != "" {
				out = append(out, []string{sig.MemberID, sig.OtherMemberID}, []string{sig.MemberID}, []string{sig.OtherMemberID})
			} else {
				out = append(out, []string{sig.MemberID})
			}
		}
	}
	if ev.ActorID != "" {
		out = append(out, []string{ev.ActorID})
	}
	return out
}

func parseJSONMap(s string) (map[string]any, bool) {
	if s == "" {
		return nil, false
	}
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, false
	}
	return m, m != nil
}

func jsonInt64(v any) (int64, bool) {
	num, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	n, err := parseStrictInt64(num.String())
	return n, err == nil
}

func bindDisputePolicies(raw []store.ImportedDispute, fromAudit map[string]int, polByVer map[int]policyRecord, policyAt policyLookupFn) ([]store.ImportedDispute, error) {
	out := make([]store.ImportedDispute, len(raw))
	for i, d := range raw {
		ver := 0
		if v, ok := fromAudit[d.ID]; ok {
			if rec, exists := polByVer[v]; exists && rec.row.EffectiveAt.UnixMilli() <= d.OpenedAt.UnixMilli() {
				ver = v
			}
		}
		if ver == 0 {
			_, v, ok := policyAt(d.OpenedAt)
			if !ok {
				return nil, domain.Invalid("disputes", fmt.Sprintf("no policy in force at dispute %s opened_at", d.ID))
			}
			ver = v
		}
		d.PolicyVersion = ver
		out[i] = d
	}
	return out, nil
}

func validateAndAssembleTransactions(
	man *Manifest,
	raw []store.ImportedTx,
	entriesByTx map[string][]store.ImportedEntry,
	accMap map[string]*store.ImportedAccount,
	policyAt policyLookupFn,
) ([]store.ImportedTx, error) {
	byID := make(map[string]store.ImportedTx, len(raw))
	for _, tx := range raw {
		byID[tx.ID] = tx
	}

	// Topological sort ensuring parent original_tx_id / related_tx_id appear before dependents.
	state := make(map[string]int, len(raw)) // 0=unvisited, 1=visiting, 2=visited
	ordered := make([]store.ImportedTx, 0, len(raw))
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return domain.Invalid("transactions", "cyclic original_tx_id or related_tx_id")
		case 2:
			return nil
		}
		state[id] = 1
		tx := byID[id]
		for _, dep := range []string{tx.OriginalTxID, tx.RelatedTxID} {
			if dep == "" {
				continue
			}
			parent, ok := byID[dep]
			if !ok {
				return domain.Invalid("transactions", fmt.Sprintf("tx %q references missing tx %q", id, dep))
			}
			if parent.CompletedAt == nil || parent.LedgerSeq <= 0 ||
				(parent.Status != domain.TxCompleted && parent.Status != domain.TxDisputed && parent.Status != domain.TxReversed) {
				return domain.Invalid("transactions", fmt.Sprintf("tx %q references unposted parent %q", id, dep))
			}
			if dep == tx.RelatedTxID {
				p1, p2 := accMap[parent.PayerAccountID], accMap[parent.PayeeAccountID]
				c1, c2 := accMap[tx.PayerAccountID], accMap[tx.PayeeAccountID]
				if (c1.MemberID != "" && c1.MemberID != p1.MemberID && c1.MemberID != p2.MemberID) ||
					(c2.MemberID != "" && c2.MemberID != p1.MemberID && c2.MemberID != p2.MemberID) {
					return domain.Invalid("transactions.related_tx_id", fmt.Sprintf("adjustment %q exposes non-party member", id))
				}
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		ordered = append(ordered, tx)
		return nil
	}
	// Deterministic base sort before DFS.
	sort.Slice(raw, func(i, j int) bool { return raw[i].ID < raw[j].ID })
	for _, tx := range raw {
		if err := visit(tx.ID); err != nil {
			return nil, err
		}
	}

	for i := range ordered {
		tx := &ordered[i]
		ents := entriesByTx[tx.ID]
		isPosted := tx.Status == domain.TxCompleted || tx.Status == domain.TxDisputed || tx.Status == domain.TxReversed
		if !isPosted {
			if len(ents) != 0 || tx.CompletedAt != nil || tx.LedgerSeq != 0 {
				return nil, domain.Invalid("transactions", fmt.Sprintf("non-posted tx %q must have no entries or ledger_seq", tx.ID))
			}
			continue
		}
		if tx.CompletedAt == nil || tx.LedgerSeq <= 0 || tx.LedgerSeq > man.LedgerSeq {
			return nil, domain.Invalid("transactions", fmt.Sprintf("posted tx %q missing valid completed_at or ledger_seq", tx.ID))
		}
		if len(ents) != 2 {
			return nil, domain.Invalid("transactions", fmt.Sprintf("posted tx %q must have exactly 2 entries, got %d", tx.ID, len(ents)))
		}
		var sawPayer, sawPayee bool
		for _, e := range ents {
			if e.LedgerSeq != tx.LedgerSeq {
				return nil, domain.Invalid("entries.ledger_seq", fmt.Sprintf("entry %q seq mismatch with tx %q", e.ID, tx.ID))
			}
			if e.AccountID == tx.PayerAccountID && e.Amount == -tx.Amount {
				sawPayer = true
			} else if e.AccountID == tx.PayeeAccountID && e.Amount == tx.Amount {
				sawPayee = true
			}
		}
		if !sawPayer || !sawPayee {
			return nil, domain.Invalid("entries", fmt.Sprintf("tx %q entries do not balance payer/payee amounts", tx.ID))
		}
		if tx.Kind == domain.KindTrade {
			pol, polVer, ok := policyAt(*tx.CompletedAt)
			if !ok {
				return nil, domain.Invalid("transactions", fmt.Sprintf("no policy in force when trade %q completed", tx.ID))
			}
			dl := tx.CompletedAt.Add(time.Duration(pol.DisputeWindowDays) * 24 * time.Hour)
			tx.DisputeDeadlineAt = &dl
			tx.DisputePolicyVersion = &polVer
		}
		// Sort entries cleanly (payer negative first, payee positive second).
		sort.Slice(ents, func(a, b int) bool { return ents[a].Amount < ents[b].Amount })
		tx.Entries = ents
	}

	return ordered, nil
}

func verifyReconciliationAndAttachCreditChecks(
	man *Manifest,
	accounts []store.ImportedAccount,
	accMap map[string]*store.ImportedAccount,
	allEntries []store.ImportedEntry,
	orderedTxs []store.ImportedTx,
	limitHistory map[string][]limitChangeEvent,
	policyAt policyLookupFn,
) error {
	// Recompute zero-sum conservation using arbitrary-precision integers.
	var entrySum, acctSum big.Int
	var amtBig big.Int
	byAcct := make(map[string][]*store.ImportedEntry, len(accounts))
	for i := range orderedTxs {
		for j := range orderedTxs[i].Entries {
			ep := &orderedTxs[i].Entries[j]
			entrySum.Add(&entrySum, amtBig.SetInt64(ep.Amount))
			byAcct[ep.AccountID] = append(byAcct[ep.AccountID], ep)
		}
	}
	if !entrySum.IsInt64() || entrySum.Int64() != 0 {
		return domain.Invalid("reconciliation", fmt.Sprintf("entries do not sum to zero (%s)", entrySum.String()))
	}
	if int64(len(allEntries)) != man.Reconciliation.Entries {
		return domain.Invalid("reconciliation.entries", fmt.Sprintf("entry count %d != manifest %d", len(allEntries), man.Reconciliation.Entries))
	}
	if man.Reconciliation.EntrySum != 0 {
		return domain.Invalid("reconciliation.entry_sum", "manifest entry_sum must be 0")
	}

	// Verify per-account running balances and attach historical credit checks on negative entries.
	for _, acct := range accounts {
		list := byAcct[acct.ID]
		sort.Slice(list, func(i, j int) bool {
			if list[i].LedgerSeq != list[j].LedgerSeq {
				return list[i].LedgerSeq < list[j].LedgerSeq
			}
			return list[i].ID < list[j].ID
		})
		var bal big.Int
		hist := limitHistory[acct.ID]
		for _, ep := range list {
			if ep.Amount < 0 {
				if !bal.IsInt64() {
					return domain.Invalid("accounts.balance", "running balance overflow")
				}
				pol, polVer, ok := policyAt(ep.PostedAt)
				if !ok {
					return domain.Invalid("entries", fmt.Sprintf("no policy in force at entry %s posted_at", ep.ID))
				}
				var next big.Int
				next.Add(&bal, amtBig.SetInt64(ep.Amount))
				ov, ovUntil := resolveHistoricalOverride(acct, hist, ep.PostedAt, pol.DefaultCreditLimit, &next)
				effLimit := (&domain.Account{LimitOverride: ov, LimitOverrideExpires: ovUntil}).EffectiveLimit(pol.DefaultCreditLimit, ep.PostedAt)
				if !acct.IsSystem {
					var minimum big.Int
					minimum.SetInt64(-effLimit)
					if next.Cmp(&minimum) < 0 {
						return domain.Invalid("entries", fmt.Sprintf("entry %s leaves account %s below historical credit limit %d", ep.ID, acct.ID, effLimit))
					}
				}
				ep.CreditCheck = &store.PostingCreditCheck{
					EntryID:            ep.ID,
					NetworkID:          man.NetworkID,
					CheckedAt:          ep.PostedAt,
					PolicyVersion:      polVer,
					BalanceBefore:      bal.Int64(),
					IsSystem:           acct.IsSystem,
					LimitOverride:      ov,
					LimitOverrideUntil: ovUntil,
					EffectiveLimit:     effLimit,
				}
			}
			bal.Add(&bal, amtBig.SetInt64(ep.Amount))
		}
		if !bal.IsInt64() || bal.Int64() != acct.Balance {
			return domain.Invalid("accounts.balance", fmt.Sprintf("account %s balance %d != entry sum %s", acct.ID, acct.Balance, bal.String()))
		}
		acctSum.Add(&acctSum, amtBig.SetInt64(acct.Balance))
	}

	if !acctSum.IsInt64() || acctSum.Int64() != man.Reconciliation.BalanceTotal {
		return domain.Invalid("reconciliation.balance_total", fmt.Sprintf("balance total %s != manifest %d", acctSum.String(), man.Reconciliation.BalanceTotal))
	}

	// Verify sorted non-zero account digest matches manifest.reconciliation.accounts.
	sortedAccounts := append([]store.ImportedAccount(nil), accounts...)
	sort.Slice(sortedAccounts, func(i, j int) bool { return sortedAccounts[i].ID < sortedAccounts[j].ID })
	h := sha256.New()
	var nonzero int64
	for _, a := range sortedAccounts {
		if a.Balance != 0 {
			nonzero++
			_, _ = fmt.Fprintf(h, "%s,%d\n", a.ID, a.Balance)
		}
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if nonzero != man.Reconciliation.Accounts.NonZero || digest != man.Reconciliation.Accounts.SHA256 {
		return domain.Invalid("reconciliation.accounts", "account digest does not match manifest")
	}
	_ = accMap
	return nil
}

func resolveHistoricalOverride(acct store.ImportedAccount, hist []limitChangeEvent, postedAt time.Time, defaultLimit int64, nextBal *big.Int) (*int64, *time.Time) {
	if acct.IsSystem {
		return nil, nil
	}
	postedMS := postedAt.UTC().UnixMilli()
	hasLaterChange := false
	var latest *limitChangeEvent
	for i := range hist {
		evMS := hist[i].occurredAt.UTC().UnixMilli()
		if evMS <= postedMS {
			ev := hist[i]
			latest = &ev
		} else {
			hasLaterChange = true
		}
	}
	if !hasLaterChange {
		return acct.LimitOverride, acct.LimitOverrideUntil
	}
	if latest == nil || !latest.hasOverride {
		return nil, nil
	}
	// If the earlier override had an expiration timestamp that was overwritten
	// after postedAt, keep it only when it has no expiry or was still needed.
	if latest.hasExpiry && nextBal.Cmp(big.NewInt(-defaultLimit)) >= 0 {
		return nil, nil
	}
	v := latest.effectiveLimit
	return &v, nil
}
