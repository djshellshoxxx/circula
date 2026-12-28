package netimport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

var (
	sha256HexRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
	slugRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)
)

// VerifyArchive verifies a Circula full JSON export package located at path
// (either a .zip archive or an unpacked directory) without touching any
// database. It fails closed on archive safety violations, manifest/file
// mismatches, ledger reconciliation errors, or broken audit hash chains.
func VerifyArchive(path string, opts VerifyOptions) (*VerifiedArchive, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fail(ErrUnsafeArchive, "empty_path", "archive path is required")
	}
	fi, err := os.Lstat(path) // #nosec G703 -- path is an operator-supplied archive location; member paths inside are flat-name checked
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "open_failed", "cannot stat archive %q: %v", path, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		// Resolve the top-level target path with os.Stat while still rejecting
		// symlink members inside directories or ZIPs.
		fi, err = os.Stat(path) // #nosec G703 -- resolves top-level archive path only; inner members reject symlinks
		if err != nil {
			return nil, fail(ErrUnsafeArchive, "open_failed", "cannot stat archive %q: %v", path, err)
		}
	}
	if fi.IsDir() {
		src, err := openDirSource(path, opts)
		if err != nil {
			return nil, err
		}
		defer src.Close()
		return verifyPackageSource(src, opts)
	}
	if !fi.Mode().IsRegular() {
		return nil, fail(ErrUnsafeArchive, "not_regular", "archive path %q is neither a regular file nor a directory", path)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "bad_zip", "not a valid zip archive: %v", err)
	}
	defer func() { _ = zr.Close() }()
	return VerifyZipReader(&zr.Reader, opts)
}

// VerifyZipBytes verifies an in-memory .zip export archive. It is safe to call
// with arbitrary untrusted bytes (including from fuzz targets).
func VerifyZipBytes(data []byte, opts VerifyOptions) (*VerifiedArchive, error) {
	if len(data) == 0 {
		return nil, fail(ErrUnsafeArchive, "bad_zip", "empty zip archive")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "bad_zip", "not a valid zip archive: %v", err)
	}
	return VerifyZipReader(zr, opts)
}

// VerifyZipReader verifies an open *zip.Reader against all archive safety,
// manifest, reconciliation, and audit-chain invariants.
func VerifyZipReader(zr *zip.Reader, opts VerifyOptions) (*VerifiedArchive, error) {
	if zr == nil {
		return nil, fail(ErrUnsafeArchive, "bad_zip", "nil zip reader")
	}
	src, err := openZipSource(zr, opts)
	if err != nil {
		return nil, err
	}
	return verifyPackageSource(src, opts)
}

type packageSource struct {
	names     []string
	read      func(name string) ([]byte, error)
	closeFn   func()
	maxBytes  int64
	totalRead int64
}

func (s *packageSource) Close() {
	if s.closeFn != nil {
		s.closeFn()
	}
}

func (s *packageSource) readBounded(name string) ([]byte, error) {
	b, err := s.read(name)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > s.maxBytes-s.totalRead {
		return nil, fail(ErrArchiveTooLarge, "archive_too_large", "cumulative uncompressed size exceeds %d bytes", s.maxBytes)
	}
	s.totalRead += int64(len(b))
	return b, nil
}

// validMemberName enforces flat, portable package filenames and blocks path
// traversal, directory separators, Windows drive/stream colons, and NUL bytes.
func validMemberName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\:\x00")
}

func validIdentifier(s string) bool {
	return s != "" && !strings.ContainsAny(s, ",\r\n\x00")
}

func openZipSource(zr *zip.Reader, opts VerifyOptions) (*packageSource, error) {
	maxBytes := opts.maxBytes()
	maxFiles := opts.maxFiles()
	if len(zr.File) > maxFiles {
		return nil, fail(ErrArchiveTooLarge, "too_many_members", "zip archive contains %d members (max %d)", len(zr.File), maxFiles)
	}
	files := make(map[string]*zip.File, len(zr.File))
	names := make([]string, 0, len(zr.File))
	var declaredTotal uint64
	limitU64 := uint64(maxBytes) //nolint:gosec // G115: opts.maxBytes() always returns a strictly positive ceiling
	for _, f := range zr.File {
		if !validMemberName(f.Name) {
			return nil, fail(ErrUnsafeArchive, "unsafe_member_name", "unsafe zip member name %q", f.Name)
		}
		if _, dup := files[f.Name]; dup {
			return nil, fail(ErrUnsafeArchive, "duplicate_member", "duplicate zip member %q", f.Name)
		}
		// Reject directories, symlinks, devices, and the DOS directory bit (0x10).
		if !f.Mode().IsRegular() || f.FileInfo().IsDir() || f.ExternalAttrs&0x10 != 0 || f.Mode()&os.ModeSymlink != 0 {
			return nil, fail(ErrUnsafeArchive, "non_regular_member", "zip member %q is not a regular file", f.Name)
		}
		if f.UncompressedSize64 > limitU64 || declaredTotal > limitU64-f.UncompressedSize64 {
			return nil, fail(ErrArchiveTooLarge, "member_too_large", "zip member %q exceeds uncompressed limit of %d bytes", f.Name, maxBytes)
		}
		declaredTotal += f.UncompressedSize64
		files[f.Name] = f
		names = append(names, f.Name)
	}
	src := &packageSource{names: names, maxBytes: maxBytes}
	src.read = func(name string) ([]byte, error) {
		f, ok := files[name]
		if !ok {
			return nil, fail(ErrFileIntegrity, "missing_member", "member %q missing from zip archive", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fail(ErrUnsafeArchive, "member_open_failed", "cannot open zip member %q: %v", name, err)
		}
		defer func() { _ = rc.Close() }()
		remaining := maxBytes - src.totalRead
		b, err := readLimited(rc, remaining)
		if err != nil {
			return nil, err
		}
		if n := len(b); n < 0 || uint64(n) != f.UncompressedSize64 { //nolint:gosec // G115: len(b) is non-negative
			return nil, fail(ErrUnsafeArchive, "size_header_mismatch",
				"zip member %q decompressed to %d bytes, header declared %d", name, n, f.UncompressedSize64)
		}
		return b, nil
	}
	return src, nil
}

func openDirSource(dir string, opts VerifyOptions) (*packageSource, error) {
	maxBytes := opts.maxBytes()
	maxFiles := opts.maxFiles()
	root, err := os.OpenRoot(dir) // #nosec G703 -- dir is an operator-supplied export directory; member opens are confined by os.Root
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "dir_read_failed", "cannot open directory %q: %v", dir, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = root.Close()
		}
	}()

	dirFile, err := root.Open(".")
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "dir_read_failed", "cannot read directory %q: %v", dir, err)
	}
	entries, err := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "dir_read_failed", "cannot read directory %q: %v", dir, err)
	}
	if len(entries) > maxFiles {
		return nil, fail(ErrArchiveTooLarge, "too_many_members", "directory contains %d entries (max %d)", len(entries), maxFiles)
	}
	allowed := make(map[string]bool, len(entries))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !validMemberName(e.Name()) {
			return nil, fail(ErrUnsafeArchive, "unsafe_member_name", "unsafe directory member name %q", e.Name())
		}
		info, err := root.Lstat(e.Name())
		if err != nil {
			return nil, fail(ErrUnsafeArchive, "stat_failed", "cannot inspect %q: %v", e.Name(), err)
		}
		if !info.Mode().IsRegular() {
			return nil, fail(ErrUnsafeArchive, "non_regular_member", "directory member %q is not a regular file", e.Name())
		}
		if info.Size() > maxBytes {
			return nil, fail(ErrArchiveTooLarge, "member_too_large", "member %q exceeds limit of %d bytes", e.Name(), maxBytes)
		}
		allowed[e.Name()] = true
		names = append(names, e.Name())
	}
	src := &packageSource{
		names:    names,
		maxBytes: maxBytes,
		closeFn:  func() { _ = root.Close() },
	}
	src.read = func(name string) ([]byte, error) {
		if !validMemberName(name) || !allowed[name] {
			return nil, fail(ErrFileIntegrity, "missing_member", "member %q missing from directory", name)
		}
		linfo, err := root.Lstat(name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fail(ErrFileIntegrity, "missing_member", "member %q missing from directory", name)
			}
			return nil, fail(ErrUnsafeArchive, "stat_failed", "cannot stat member %q: %v", name, err)
		}
		if !linfo.Mode().IsRegular() {
			return nil, fail(ErrUnsafeArchive, "non_regular_member", "member %q is not a regular file", name)
		}
		f, err := root.Open(name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fail(ErrFileIntegrity, "open_failed", "cannot open member %q: %v", name, err)
			}
			return nil, fail(ErrUnsafeArchive, "open_failed", "cannot open member %q: %v", name, err)
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil {
			return nil, fail(ErrUnsafeArchive, "stat_failed", "cannot stat member %q: %v", name, err)
		}
		if !info.Mode().IsRegular() || !os.SameFile(linfo, info) {
			return nil, fail(ErrUnsafeArchive, "non_regular_member", "member %q is not a regular file", name)
		}
		remaining := maxBytes - src.totalRead
		if info.Size() > remaining {
			return nil, fail(ErrArchiveTooLarge, "member_too_large", "member %q exceeds size limit", name)
		}
		return readLimited(f, remaining)
	}
	keep = true
	return src, nil
}

// readLimited reads at most limit bytes from r, failing closed if one more
// byte is present (preventing truncated-prefix acceptance and ZIP bombs).
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	if limit < 0 {
		return nil, fail(ErrArchiveTooLarge, "archive_too_large", "archive exceeds uncompressed size limit")
	}
	if limit == math.MaxInt64 {
		limit = math.MaxInt64 - 1
	}
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fail(ErrUnsafeArchive, "read_failed", "failed reading archive member: %v", err)
	}
	if int64(len(b)) > limit {
		return nil, fail(ErrArchiveTooLarge, "archive_too_large", "archive member exceeds size limit of %d bytes", limit)
	}
	return b, nil
}

// decodeStrictObject decodes exactly one JSON object into dst with unknown
// fields rejected and no trailing tokens permitted.
func decodeStrictObject(data []byte, dst any, label string) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return fail(ErrInvalidManifest, "invalid_json_object", "%s must be a JSON object", label)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fail(ErrInvalidManifest, "invalid_json", "cannot decode %s: %v", label, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fail(ErrInvalidManifest, "trailing_json", "%s contains trailing JSON content", label)
	}
	return nil
}

// rawManifest uses pointer fields so missing or null JSON fields are caught
// instead of silently collapsing to Go zero values.
type rawManifest struct {
	SchemaVersion  *int               `json:"schema_version"`
	NetworkID      *string            `json:"network_id"`
	Scope          *string            `json:"scope"`
	Format         *string            `json:"format"`
	Decimals       *int               `json:"decimals"`
	LedgerSeq      *int64             `json:"ledger_seq"`
	GeneratedAt    *time.Time         `json:"generated_at"`
	Files          []*rawManifestFile `json:"files"`
	Reconciliation *rawReconciliation `json:"reconciliation"`
}

type rawManifestFile struct {
	Name   *string `json:"name"`
	Rows   *int64  `json:"rows"`
	Bytes  *int64  `json:"bytes"`
	SHA256 *string `json:"sha256"`
}

type rawReconciliation struct {
	Entries      *int64            `json:"entries"`
	EntrySum     *int64            `json:"entry_sum"`
	BalanceTotal *int64            `json:"balance_total"`
	Accounts     *rawAccountDigest `json:"accounts"`
}

type rawAccountDigest struct {
	NonZero *int64  `json:"nonzero"`
	SHA256  *string `json:"sha256"`
}

func parseAndValidateManifest(data []byte) (Manifest, error) {
	var rm rawManifest
	if err := decodeStrictObject(data, &rm, "manifest.json"); err != nil {
		return Manifest{}, err
	}
	if rm.SchemaVersion == nil || *rm.SchemaVersion != ExportSchemaVersion {
		got := 0
		if rm.SchemaVersion != nil {
			got = *rm.SchemaVersion
		}
		return Manifest{}, fail(ErrInvalidManifest, "unsupported_schema_version",
			"manifest schema_version %d is not supported (want %d)", got, ExportSchemaVersion)
	}
	if rm.NetworkID == nil || !validIdentifier(*rm.NetworkID) {
		return Manifest{}, fail(ErrInvalidManifest, "invalid_network_id", "manifest network_id must be a non-empty identifier")
	}
	if rm.Scope == nil || *rm.Scope == "" {
		return Manifest{}, fail(ErrInvalidManifest, "missing_scope", "manifest scope is required")
	}
	if *rm.Scope != "full" {
		return Manifest{}, fail(ErrUnsupportedScope, "unsupported_scope",
			"export scope %q is not importable: per-network import requires scope \"full\"", *rm.Scope)
	}
	if rm.Format == nil || *rm.Format == "" {
		return Manifest{}, fail(ErrInvalidManifest, "missing_format", "manifest format is required")
	}
	if *rm.Format != "json" {
		return Manifest{}, fail(ErrUnsupportedFormat, "unsupported_format",
			"export format %q is not importable: per-network import requires format \"json\"", *rm.Format)
	}
	if rm.Decimals == nil || *rm.Decimals < 0 || *rm.Decimals > domain.MaxDecimals {
		return Manifest{}, fail(ErrInvalidManifest, "invalid_decimals", "manifest decimals must be between 0 and %d", domain.MaxDecimals)
	}
	if rm.LedgerSeq == nil || *rm.LedgerSeq < 0 {
		return Manifest{}, fail(ErrInvalidManifest, "invalid_ledger_seq", "manifest ledger_seq must be >= 0")
	}
	if rm.GeneratedAt == nil || rm.GeneratedAt.IsZero() {
		return Manifest{}, fail(ErrInvalidManifest, "invalid_generated_at", "manifest generated_at must be a valid RFC 3339 timestamp")
	}
	if len(rm.Files) == 0 {
		return Manifest{}, fail(ErrInvalidManifest, "missing_files", "manifest files must be a non-empty array")
	}
	files := make([]ManifestFile, 0, len(rm.Files))
	seen := map[string]bool{"manifest.json": true}
	for i, f := range rm.Files {
		if f == nil {
			return Manifest{}, fail(ErrInvalidManifest, "null_file_entry", "manifest files[%d] is null", i)
		}
		if f.Name == nil || !validMemberName(*f.Name) {
			return Manifest{}, fail(ErrUnsafeArchive, "unsafe_manifest_file", "manifest files[%d] has unsafe or missing name", i)
		}
		if seen[*f.Name] {
			return Manifest{}, fail(ErrInvalidManifest, "duplicate_manifest_file", "duplicate or reserved manifest file %q", *f.Name)
		}
		seen[*f.Name] = true
		if f.Rows == nil || *f.Rows < 0 {
			return Manifest{}, fail(ErrInvalidManifest, "invalid_file_rows", "manifest file %q has invalid rows", *f.Name)
		}
		if f.Bytes == nil || *f.Bytes < 0 {
			return Manifest{}, fail(ErrInvalidManifest, "invalid_file_bytes", "manifest file %q has invalid bytes", *f.Name)
		}
		if f.SHA256 == nil || !sha256HexRE.MatchString(*f.SHA256) {
			return Manifest{}, fail(ErrInvalidManifest, "invalid_file_sha256", "manifest file %q has invalid sha256", *f.Name)
		}
		files = append(files, ManifestFile{
			Name:   *f.Name,
			Rows:   *f.Rows,
			Bytes:  *f.Bytes,
			SHA256: *f.SHA256,
		})
	}
	if len(files) != 1 || files[0].Name != "full.json" {
		return Manifest{}, fail(ErrInvalidManifest, "unexpected_file_list",
			"full json export manifest must list exactly one file named \"full.json\"")
	}
	if rm.Reconciliation == nil {
		return Manifest{}, fail(ErrReconciliation, "missing_reconciliation", "full export manifest must include reconciliation")
	}
	rec := rm.Reconciliation
	if rec.Entries == nil || *rec.Entries < 0 || rec.EntrySum == nil || rec.BalanceTotal == nil {
		return Manifest{}, fail(ErrReconciliation, "invalid_reconciliation", "manifest reconciliation fields are missing or invalid")
	}
	if rec.Accounts == nil || rec.Accounts.NonZero == nil || *rec.Accounts.NonZero < 0 ||
		rec.Accounts.SHA256 == nil || !sha256HexRE.MatchString(*rec.Accounts.SHA256) {
		return Manifest{}, fail(ErrReconciliation, "invalid_reconciliation_accounts", "manifest reconciliation.accounts is missing or invalid")
	}
	return Manifest{
		SchemaVersion: *rm.SchemaVersion,
		NetworkID:     *rm.NetworkID,
		Scope:         *rm.Scope,
		Format:        *rm.Format,
		Decimals:      *rm.Decimals,
		LedgerSeq:     *rm.LedgerSeq,
		GeneratedAt:   rm.GeneratedAt.UTC(),
		Files:         files,
		Reconciliation: &Reconciliation{
			Entries:      *rec.Entries,
			EntrySum:     *rec.EntrySum,
			BalanceTotal: *rec.BalanceTotal,
			Accounts: &AccountDigest{
				NonZero: *rec.Accounts.NonZero,
				SHA256:  *rec.Accounts.SHA256,
			},
		},
	}, nil
}

func verifyPackageSource(src *packageSource, _ VerifyOptions) (*VerifiedArchive, error) {
	manBytes, err := src.readBounded("manifest.json")
	if err != nil {
		return nil, err
	}
	man, err := parseAndValidateManifest(manBytes)
	if err != nil {
		return nil, err
	}

	listed := map[string]bool{"manifest.json": true}
	for _, f := range man.Files {
		listed[f.Name] = true
	}
	var extra []string
	for _, name := range src.names {
		if !listed[name] {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, fail(ErrFileIntegrity, "unlisted_files",
			"archive contains member(s) not listed in manifest: %s", strings.Join(extra, ", "))
	}

	f := man.Files[0]
	docBytes, err := src.readBounded(f.Name)
	if err != nil {
		return nil, err
	}
	if int64(len(docBytes)) != f.Bytes {
		return nil, fail(ErrFileIntegrity, "size_mismatch",
			"%s: actual size %d bytes does not match manifest %d bytes", f.Name, len(docBytes), f.Bytes)
	}
	sum := sha256.Sum256(docBytes)
	if got := hex.EncodeToString(sum[:]); got != f.SHA256 {
		return nil, fail(ErrFileIntegrity, "sha256_mismatch",
			"%s: sha256 mismatch (got %s, manifest %s)", f.Name, got, f.SHA256)
	}

	return parseAndVerifyFullJSON(man, f, docBytes)
}

type rawExportDoc struct {
	SchemaVersion *int                         `json:"schema_version"`
	NetworkID     *string                      `json:"network_id"`
	Scope         *string                      `json:"scope"`
	Decimals      *int                         `json:"decimals"`
	LedgerSeq     *int64                       `json:"ledger_seq"`
	GeneratedAt   *time.Time                   `json:"generated_at"`
	Tables        map[string][]json.RawMessage `json:"tables"`
}

var allowedFullTables = map[string]bool{
	"members":                   true,
	"role_assignments":          true,
	"accounts":                  true,
	"listings":                  true,
	"transactions":              true,
	"transaction_status_events": true,
	"entries":                   true,
	"disputes":                  true,
	"network_policies":          true,
	"audit_events":              true,
	"activity_signals":          true,
}

var requiredFullTables = []string{
	"members",
	"role_assignments",
	"accounts",
	"listings",
	"transactions",
	"transaction_status_events",
	"entries",
	"disputes",
	"network_policies",
	"audit_events",
}

func parseAndVerifyFullJSON(man Manifest, mf ManifestFile, data []byte) (*VerifiedArchive, error) {
	var doc rawExportDoc
	if err := decodeStrictObject(data, &doc, mf.Name); err != nil {
		return nil, err
	}
	if doc.SchemaVersion == nil || *doc.SchemaVersion != man.SchemaVersion {
		return nil, fail(ErrInvalidManifest, "doc_schema_mismatch", "full.json schema_version does not match manifest")
	}
	if doc.NetworkID == nil || *doc.NetworkID != man.NetworkID {
		return nil, fail(ErrInvalidManifest, "doc_network_mismatch", "full.json network_id does not match manifest")
	}
	if doc.Scope == nil || *doc.Scope != man.Scope {
		return nil, fail(ErrInvalidManifest, "doc_scope_mismatch", "full.json scope does not match manifest")
	}
	if doc.Decimals == nil || *doc.Decimals != man.Decimals {
		return nil, fail(ErrInvalidManifest, "doc_decimals_mismatch", "full.json decimals does not match manifest")
	}
	if doc.LedgerSeq == nil || *doc.LedgerSeq != man.LedgerSeq {
		return nil, fail(ErrInvalidManifest, "doc_ledger_seq_mismatch", "full.json ledger_seq does not match manifest")
	}
	if doc.GeneratedAt == nil || !doc.GeneratedAt.UTC().Equal(man.GeneratedAt.UTC()) {
		return nil, fail(ErrInvalidManifest, "doc_generated_at_mismatch", "full.json generated_at does not match manifest")
	}
	if doc.Tables == nil {
		return nil, fail(ErrInvalidManifest, "missing_tables", "full.json tables object is required")
	}
	for name, rows := range doc.Tables {
		if !allowedFullTables[name] {
			return nil, fail(ErrInvalidManifest, "unknown_table", "full.json contains unknown table %q", name)
		}
		if rows == nil {
			return nil, fail(ErrInvalidManifest, "null_table", "full.json table %q must be a JSON array, not null", name)
		}
	}
	for _, req := range requiredFullTables {
		if _, ok := doc.Tables[req]; !ok {
			return nil, fail(ErrInvalidManifest, "missing_table", "full.json is missing required table %q", req)
		}
	}

	var totalRows int64
	for _, rows := range doc.Tables {
		totalRows += int64(len(rows))
	}
	if totalRows != mf.Rows {
		return nil, fail(ErrFileIntegrity, "row_count_mismatch",
			"%s: contains %d rows, manifest declares %d rows", mf.Name, totalRows, mf.Rows)
	}

	out := &VerifiedArchive{Manifest: man}
	var err error
	if out.Policies, err = parsePolicies(doc.Tables["network_policies"], man.Decimals); err != nil {
		return nil, err
	}
	if out.Members, err = parseMembers(doc.Tables["members"], man.Decimals); err != nil {
		return nil, err
	}
	if out.Roles, err = parseRoles(doc.Tables["role_assignments"]); err != nil {
		return nil, err
	}
	if out.Accounts, err = parseAccounts(doc.Tables["accounts"], man.Decimals); err != nil {
		return nil, err
	}
	if out.Listings, err = parseListings(doc.Tables["listings"], man.Decimals); err != nil {
		return nil, err
	}
	if out.Transactions, err = parseTransactions(doc.Tables["transactions"], man.Decimals); err != nil {
		return nil, err
	}
	if out.StatusEvents, err = parseStatusEvents(doc.Tables["transaction_status_events"]); err != nil {
		return nil, err
	}
	if out.Entries, err = parseEntries(doc.Tables["entries"], man.Decimals); err != nil {
		return nil, err
	}
	if out.Disputes, err = parseDisputes(doc.Tables["disputes"], man.Decimals); err != nil {
		return nil, err
	}
	if out.AuditEvents, err = parseAuditEvents(doc.Tables["audit_events"]); err != nil {
		return nil, err
	}
	if rawSignals, ok := doc.Tables["activity_signals"]; ok {
		if out.Signals, err = parseSignals(rawSignals); err != nil {
			return nil, err
		}
	}

	idx, err := verifyRelationsAndReconcile(out)
	if err != nil {
		return nil, err
	}
	if err := verifyAuditChain(out, idx); err != nil {
		return nil, err
	}
	deriveNetworkMetadata(out)

	out.Summary = Summary{
		Members:        len(out.Members),
		Roles:          len(out.Roles),
		Accounts:       len(out.Accounts),
		Listings:       len(out.Listings),
		Transactions:   len(out.Transactions),
		StatusEvents:   len(out.StatusEvents),
		Entries:        len(out.Entries),
		Disputes:       len(out.Disputes),
		Policies:       len(out.Policies),
		AuditEvents:    len(out.AuditEvents),
		Signals:        len(out.Signals),
		NonZeroAccount: man.Reconciliation.Accounts.NonZero,
		TotalRows:      totalRows,
	}
	return out, nil
}

func checkFormattedOpt(val *int64, formatted *string, decimals int, label string) error {
	if val == nil {
		if formatted != nil {
			return fail(ErrReconciliation, "formatted_mismatch", "%s has formatted twin for null value", label)
		}
		return nil
	}
	if formatted != nil && *formatted != domain.FormatAmount(*val, decimals) {
		return fail(ErrReconciliation, "formatted_mismatch",
			"%s formatted %q does not match minor units %d", label, *formatted, *val)
	}
	return nil
}

func checkFormatted(val int64, formatted *string, decimals int, label string) error {
	if formatted != nil && *formatted != domain.FormatAmount(val, decimals) {
		return fail(ErrReconciliation, "formatted_mismatch",
			"%s formatted %q does not match minor units %d", label, *formatted, val)
	}
	return nil
}

func parsePolicies(raw []json.RawMessage, manifestDecimals int) ([]PolicyRecord, error) {
	if len(raw) == 0 {
		return nil, fail(ErrReconciliation, "missing_policies", "network_policies must contain at least one policy version")
	}
	type rawRow struct {
		Version     *int    `json:"version"`
		PolicyJSON  *string `json:"policy_json"`
		ChangedBy   *string `json:"changed_by"`
		Reason      *string `json:"reason"`
		EffectiveAt *int64  `json:"effective_at"`
	}
	out := make([]PolicyRecord, 0, len(raw))
	seen := map[int]bool{}
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("network_policies[%d]", i)); err != nil {
			return nil, err
		}
		if r.Version == nil || *r.Version <= 0 {
			return nil, fail(ErrReconciliation, "invalid_policy_version", "network_policies[%d] has invalid version", i)
		}
		if seen[*r.Version] {
			return nil, fail(ErrReconciliation, "duplicate_policy_version", "duplicate policy version %d", *r.Version)
		}
		seen[*r.Version] = true
		if r.PolicyJSON == nil || *r.PolicyJSON == "" {
			return nil, fail(ErrReconciliation, "invalid_policy_json", "network_policies[%d] policy_json is required", i)
		}
		if r.ChangedBy == nil || r.Reason == nil || r.EffectiveAt == nil {
			return nil, fail(ErrReconciliation, "invalid_policy_row", "network_policies[%d] missing required fields", i)
		}
		var rawFields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(*r.PolicyJSON), &rawFields); err != nil || rawFields == nil {
			return nil, fail(ErrReconciliation, "invalid_policy_json", "network_policies[%d] policy_json must be a JSON object", i)
		}
		for k, v := range rawFields {
			if strings.EqualFold(k, "default_credit_limit") && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				return nil, fail(ErrReconciliation, "invalid_policy_json", "network_policies[%d] default_credit_limit cannot be null", i)
			}
		}
		pol := domain.DefaultPolicy()
		if err := json.Unmarshal([]byte(*r.PolicyJSON), &pol); err != nil {
			return nil, fail(ErrReconciliation, "invalid_policy_json", "network_policies[%d] policy_json is invalid: %v", i, err)
		}
		if err := pol.Validate(); err != nil {
			return nil, fail(ErrReconciliation, "invalid_policy", "network_policies[%d] failed policy validation: %v", i, err)
		}
		if pol.Decimals != manifestDecimals {
			return nil, fail(ErrReconciliation, "policy_decimals_mismatch",
				"network_policies[%d] decimals %d != manifest decimals %d", i, pol.Decimals, manifestDecimals)
		}
		out = append(out, PolicyRecord{
			Version:     *r.Version,
			PolicyJSON:  *r.PolicyJSON,
			ChangedBy:   *r.ChangedBy,
			Reason:      *r.Reason,
			EffectiveAt: *r.EffectiveAt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

func parseMembers(raw []json.RawMessage, decimals int) ([]MemberRecord, error) {
	type rawRow struct {
		ID                     *string `json:"id"`
		DisplayName            *string `json:"display_name"`
		Status                 *string `json:"status"`
		JoinMethod             *string `json:"join_method"`
		DefaultFlag            *int64  `json:"default_flag"`
		JoinedAt               *int64  `json:"joined_at"`
		DepartedAt             *int64  `json:"departed_at"`
		LimitOverride          *int64  `json:"limit_override"`
		LimitOverrideFormatted *string `json:"limit_override_formatted"`
		LimitOverrideUntil     *int64  `json:"limit_override_until"`
	}
	out := make([]MemberRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("members[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) {
			return nil, fail(ErrReconciliation, "invalid_member_id", "members[%d] has invalid id", i)
		}
		if r.DisplayName == nil || *r.DisplayName == "" {
			return nil, fail(ErrReconciliation, "invalid_member_name", "members[%d] display_name is required", i)
		}
		if r.Status == nil {
			return nil, fail(ErrReconciliation, "invalid_member_status", "members[%d] status is required", i)
		}
		switch domain.MemberStatus(*r.Status) {
		case domain.MemberPending, domain.MemberActive, domain.MemberSuspended, domain.MemberDeparted:
		default:
			return nil, fail(ErrReconciliation, "invalid_member_status", "members[%d] has unknown status %q", i, *r.Status)
		}
		if r.JoinMethod == nil || *r.JoinMethod == "" {
			return nil, fail(ErrReconciliation, "invalid_join_method", "members[%d] join_method is required", i)
		}
		if r.DefaultFlag == nil || (*r.DefaultFlag != 0 && *r.DefaultFlag != 1) {
			return nil, fail(ErrReconciliation, "invalid_default_flag", "members[%d] default_flag must be 0 or 1", i)
		}
		if r.JoinedAt == nil {
			return nil, fail(ErrReconciliation, "invalid_joined_at", "members[%d] joined_at is required", i)
		}
		if err := checkFormattedOpt(r.LimitOverride, r.LimitOverrideFormatted, decimals, fmt.Sprintf("members[%d].limit_override", i)); err != nil {
			return nil, err
		}
		out = append(out, MemberRecord{
			ID:                 *r.ID,
			DisplayName:        *r.DisplayName,
			Status:             *r.Status,
			JoinMethod:         *r.JoinMethod,
			DefaultFlag:        *r.DefaultFlag == 1,
			JoinedAt:           *r.JoinedAt,
			DepartedAt:         r.DepartedAt,
			LimitOverride:      r.LimitOverride,
			LimitOverrideUntil: r.LimitOverrideUntil,
		})
	}
	return out, nil
}

func parseRoles(raw []json.RawMessage) ([]RoleRecord, error) {
	type rawRow struct {
		ID        *string `json:"id"`
		MemberID  *string `json:"member_id"`
		Role      *string `json:"role"`
		GrantedAt *int64  `json:"granted_at"`
		GrantedBy *string `json:"granted_by"`
		RevokedAt *int64  `json:"revoked_at"`
	}
	out := make([]RoleRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("role_assignments[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.MemberID == nil || !validIdentifier(*r.MemberID) {
			return nil, fail(ErrReconciliation, "invalid_role_row", "role_assignments[%d] has invalid id or member_id", i)
		}
		if r.Role == nil || (*r.Role != string(domain.RoleAdmin) && *r.Role != string(domain.RoleReviewer)) {
			return nil, fail(ErrReconciliation, "invalid_role", "role_assignments[%d] has invalid role", i)
		}
		if r.GrantedAt == nil || r.GrantedBy == nil {
			return nil, fail(ErrReconciliation, "invalid_role_row", "role_assignments[%d] missing granted_at or granted_by", i)
		}
		out = append(out, RoleRecord{
			ID:        *r.ID,
			MemberID:  *r.MemberID,
			Role:      *r.Role,
			GrantedAt: *r.GrantedAt,
			GrantedBy: *r.GrantedBy,
			RevokedAt: r.RevokedAt,
		})
	}
	return out, nil
}

func parseAccounts(raw []json.RawMessage, decimals int) ([]AccountRecord, error) {
	type rawRow struct {
		ID                     *string `json:"id"`
		MemberID               *string `json:"member_id"`
		IsSystem               *int64  `json:"is_system"`
		Balance                *int64  `json:"balance"`
		BalanceFormatted       *string `json:"balance_formatted"`
		LimitOverride          *int64  `json:"limit_override"`
		LimitOverrideFormatted *string `json:"limit_override_formatted"`
		LimitOverrideUntil     *int64  `json:"limit_override_until"`
	}
	out := make([]AccountRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("accounts[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) {
			return nil, fail(ErrReconciliation, "invalid_account_id", "accounts[%d] has invalid id", i)
		}
		if r.MemberID == nil || r.IsSystem == nil || (*r.IsSystem != 0 && *r.IsSystem != 1) {
			return nil, fail(ErrReconciliation, "invalid_account_row", "accounts[%d] has invalid member_id or is_system", i)
		}
		if r.Balance == nil {
			return nil, fail(ErrReconciliation, "missing_balance", "accounts[%d] balance is required", i)
		}
		if *r.Balance > domain.MaxBalance || *r.Balance < -domain.MaxBalance {
			return nil, fail(ErrReconciliation, "balance_out_of_bounds", "account %s balance %d exceeds +-MaxBalance", *r.ID, *r.Balance)
		}
		if err := checkFormatted(*r.Balance, r.BalanceFormatted, decimals, fmt.Sprintf("accounts[%d].balance", i)); err != nil {
			return nil, err
		}
		if r.LimitOverride != nil && (*r.LimitOverride < 0 || *r.LimitOverride > domain.MaxPolicyAmount) {
			return nil, fail(ErrReconciliation, "invalid_limit_override", "account %s has out-of-range limit_override", *r.ID)
		}
		if r.LimitOverride == nil && r.LimitOverrideUntil != nil {
			return nil, fail(ErrReconciliation, "invalid_limit_override", "account %s has limit_override_until without limit_override", *r.ID)
		}
		if err := checkFormattedOpt(r.LimitOverride, r.LimitOverrideFormatted, decimals, fmt.Sprintf("accounts[%d].limit_override", i)); err != nil {
			return nil, err
		}
		isSys := *r.IsSystem == 1
		if isSys && *r.MemberID != "" {
			return nil, fail(ErrReconciliation, "invalid_system_account", "system account %s must have empty member_id", *r.ID)
		}
		if !isSys && !validIdentifier(*r.MemberID) {
			return nil, fail(ErrReconciliation, "invalid_member_account", "member account %s must reference a member_id", *r.ID)
		}
		out = append(out, AccountRecord{
			ID:                 *r.ID,
			MemberID:           *r.MemberID,
			IsSystem:           isSys,
			Balance:            *r.Balance,
			LimitOverride:      r.LimitOverride,
			LimitOverrideUntil: r.LimitOverrideUntil,
		})
	}
	return out, nil
}

func parseListings(raw []json.RawMessage, decimals int) ([]ListingRecord, error) {
	type rawRow struct {
		ID             *string `json:"id"`
		MemberID       *string `json:"member_id"`
		Type           *string `json:"type"`
		Title          *string `json:"title"`
		Description    *string `json:"description"`
		Price          *int64  `json:"price"`
		PriceFormatted *string `json:"price_formatted"`
		Status         *string `json:"status"`
		CreatedAt      *int64  `json:"created_at"`
		UpdatedAt      *int64  `json:"updated_at"`
	}
	out := make([]ListingRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("listings[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.MemberID == nil || !validIdentifier(*r.MemberID) {
			return nil, fail(ErrReconciliation, "invalid_listing_row", "listings[%d] has invalid id or member_id", i)
		}
		if r.Type == nil || (*r.Type != string(domain.ListingOffer) && *r.Type != string(domain.ListingRequest)) {
			return nil, fail(ErrReconciliation, "invalid_listing_type", "listings[%d] has invalid type", i)
		}
		if r.Status == nil || (*r.Status != string(domain.ListingActive) && *r.Status != string(domain.ListingPaused) && *r.Status != string(domain.ListingArchived)) {
			return nil, fail(ErrReconciliation, "invalid_listing_status", "listings[%d] has invalid status", i)
		}
		if r.Title == nil || *r.Title == "" || r.Description == nil || r.CreatedAt == nil || r.UpdatedAt == nil {
			return nil, fail(ErrReconciliation, "invalid_listing_row", "listings[%d] missing required fields", i)
		}
		if r.Price != nil && *r.Price <= 0 {
			return nil, fail(ErrReconciliation, "invalid_listing_price", "listings[%d] price must be positive", i)
		}
		if err := checkFormattedOpt(r.Price, r.PriceFormatted, decimals, fmt.Sprintf("listings[%d].price", i)); err != nil {
			return nil, err
		}
		out = append(out, ListingRecord{
			ID:          *r.ID,
			MemberID:    *r.MemberID,
			Type:        *r.Type,
			Title:       *r.Title,
			Description: *r.Description,
			Price:       r.Price,
			Status:      *r.Status,
			CreatedAt:   *r.CreatedAt,
			UpdatedAt:   *r.UpdatedAt,
		})
	}
	return out, nil
}

func parseTransactions(raw []json.RawMessage, decimals int) ([]TransactionRecord, error) {
	type rawRow struct {
		ID                     *string `json:"id"`
		Kind                   *string `json:"kind"`
		Status                 *string `json:"status"`
		PayerAccountID         *string `json:"payer_account_id"`
		PayeeAccountID         *string `json:"payee_account_id"`
		Amount                 *int64  `json:"amount"`
		AmountFormatted        *string `json:"amount_formatted"`
		ListingID              *string `json:"listing_id"`
		Note                   *string `json:"note"`
		Reason                 *string `json:"reason"`
		OriginalTxID           *string `json:"original_tx_id"`
		CreatedBy              *string `json:"created_by"`
		AcceptedBy             *string `json:"accepted_by"`
		ReversedTotal          *int64  `json:"reversed_total"`
		ReversedTotalFormatted *string `json:"reversed_total_formatted"`
		ProposedAt             *int64  `json:"proposed_at"`
		ExpiresAt              *int64  `json:"expires_at"`
		CompletedAt            *int64  `json:"completed_at"`
		LedgerSeq              *int64  `json:"ledger_seq"`
		RelatedTxID            *string `json:"related_tx_id"`
	}
	out := make([]TransactionRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("transactions[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) {
			return nil, fail(ErrReconciliation, "invalid_tx_id", "transactions[%d] has invalid id", i)
		}
		if r.Kind == nil {
			return nil, fail(ErrReconciliation, "invalid_tx_kind", "transactions[%d] missing kind", i)
		}
		switch domain.TxKind(*r.Kind) {
		case domain.KindTrade, domain.KindReversal, domain.KindAdjustment, domain.KindGrant:
		default:
			return nil, fail(ErrReconciliation, "invalid_tx_kind", "transactions[%d] has invalid kind %q", i, *r.Kind)
		}
		if r.Status == nil {
			return nil, fail(ErrReconciliation, "invalid_tx_status", "transactions[%d] missing status", i)
		}
		switch domain.TxStatus(*r.Status) {
		case domain.TxProposed, domain.TxCompleted, domain.TxDeclined, domain.TxCancelled, domain.TxExpired, domain.TxDisputed, domain.TxReversed:
		default:
			return nil, fail(ErrReconciliation, "invalid_tx_status", "transactions[%d] has invalid status %q", i, *r.Status)
		}
		if r.PayerAccountID == nil || !validIdentifier(*r.PayerAccountID) || r.PayeeAccountID == nil || !validIdentifier(*r.PayeeAccountID) {
			return nil, fail(ErrReconciliation, "invalid_tx_accounts", "transactions[%d] missing payer or payee account", i)
		}
		if *r.PayerAccountID == *r.PayeeAccountID {
			return nil, fail(ErrReconciliation, "same_tx_accounts", "transaction %s payer and payee accounts must differ", *r.ID)
		}
		if r.Amount == nil || *r.Amount <= 0 {
			return nil, fail(ErrReconciliation, "invalid_tx_amount", "transaction %s amount must be > 0", *r.ID)
		}
		if err := checkFormatted(*r.Amount, r.AmountFormatted, decimals, fmt.Sprintf("transactions[%d].amount", i)); err != nil {
			return nil, err
		}
		if r.ReversedTotal == nil || *r.ReversedTotal < 0 || *r.ReversedTotal > *r.Amount {
			return nil, fail(ErrReconciliation, "invalid_reversed_total", "transaction %s has invalid reversed_total", *r.ID)
		}
		if err := checkFormatted(*r.ReversedTotal, r.ReversedTotalFormatted, decimals, fmt.Sprintf("transactions[%d].reversed_total", i)); err != nil {
			return nil, err
		}
		if r.ListingID == nil || r.Note == nil || r.Reason == nil || r.OriginalTxID == nil ||
			r.CreatedBy == nil || r.AcceptedBy == nil || r.ProposedAt == nil || r.LedgerSeq == nil {
			return nil, fail(ErrReconciliation, "invalid_tx_row", "transaction %s missing required fields", *r.ID)
		}
		if *r.Kind != string(domain.KindTrade) && *r.Reason == "" {
			return nil, fail(ErrReconciliation, "missing_tx_reason", "non-trade transaction %s requires a reason", *r.ID)
		}
		if *r.Kind == string(domain.KindReversal) && *r.OriginalTxID == "" {
			return nil, fail(ErrReconciliation, "missing_original_tx", "reversal transaction %s requires original_tx_id", *r.ID)
		}
		if *r.Kind != string(domain.KindReversal) && *r.OriginalTxID != "" {
			return nil, fail(ErrReconciliation, "unexpected_original_tx", "non-reversal transaction %s must not set original_tx_id", *r.ID)
		}
		rel := ""
		if r.RelatedTxID != nil {
			rel = *r.RelatedTxID
		}
		if rel != "" && (*r.Kind != string(domain.KindAdjustment) || rel == *r.ID) {
			return nil, fail(ErrReconciliation, "invalid_related_tx", "transaction %s has invalid related_tx_id %q", *r.ID, rel)
		}
		out = append(out, TransactionRecord{
			ID:             *r.ID,
			Kind:           *r.Kind,
			Status:         *r.Status,
			PayerAccountID: *r.PayerAccountID,
			PayeeAccountID: *r.PayeeAccountID,
			Amount:         *r.Amount,
			ListingID:      *r.ListingID,
			Note:           *r.Note,
			Reason:         *r.Reason,
			OriginalTxID:   *r.OriginalTxID,
			RelatedTxID:    rel,
			CreatedBy:      *r.CreatedBy,
			AcceptedBy:     *r.AcceptedBy,
			ReversedTotal:  *r.ReversedTotal,
			ProposedAt:     *r.ProposedAt,
			ExpiresAt:      r.ExpiresAt,
			CompletedAt:    r.CompletedAt,
			LedgerSeq:      *r.LedgerSeq,
		})
	}
	return out, nil
}

func parseStatusEvents(raw []json.RawMessage) ([]StatusEventRecord, error) {
	type rawRow struct {
		ID         *string `json:"id"`
		TxID       *string `json:"tx_id"`
		FromStatus *string `json:"from_status"`
		ToStatus   *string `json:"to_status"`
		ActorID    *string `json:"actor_id"`
		RequestID  *string `json:"request_id"`
		OccurredAt *int64  `json:"occurred_at"`
	}
	out := make([]StatusEventRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("transaction_status_events[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.TxID == nil || !validIdentifier(*r.TxID) ||
			r.FromStatus == nil || r.ToStatus == nil || r.ActorID == nil || r.RequestID == nil || r.OccurredAt == nil {
			return nil, fail(ErrReconciliation, "invalid_status_event", "transaction_status_events[%d] missing required fields", i)
		}
		out = append(out, StatusEventRecord{
			ID:         *r.ID,
			TxID:       *r.TxID,
			FromStatus: *r.FromStatus,
			ToStatus:   *r.ToStatus,
			ActorID:    *r.ActorID,
			RequestID:  *r.RequestID,
			OccurredAt: *r.OccurredAt,
		})
	}
	return out, nil
}

func parseEntries(raw []json.RawMessage, decimals int) ([]EntryRecord, error) {
	type rawRow struct {
		ID              *string `json:"id"`
		TxID            *string `json:"tx_id"`
		AccountID       *string `json:"account_id"`
		Amount          *int64  `json:"amount"`
		AmountFormatted *string `json:"amount_formatted"`
		LedgerSeq       *int64  `json:"ledger_seq"`
		PostedAt        *int64  `json:"posted_at"`
	}
	out := make([]EntryRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("entries[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.TxID == nil || !validIdentifier(*r.TxID) || r.AccountID == nil || !validIdentifier(*r.AccountID) {
			return nil, fail(ErrReconciliation, "invalid_entry_id", "entries[%d] has invalid id, tx_id, or account_id", i)
		}
		if r.Amount == nil || *r.Amount == 0 {
			return nil, fail(ErrReconciliation, "invalid_entry_amount", "entry %s amount must be non-zero", *r.ID)
		}
		if err := checkFormatted(*r.Amount, r.AmountFormatted, decimals, fmt.Sprintf("entries[%d].amount", i)); err != nil {
			return nil, err
		}
		if r.LedgerSeq == nil || *r.LedgerSeq <= 0 || r.PostedAt == nil {
			return nil, fail(ErrReconciliation, "invalid_entry_meta", "entry %s has invalid ledger_seq or posted_at", *r.ID)
		}
		out = append(out, EntryRecord{
			ID:        *r.ID,
			TxID:      *r.TxID,
			AccountID: *r.AccountID,
			Amount:    *r.Amount,
			LedgerSeq: *r.LedgerSeq,
			PostedAt:  *r.PostedAt,
		})
	}
	return out, nil
}

func parseDisputes(raw []json.RawMessage, decimals int) ([]DisputeRecord, error) {
	type rawRow struct {
		ID                      *string `json:"id"`
		TxID                    *string `json:"tx_id"`
		OpenedBy                *string `json:"opened_by"`
		Category                *string `json:"category"`
		Statement               *string `json:"statement"`
		Status                  *string `json:"status"`
		Outcome                 *string `json:"outcome"`
		ReversalAmount          *int64  `json:"reversal_amount"`
		ReversalAmountFormatted *string `json:"reversal_amount_formatted"`
		ReviewerID              *string `json:"reviewer_id"`
		Rationale               *string `json:"rationale"`
		OpenedAt                *int64  `json:"opened_at"`
		DecidedAt               *int64  `json:"decided_at"`
	}
	out := make([]DisputeRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("disputes[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.TxID == nil || !validIdentifier(*r.TxID) || r.OpenedBy == nil || !validIdentifier(*r.OpenedBy) {
			return nil, fail(ErrReconciliation, "invalid_dispute_id", "disputes[%d] has invalid id, tx_id, or opened_by", i)
		}
		if r.Category == nil || r.Statement == nil || r.Status == nil || r.Outcome == nil ||
			r.ReversalAmount == nil || *r.ReversalAmount < 0 || r.ReviewerID == nil || r.Rationale == nil || r.OpenedAt == nil {
			return nil, fail(ErrReconciliation, "invalid_dispute_row", "dispute %s missing required fields", *r.ID)
		}
		switch domain.DisputeStatus(*r.Status) {
		case domain.DisputeOpen, domain.DisputeUnderReview, domain.DisputePostingPending, domain.DisputeResolved, domain.DisputeWithdrawn:
		default:
			return nil, fail(ErrReconciliation, "invalid_dispute_status", "dispute %s has invalid status %q", *r.ID, *r.Status)
		}
		switch *r.Outcome {
		case "", string(domain.OutcomeDismissed), string(domain.OutcomeUpheld), string(domain.OutcomePartiallyUpheld):
		default:
			return nil, fail(ErrReconciliation, "invalid_dispute_outcome", "dispute %s has invalid outcome %q", *r.ID, *r.Outcome)
		}
		if err := checkFormatted(*r.ReversalAmount, r.ReversalAmountFormatted, decimals, fmt.Sprintf("disputes[%d].reversal_amount", i)); err != nil {
			return nil, err
		}
		out = append(out, DisputeRecord{
			ID:             *r.ID,
			TxID:           *r.TxID,
			OpenedBy:       *r.OpenedBy,
			Category:       *r.Category,
			Statement:      *r.Statement,
			Status:         *r.Status,
			Outcome:        *r.Outcome,
			ReversalAmount: *r.ReversalAmount,
			ReviewerID:     *r.ReviewerID,
			Rationale:      *r.Rationale,
			OpenedAt:       *r.OpenedAt,
			DecidedAt:      r.DecidedAt,
		})
	}
	return out, nil
}

func parseAuditEvents(raw []json.RawMessage) ([]AuditRecord, error) {
	type rawRow struct {
		ID            *string `json:"id"`
		Seq           *int64  `json:"seq"`
		OccurredAt    *int64  `json:"occurred_at"`
		ActorType     *string `json:"actor_type"`
		ActorID       *string `json:"actor_id"`
		Action        *string `json:"action"`
		TargetType    *string `json:"target_type"`
		TargetID      *string `json:"target_id"`
		RequestID     *string `json:"request_id"`
		IdemRef       *string `json:"idem_ref"`
		SummaryBefore *string `json:"summary_before"`
		SummaryAfter  *string `json:"summary_after"`
		Reason        *string `json:"reason"`
		PrevHash      *string `json:"prev_hash"`
		Hash          *string `json:"hash"`
	}
	out := make([]AuditRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("audit_events[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.Seq == nil || r.OccurredAt == nil ||
			r.ActorType == nil || r.ActorID == nil || r.Action == nil || r.TargetType == nil ||
			r.TargetID == nil || r.RequestID == nil || r.IdemRef == nil || r.SummaryBefore == nil ||
			r.SummaryAfter == nil || r.Reason == nil || r.PrevHash == nil || r.Hash == nil {
			return nil, fail(ErrAuditChain, "invalid_audit_row", "audit_events[%d] missing required fields", i)
		}
		if !sha256HexRE.MatchString(*r.Hash) {
			return nil, fail(ErrAuditChain, "invalid_audit_hash", "audit_events[%d] hash is not a lowercase SHA-256 hex digest", i)
		}
		out = append(out, AuditRecord{
			ID:            *r.ID,
			Seq:           *r.Seq,
			OccurredAt:    *r.OccurredAt,
			ActorType:     *r.ActorType,
			ActorID:       *r.ActorID,
			Action:        *r.Action,
			TargetType:    *r.TargetType,
			TargetID:      *r.TargetID,
			RequestID:     *r.RequestID,
			IdemRef:       *r.IdemRef,
			SummaryBefore: *r.SummaryBefore,
			SummaryAfter:  *r.SummaryAfter,
			Reason:        *r.Reason,
			PrevHash:      *r.PrevHash,
			Hash:          *r.Hash,
		})
	}
	return out, nil
}

func parseSignals(raw []json.RawMessage) ([]SignalRecord, error) {
	type rawRow struct {
		ID               *string `json:"id"`
		Kind             *string `json:"kind"`
		MemberID         *string `json:"member_id"`
		OtherMemberID    *string `json:"other_member_id"`
		PeriodStart      *int64  `json:"period_start"`
		WindowMS         *int64  `json:"window_ms"`
		Observed         *int64  `json:"observed"`
		Threshold        *int64  `json:"threshold"`
		RaisedAt         *int64  `json:"raised_at"`
		ResolvedAt       *int64  `json:"resolved_at"`
		ResolvedBy       *string `json:"resolved_by"`
		Outcome          *string `json:"outcome"`
		ResolutionReason *string `json:"resolution_reason"`
	}
	out := make([]SignalRecord, 0, len(raw))
	for i, item := range raw {
		var r rawRow
		if err := decodeStrictObject(item, &r, fmt.Sprintf("activity_signals[%d]", i)); err != nil {
			return nil, err
		}
		if r.ID == nil || !validIdentifier(*r.ID) || r.Kind == nil || r.MemberID == nil || !validIdentifier(*r.MemberID) ||
			r.OtherMemberID == nil || r.PeriodStart == nil || r.WindowMS == nil || r.Observed == nil ||
			r.Threshold == nil || r.RaisedAt == nil || r.ResolvedBy == nil || r.Outcome == nil || r.ResolutionReason == nil {
			return nil, fail(ErrReconciliation, "invalid_signal_row", "activity_signals[%d] missing required fields", i)
		}
		if *r.Kind != domain.SignalVelocity && *r.Kind != domain.SignalReciprocal {
			return nil, fail(ErrReconciliation, "invalid_signal_kind", "activity_signals[%d] has invalid kind %q", i, *r.Kind)
		}
		if *r.WindowMS <= 0 || *r.Threshold <= 0 || *r.Observed <= *r.Threshold {
			return nil, fail(ErrReconciliation, "invalid_signal_counts", "activity_signals[%d] violates count/window bounds", i)
		}
		if (*r.Kind == domain.SignalVelocity) != (*r.OtherMemberID == "") {
			return nil, fail(ErrReconciliation, "invalid_signal_pair", "activity_signals[%d] other_member_id inconsistent with kind", i)
		}
		if *r.OtherMemberID != "" && *r.MemberID >= *r.OtherMemberID {
			return nil, fail(ErrReconciliation, "invalid_signal_order", "activity_signals[%d] reciprocal member ids must be ordered", i)
		}
		// Avoid int64 overflow in period_start + window_ms comparison.
		var periodEnd big.Int
		periodEnd.Add(big.NewInt(*r.PeriodStart), big.NewInt(*r.WindowMS))
		raisedBig := big.NewInt(*r.RaisedAt)
		if *r.RaisedAt < *r.PeriodStart || raisedBig.Cmp(&periodEnd) >= 0 {
			return nil, fail(ErrReconciliation, "invalid_signal_window", "activity_signals[%d] raised_at outside period window", i)
		}
		if r.ResolvedAt == nil {
			if *r.ResolvedBy != "" || *r.Outcome != "" || *r.ResolutionReason != "" {
				return nil, fail(ErrReconciliation, "invalid_signal_resolution", "open signal %s must not carry resolution fields", *r.ID)
			}
		} else {
			if *r.ResolvedBy == "" || (*r.Outcome != "no-action" && *r.Outcome != "action-taken") ||
				strings.TrimSpace(*r.ResolutionReason) == "" || *r.ResolvedAt < *r.RaisedAt {
				return nil, fail(ErrReconciliation, "invalid_signal_resolution", "resolved signal %s has invalid resolution metadata", *r.ID)
			}
		}
		out = append(out, SignalRecord{
			ID:               *r.ID,
			Kind:             *r.Kind,
			MemberID:         *r.MemberID,
			OtherMemberID:    *r.OtherMemberID,
			PeriodStart:      *r.PeriodStart,
			WindowMS:         *r.WindowMS,
			Observed:         *r.Observed,
			Threshold:        *r.Threshold,
			RaisedAt:         *r.RaisedAt,
			ResolvedAt:       r.ResolvedAt,
			ResolvedBy:       *r.ResolvedBy,
			Outcome:          *r.Outcome,
			ResolutionReason: *r.ResolutionReason,
		})
	}
	return out, nil
}

type archiveIndex struct {
	members      map[string]MemberRecord
	memberIDs    []string
	accounts     map[string]AccountRecord
	listings     map[string]ListingRecord
	transactions map[string]TransactionRecord
	disputes     map[string]DisputeRecord
}

func isPostedStatus(status string) bool {
	return status == string(domain.TxCompleted) || status == string(domain.TxDisputed) || status == string(domain.TxReversed)
}

func verifyRelationsAndReconcile(v *VerifiedArchive) (*archiveIndex, error) {
	idx := &archiveIndex{
		members:      make(map[string]MemberRecord, len(v.Members)),
		memberIDs:    make([]string, 0, len(v.Members)),
		accounts:     make(map[string]AccountRecord, len(v.Accounts)),
		listings:     make(map[string]ListingRecord, len(v.Listings)),
		transactions: make(map[string]TransactionRecord, len(v.Transactions)),
		disputes:     make(map[string]DisputeRecord, len(v.Disputes)),
	}

	// Members.
	for _, m := range v.Members {
		if _, dup := idx.members[m.ID]; dup {
			return nil, fail(ErrReconciliation, "duplicate_member", "duplicate member id %q", m.ID)
		}
		idx.members[m.ID] = m
		idx.memberIDs = append(idx.memberIDs, m.ID)
	}
	sort.Strings(idx.memberIDs)

	// Roles.
	seenRoles := make(map[string]bool, len(v.Roles))
	liveRoles := map[string]bool{}
	for _, r := range v.Roles {
		if seenRoles[r.ID] {
			return nil, fail(ErrReconciliation, "duplicate_role", "duplicate role assignment id %q", r.ID)
		}
		seenRoles[r.ID] = true
		if _, ok := idx.members[r.MemberID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_role_member", "role assignment %s references unknown member %s", r.ID, r.MemberID)
		}
		if r.RevokedAt == nil {
			key := r.MemberID + "\x00" + r.Role
			if liveRoles[key] {
				return nil, fail(ErrReconciliation, "duplicate_live_role", "member %s has duplicate active role %s", r.MemberID, r.Role)
			}
			liveRoles[key] = true
		}
	}

	// Accounts.
	systemAccounts := 0
	memberAccount := make(map[string]string, len(v.Accounts))
	for _, a := range v.Accounts {
		if _, dup := idx.accounts[a.ID]; dup {
			return nil, fail(ErrReconciliation, "duplicate_account", "duplicate account id %q", a.ID)
		}
		if a.IsSystem {
			systemAccounts++
		} else {
			if _, ok := idx.members[a.MemberID]; !ok {
				return nil, fail(ErrReconciliation, "unknown_account_member", "account %s references unknown member %s", a.ID, a.MemberID)
			}
			if prev, dup := memberAccount[a.MemberID]; dup {
				return nil, fail(ErrReconciliation, "duplicate_member_account", "member %s has multiple accounts (%s, %s)", a.MemberID, prev, a.ID)
			}
			memberAccount[a.MemberID] = a.ID
		}
		idx.accounts[a.ID] = a
	}
	if systemAccounts != 1 {
		return nil, fail(ErrReconciliation, "invalid_system_account_count", "expected exactly 1 system account, found %d", systemAccounts)
	}

	// Listings.
	for _, l := range v.Listings {
		if _, dup := idx.listings[l.ID]; dup {
			return nil, fail(ErrReconciliation, "duplicate_listing", "duplicate listing id %q", l.ID)
		}
		if _, ok := idx.members[l.MemberID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_listing_member", "listing %s references unknown member %s", l.ID, l.MemberID)
		}
		idx.listings[l.ID] = l
	}

	// Transactions: pass 1 (index + field checks).
	for _, t := range v.Transactions {
		if _, dup := idx.transactions[t.ID]; dup {
			return nil, fail(ErrReconciliation, "duplicate_transaction", "duplicate transaction id %q", t.ID)
		}
		if _, ok := idx.accounts[t.PayerAccountID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_payer_account", "transaction %s references unknown payer account %s", t.ID, t.PayerAccountID)
		}
		if _, ok := idx.accounts[t.PayeeAccountID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_payee_account", "transaction %s references unknown payee account %s", t.ID, t.PayeeAccountID)
		}
		if t.ListingID != "" {
			if _, ok := idx.listings[t.ListingID]; !ok {
				return nil, fail(ErrReconciliation, "unknown_listing", "transaction %s references unknown listing %s", t.ID, t.ListingID)
			}
		}
		if t.CreatedBy != "" {
			if _, ok := idx.members[t.CreatedBy]; !ok {
				return nil, fail(ErrReconciliation, "unknown_created_by", "transaction %s references unknown created_by member %s", t.ID, t.CreatedBy)
			}
		}
		if t.AcceptedBy != "" {
			if _, ok := idx.members[t.AcceptedBy]; !ok {
				return nil, fail(ErrReconciliation, "unknown_accepted_by", "transaction %s references unknown accepted_by member %s", t.ID, t.AcceptedBy)
			}
		}
		if isPostedStatus(t.Status) {
			if t.CompletedAt == nil || t.LedgerSeq < 1 || t.LedgerSeq > v.Manifest.LedgerSeq {
				return nil, fail(ErrReconciliation, "invalid_posted_tx", "posted transaction %s has invalid completed_at or ledger_seq %d", t.ID, t.LedgerSeq)
			}
		} else {
			if t.CompletedAt != nil || t.LedgerSeq != 0 {
				return nil, fail(ErrReconciliation, "invalid_unposted_tx", "unposted transaction %s must not have completed_at or ledger_seq", t.ID)
			}
		}
		idx.transactions[t.ID] = t
	}

	// Transactions: pass 2 (cross-transaction references & reversal sums).
	reversalSums := map[string]*big.Int{}
	for _, t := range v.Transactions {
		if t.OriginalTxID != "" {
			orig, ok := idx.transactions[t.OriginalTxID]
			if !ok {
				return nil, fail(ErrReconciliation, "unknown_original_tx", "reversal %s references unknown original_tx_id %s", t.ID, t.OriginalTxID)
			}
			if orig.Kind == string(domain.KindReversal) {
				return nil, fail(ErrReconciliation, "reversal_of_reversal", "reversal %s cannot reverse another reversal %s", t.ID, orig.ID)
			}
			if t.Status == string(domain.TxCompleted) {
				s, ok := reversalSums[orig.ID]
				if !ok {
					s = new(big.Int)
					reversalSums[orig.ID] = s
				}
				s.Add(s, big.NewInt(t.Amount))
			}
		}
		if t.RelatedTxID != "" {
			rel, ok := idx.transactions[t.RelatedTxID]
			if !ok || !isPostedStatus(rel.Status) {
				return nil, fail(ErrReconciliation, "invalid_related_tx", "adjustment %s related_tx_id %s is not a posted transaction", t.ID, t.RelatedTxID)
			}
		}
	}
	for _, t := range v.Transactions {
		if t.Kind == string(domain.KindReversal) {
			if t.ReversedTotal != 0 || t.Status == string(domain.TxReversed) {
				return nil, fail(ErrReconciliation, "invalid_reversal_status",
					"reversal transaction %s cannot be reversed (status=%s, reversed_total=%d)", t.ID, t.Status, t.ReversedTotal)
			}
			continue
		}
		got := reversalSums[t.ID]
		if got == nil {
			got = new(big.Int)
		}
		if got.Cmp(big.NewInt(t.ReversedTotal)) != 0 {
			return nil, fail(ErrReconciliation, "reversal_total_mismatch",
				"transaction %s reversed_total %d does not match completed reversals sum %s", t.ID, t.ReversedTotal, got.String())
		}
		if t.Status == string(domain.TxReversed) && t.ReversedTotal != t.Amount {
			return nil, fail(ErrReconciliation, "reversal_status_mismatch",
				"transaction %s has status reversed but reversed_total %d != amount %d", t.ID, t.ReversedTotal, t.Amount)
		}
		if t.Status != string(domain.TxReversed) && t.ReversedTotal == t.Amount {
			return nil, fail(ErrReconciliation, "reversal_status_mismatch",
				"transaction %s has reversed_total %d == amount %d but status is %s", t.ID, t.ReversedTotal, t.Amount, t.Status)
		}
	}

	// Status events.
	seenStatusEvents := make(map[string]bool, len(v.StatusEvents))
	for _, se := range v.StatusEvents {
		if seenStatusEvents[se.ID] {
			return nil, fail(ErrReconciliation, "duplicate_status_event", "duplicate status event id %q", se.ID)
		}
		seenStatusEvents[se.ID] = true
		if _, ok := idx.transactions[se.TxID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_status_event_tx", "status event %s references unknown transaction %s", se.ID, se.TxID)
		}
	}

	// Entries & exact big.Int ledger reconciliation (LED-1, LED-3, LED-7).
	seenEntries := make(map[string]bool, len(v.Entries))
	seenTxAcct := make(map[string]bool, len(v.Entries))
	perTxCount := make(map[string]int, len(v.Transactions))
	perTxSum := make(map[string]*big.Int, len(v.Transactions))
	perAcctSum := make(map[string]*big.Int, len(v.Accounts))
	totalEntrySum := new(big.Int)

	for _, e := range v.Entries {
		if seenEntries[e.ID] {
			return nil, fail(ErrReconciliation, "duplicate_entry", "duplicate entry id %q", e.ID)
		}
		seenEntries[e.ID] = true
		if e.LedgerSeq < 1 || e.LedgerSeq > v.Manifest.LedgerSeq {
			return nil, fail(ErrReconciliation, "entry_outside_snapshot",
				"entry %s ledger_seq %d is outside manifest snapshot 1..%d", e.ID, e.LedgerSeq, v.Manifest.LedgerSeq)
		}
		tx, ok := idx.transactions[e.TxID]
		if !ok {
			return nil, fail(ErrReconciliation, "unknown_entry_tx", "entry %s references unknown transaction %s", e.ID, e.TxID)
		}
		if _, ok := idx.accounts[e.AccountID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_entry_account", "entry %s references unknown account %s", e.ID, e.AccountID)
		}
		pairKey := e.TxID + "\x00" + e.AccountID
		if seenTxAcct[pairKey] {
			return nil, fail(ErrReconciliation, "duplicate_tx_account_entry", "duplicate entry for transaction %s and account %s", e.TxID, e.AccountID)
		}
		seenTxAcct[pairKey] = true

		validSide := (e.AccountID == tx.PayerAccountID && e.Amount == -tx.Amount) ||
			(e.AccountID == tx.PayeeAccountID && e.Amount == tx.Amount)
		if !validSide {
			return nil, fail(ErrReconciliation, "entry_tx_side_mismatch",
				"entry %s (account %s, amount %d) does not match transaction %s sides", e.ID, e.AccountID, e.Amount, tx.ID)
		}
		if e.LedgerSeq != tx.LedgerSeq {
			return nil, fail(ErrReconciliation, "entry_tx_seq_mismatch",
				"entry %s ledger_seq %d does not match transaction %s ledger_seq %d", e.ID, e.LedgerSeq, tx.ID, tx.LedgerSeq)
		}

		amt := big.NewInt(e.Amount)
		perTxCount[e.TxID]++
		if perTxSum[e.TxID] == nil {
			perTxSum[e.TxID] = new(big.Int)
		}
		perTxSum[e.TxID].Add(perTxSum[e.TxID], amt)

		if perAcctSum[e.AccountID] == nil {
			perAcctSum[e.AccountID] = new(big.Int)
		}
		perAcctSum[e.AccountID].Add(perAcctSum[e.AccountID], amt)
		totalEntrySum.Add(totalEntrySum, amt)
	}

	// Verify per-transaction double-entry invariant.
	for _, t := range v.Transactions {
		n := perTxCount[t.ID]
		sum := perTxSum[t.ID]
		if sum == nil {
			sum = new(big.Int)
		}
		if isPostedStatus(t.Status) {
			if n != 2 || sum.Sign() != 0 {
				return nil, fail(ErrReconciliation, "tx_unbalanced",
					"posted transaction %s (%s) has %d entries summing to %s", t.ID, t.Status, n, sum.String())
			}
		} else if n != 0 {
			return nil, fail(ErrReconciliation, "unposted_tx_has_entries",
				"non-posted transaction %s (%s) must have 0 entries, found %d", t.ID, t.Status, n)
		}
	}

	// Verify per-account cached balance == exact sum of entries, and compute
	// the account balance fingerprint.
	maxBalBig := big.NewInt(domain.MaxBalance)
	minBalBig := big.NewInt(-domain.MaxBalance)
	totalBalanceSum := new(big.Int)
	nonzeroIDs := make([]string, 0, len(v.Accounts))
	for _, a := range v.Accounts {
		summed := perAcctSum[a.ID]
		if summed == nil {
			summed = new(big.Int)
		}
		if summed.Cmp(maxBalBig) > 0 || summed.Cmp(minBalBig) < 0 {
			return nil, fail(ErrReconciliation, "account_sum_out_of_bounds", "account %s entry sum %s exceeds +-MaxBalance", a.ID, summed.String())
		}
		if !summed.IsInt64() || summed.Int64() != a.Balance {
			return nil, fail(ErrReconciliation, "account_balance_mismatch",
				"account %s cached balance %d != sum of entries %s", a.ID, a.Balance, summed.String())
		}
		totalBalanceSum.Add(totalBalanceSum, big.NewInt(a.Balance))
		if a.Balance != 0 {
			nonzeroIDs = append(nonzeroIDs, a.ID)
		}
	}

	// Network-wide conservation (LED-1, LED-7).
	if totalEntrySum.Sign() != 0 {
		return nil, fail(ErrReconciliation, "entry_sum_nonzero", "network entry sum is %s (must be 0)", totalEntrySum.String())
	}
	if totalBalanceSum.Sign() != 0 {
		return nil, fail(ErrReconciliation, "balance_total_nonzero", "network balance total is %s (must be 0)", totalBalanceSum.String())
	}

	// Recompute manifest Reconciliation and compare exactly.
	rec := v.Manifest.Reconciliation
	if int64(len(v.Entries)) != rec.Entries {
		return nil, fail(ErrReconciliation, "reconciliation_entries_mismatch",
			"exported entry count %d != manifest reconciliation.entries %d", len(v.Entries), rec.Entries)
	}
	if rec.EntrySum != 0 || rec.BalanceTotal != 0 {
		return nil, fail(ErrReconciliation, "reconciliation_totals_nonzero",
			"manifest reconciliation totals must be zero (entry_sum=%d, balance_total=%d)", rec.EntrySum, rec.BalanceTotal)
	}
	sort.Strings(nonzeroIDs)
	h := sha256.New()
	for _, id := range nonzeroIDs {
		_, _ = fmt.Fprintf(h, "%s,%d\n", id, idx.accounts[id].Balance)
	}
	computedDigest := hex.EncodeToString(h.Sum(nil))
	if int64(len(nonzeroIDs)) != rec.Accounts.NonZero || computedDigest != rec.Accounts.SHA256 {
		return nil, fail(ErrReconciliation, "reconciliation_accounts_mismatch",
			"recomputed accounts digest (nonzero=%d, sha256=%s) != manifest (nonzero=%d, sha256=%s)",
			len(nonzeroIDs), computedDigest, rec.Accounts.NonZero, rec.Accounts.SHA256)
	}

	// Disputes.
	liveDisputeTx := map[string]bool{}
	for _, d := range v.Disputes {
		if _, dup := idx.disputes[d.ID]; dup {
			return nil, fail(ErrReconciliation, "duplicate_dispute", "duplicate dispute id %q", d.ID)
		}
		if _, ok := idx.transactions[d.TxID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_dispute_tx", "dispute %s references unknown transaction %s", d.ID, d.TxID)
		}
		if _, ok := idx.members[d.OpenedBy]; !ok {
			return nil, fail(ErrReconciliation, "unknown_dispute_opener", "dispute %s references unknown opened_by member %s", d.ID, d.OpenedBy)
		}
		if d.Status == string(domain.DisputeOpen) || d.Status == string(domain.DisputeUnderReview) || d.Status == string(domain.DisputePostingPending) {
			if liveDisputeTx[d.TxID] {
				return nil, fail(ErrReconciliation, "duplicate_live_dispute", "transaction %s has multiple live disputes", d.TxID)
			}
			liveDisputeTx[d.TxID] = true
		}
		idx.disputes[d.ID] = d
	}

	// Activity signals.
	seenSignals := make(map[string]bool, len(v.Signals))
	seenSignalKey := make(map[string]bool, len(v.Signals))
	for _, s := range v.Signals {
		if seenSignals[s.ID] {
			return nil, fail(ErrReconciliation, "duplicate_signal", "duplicate signal id %q", s.ID)
		}
		seenSignals[s.ID] = true
		if _, ok := idx.members[s.MemberID]; !ok {
			return nil, fail(ErrReconciliation, "unknown_signal_member", "signal %s references unknown member %s", s.ID, s.MemberID)
		}
		if s.OtherMemberID != "" {
			if _, ok := idx.members[s.OtherMemberID]; !ok {
				return nil, fail(ErrReconciliation, "unknown_signal_other_member", "signal %s references unknown other_member_id %s", s.ID, s.OtherMemberID)
			}
		}
		if s.ResolvedBy != "" {
			if _, ok := idx.members[s.ResolvedBy]; !ok {
				return nil, fail(ErrReconciliation, "unknown_signal_resolver", "signal %s references unknown resolved_by member %s", s.ID, s.ResolvedBy)
			}
		}
		ukey := fmt.Sprintf("%s\x00%s\x00%s\x00%d", s.Kind, s.MemberID, s.OtherMemberID, s.PeriodStart)
		if seenSignalKey[ukey] {
			return nil, fail(ErrReconciliation, "duplicate_signal_period", "duplicate signal for %s/%s/%s at period %d", s.Kind, s.MemberID, s.OtherMemberID, s.PeriodStart)
		}
		seenSignalKey[ukey] = true
	}

	return idx, nil
}

// verifyAuditChain validates contiguous sequences 1..N, prev_hash chaining from
// "", and exact integrity.AuditHash match (recovering the cryptographically
// committed audit_subjects member set for every event).
func verifyAuditChain(v *VerifiedArchive, idx *archiveIndex) error {
	seenIDs := make(map[string]bool, len(v.AuditEvents))
	prevHash := ""
	for i := range v.AuditEvents {
		ev := &v.AuditEvents[i]
		wantSeq := int64(i + 1)
		if seenIDs[ev.ID] {
			return fail(ErrAuditChain, "duplicate_audit_id", "duplicate audit event id %q", ev.ID)
		}
		seenIDs[ev.ID] = true
		if ev.Seq != wantSeq {
			return fail(ErrAuditChain, "audit_seq_gap", "audit sequence gap or disorder: got seq %d, want %d", ev.Seq, wantSeq)
		}
		if ev.PrevHash != prevHash {
			return fail(ErrAuditChain, "audit_chain_broken", "audit event %d prev_hash does not match previous event hash", ev.Seq)
		}
		domainEv := &domain.AuditEvent{
			ID:            ev.ID,
			NetworkID:     v.Manifest.NetworkID,
			Seq:           ev.Seq,
			OccurredAt:    time.UnixMilli(ev.OccurredAt).UTC(),
			ActorType:     domain.ActorType(ev.ActorType),
			ActorID:       ev.ActorID,
			Action:        ev.Action,
			TargetType:    ev.TargetType,
			TargetID:      ev.TargetID,
			RequestID:     ev.RequestID,
			IdemRef:       ev.IdemRef,
			SummaryBefore: ev.SummaryBefore,
			SummaryAfter:  ev.SummaryAfter,
			Reason:        ev.Reason,
			PrevHash:      ev.PrevHash,
			Hash:          ev.Hash,
		}
		subjects, ok := resolveAuditSubjects(domainEv, idx)
		if !ok {
			return fail(ErrAuditChain, "audit_hash_mismatch",
				"audit event %d (%s) content does not match its recorded hash", ev.Seq, ev.ID)
		}
		ev.SubjectIDs = subjects
		prevHash = ev.Hash
	}
	return nil
}

// resolveAuditSubjects finds the unique member-id subject set whose SHA-256
// commitment equals ev.Hash. Because audit_events exports omit audit_subjects
// while AuditHash commits to sorted SubjectIDs, deterministic target-derived
// candidates match in O(1) for standard ledger events, with a bounded fallback
// over exported member IDs for non-exported target tables (reports,
// pending_adjustments, admin_recovery).
func resolveAuditSubjects(ev *domain.AuditEvent, idx *archiveIndex) ([]string, bool) {
	tried := map[string]bool{}
	try := func(cand []string) ([]string, bool) {
		norm := dedupeSorted(cand)
		key := strings.Join(norm, ",")
		if tried[key] {
			return nil, false
		}
		tried[key] = true
		ev.SubjectIDs = norm
		if integrity.AuditHash(ev) == ev.Hash {
			return norm, true
		}
		return nil, false
	}

	// 1. Empty subjects (network.*, policy.changed, listing.*, export.created, ...).
	if s, ok := try(nil); ok {
		return s, true
	}

	// 2. Deterministic O(1) target-derived candidates.
	switch ev.TargetType {
	case "member":
		if ev.TargetID != "" {
			if s, ok := try([]string{ev.TargetID}); ok {
				return s, true
			}
		}
	case "account":
		if acc, ok := idx.accounts[ev.TargetID]; ok && acc.MemberID != "" {
			if s, ok := try([]string{acc.MemberID}); ok {
				return s, true
			}
		}
	case "transaction":
		if tx, ok := idx.transactions[ev.TargetID]; ok {
			p1 := idx.accounts[tx.PayerAccountID].MemberID
			p2 := idx.accounts[tx.PayeeAccountID].MemberID
			if s, ok := try([]string{p1, p2}); ok {
				return s, true
			}
			if tx.OriginalTxID != "" {
				if orig, ok := idx.transactions[tx.OriginalTxID]; ok {
					op1 := idx.accounts[orig.PayerAccountID].MemberID
					op2 := idx.accounts[orig.PayeeAccountID].MemberID
					if s, ok := try([]string{op1, op2}); ok {
						return s, true
					}
				}
			}
			if p1 != "" {
				if s, ok := try([]string{p1}); ok {
					return s, true
				}
			}
			if p2 != "" {
				if s, ok := try([]string{p2}); ok {
					return s, true
				}
			}
		}
	case "dispute":
		if d, ok := idx.disputes[ev.TargetID]; ok {
			if tx, ok := idx.transactions[d.TxID]; ok {
				p1 := idx.accounts[tx.PayerAccountID].MemberID
				p2 := idx.accounts[tx.PayeeAccountID].MemberID
				if s, ok := try([]string{p1, p2}); ok {
					return s, true
				}
			}
			if s, ok := try([]string{d.OpenedBy}); ok {
				return s, true
			}
		}
	}

	// 3. Actor as subject (network.created, terms.accepted, report.created, ...).
	if ev.ActorID != "" {
		if _, ok := idx.members[ev.ActorID]; ok {
			if s, ok := try([]string{ev.ActorID}); ok {
				return s, true
			}
		}
	}

	// 4. Single-member fallback for non-exported target tables (pending_adjustment,
	// report, admin_recovery, closure_challenge).
	for _, mid := range idx.memberIDs {
		if s, ok := try([]string{mid}); ok {
			return s, true
		}
	}

	// 5. Bounded two-member fallback (e.g. admin_recovery.listed across 2 requesters).
	if len(idx.memberIDs) <= 64 {
		for i := 0; i < len(idx.memberIDs); i++ {
			for j := i + 1; j < len(idx.memberIDs); j++ {
				if s, ok := try([]string{idx.memberIDs[i], idx.memberIDs[j]}); ok {
					return s, true
				}
			}
		}
	}

	ev.SubjectIDs = nil
	return nil, false
}

func dedupeSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// deriveNetworkMetadata inspects lifecycle audit events, policies, and members
// to infer the network's original slug, status, and creation timestamp.
func deriveNetworkMetadata(v *VerifiedArchive) {
	status := string(domain.NetworkActive)
	var createdAt int64
	hasCreated := false
	hasLifecycle := false

	for _, ev := range v.AuditEvents {
		switch ev.Action {
		case domain.ActNetworkCreated:
			status = string(domain.NetworkSetup)
			hasLifecycle = true
			if !hasCreated {
				createdAt = ev.OccurredAt
				hasCreated = true
			}
			if ev.SummaryAfter != "" {
				var after map[string]any
				if err := json.Unmarshal([]byte(ev.SummaryAfter), &after); err == nil {
					if slug, ok := after["slug"].(string); ok && slugRE.MatchString(slug) {
						v.DerivedSlug = slug
					}
				}
			}
		case domain.ActNetworkActivated:
			status = string(domain.NetworkActive)
			hasLifecycle = true
		case domain.ActNetworkClosed:
			status = string(domain.NetworkClosed)
			hasLifecycle = true
		}
	}
	if !hasLifecycle {
		status = string(domain.NetworkActive)
	}
	if !hasCreated {
		createdAt = v.Manifest.GeneratedAt.UnixMilli()
		for _, p := range v.Policies {
			if p.EffectiveAt < createdAt {
				createdAt = p.EffectiveAt
			}
		}
		for _, m := range v.Members {
			if m.JoinedAt < createdAt {
				createdAt = m.JoinedAt
			}
		}
	}
	if v.DerivedSlug == "" {
		sum := sha256.Sum256([]byte(v.Manifest.NetworkID))
		v.DerivedSlug = "imported-" + hex.EncodeToString(sum[:8])
	}
	v.DerivedStatus = status
	v.DerivedAt = createdAt
}
