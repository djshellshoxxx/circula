package service_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// checkExportPackage applies the ledger export's format rules (DAT-037, DAT-039,
// DAT-040) to one export: manifest header, and for every listed file a matching
// size, SHA-256 and row count; CSV files are UTF-8 RFC 4180 with a header row
// and CRLF or LF line ends as the ledger export writes them. It returns the
// line terminator seen in CSV files ("" when there were none).
func checkExportPackage(t *testing.T, label string, man service.Manifest, sink *service.MemSink, format service.ExportFormat) string {
	t.Helper()
	if man.SchemaVersion != 1 || man.Format != format || man.LedgerSeq <= 0 || man.NetworkID == "" || man.GeneratedAt.IsZero() || len(man.Files) == 0 {
		t.Fatalf("%s manifest header: %+v", label, man)
	}
	eol := ""
	for _, f := range man.Files {
		b := sink.Bytes(f.Name)
		sum := sha256.Sum256(b)
		if int64(len(b)) != f.Bytes || hex.EncodeToString(sum[:]) != f.SHA256 {
			t.Errorf("%s %s: size or checksum does not match the manifest", label, f.Name)
		}
		if !utf8.Valid(b) {
			t.Errorf("%s %s: not UTF-8", label, f.Name)
		}
		switch format {
		case service.FormatCSV:
			if !strings.HasSuffix(f.Name, ".csv") {
				t.Errorf("%s %s: CSV export file without .csv name", label, f.Name)
			}
			r := csv.NewReader(bytes.NewReader(b)) // FieldsPerRecord 0: every record has the header's width
			recs, err := r.ReadAll()
			if err != nil || len(recs) == 0 {
				t.Fatalf("%s %s: %v (%d records)", label, f.Name, err, len(recs))
			}
			if int64(len(recs)-1) != f.Rows {
				t.Errorf("%s %s: %d data rows, manifest says %d", label, f.Name, len(recs)-1, f.Rows)
			}
			this := "\n"
			if bytes.Contains(b, []byte("\r\n")) {
				this = "\r\n"
			}
			if eol != "" && eol != this {
				t.Errorf("%s: mixed line endings across files", label)
			}
			eol = this
		case service.FormatJSON:
			var doc struct {
				SchemaVersion int                         `json:"schema_version"`
				LedgerSeq     int64                       `json:"ledger_seq"`
				Tables        map[string][]map[string]any `json:"tables"`
			}
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatalf("%s %s: %v", label, f.Name, err)
			}
			if doc.SchemaVersion != man.SchemaVersion || doc.LedgerSeq != man.LedgerSeq {
				t.Errorf("%s %s: header %d/%d vs manifest %d/%d", label, f.Name, doc.SchemaVersion, doc.LedgerSeq, man.SchemaVersion, man.LedgerSeq)
			}
			var n int64
			for _, rows := range doc.Tables {
				n += int64(len(rows))
			}
			if n != f.Rows {
				t.Errorf("%s %s: %d rows, manifest says %d", label, f.Name, n, f.Rows)
			}
		}
	}
	return eol
}

// DAT-032: audit events are exported in the same format as the ledger export.
// The audit scope and the ledger scope pass the same package checks in CSV and
// JSON, share the manifest schema, decimals and CSV dialect, and the audit
// table has the same columns and row encoding as in the full export.
func TestAuditExportUsesLedgerExportFormat(t *testing.T) {
	w := newWorld(t, nil)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 2500)

	for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
		ledger, audit := &service.MemSink{}, &service.MemSink{}
		manL := tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportLedger, format, ledger))
		manA := tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportAudit, format, audit))
		eolL := checkExportPackage(t, "ledger "+string(format), *manL, ledger, format)
		eolA := checkExportPackage(t, "audit "+string(format), *manA, audit, format)
		if eolL != eolA {
			t.Errorf("%s: ledger export ends lines with %q, audit export with %q", format, eolL, eolA)
		}
		if manA.Decimals != manL.Decimals || manA.NetworkID != manL.NetworkID || manA.SchemaVersion != manL.SchemaVersion {
			t.Errorf("%s: manifests differ: ledger %+v audit %+v", format, manL, manA)
		}
		// The manifests use the same JSON shape: the audit manifest has no key the
		// ledger manifest lacks (reconciliation belongs to scopes with entries).
		keys := func(m service.Manifest) map[string]bool {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(tu.Must(json.Marshal(m)), &obj); err != nil {
				t.Fatal(err)
			}
			out := map[string]bool{}
			for k := range obj {
				out[k] = true
			}
			return out
		}
		kl := keys(*manL)
		for k := range keys(*manA) {
			if !kl[k] {
				t.Errorf("%s: audit manifest key %q is not in the ledger manifest", format, k)
			}
		}
	}

	// The audit table is encoded the same way in the audit scope as in the full
	// export: same header, and the rows the full export saw reappear byte for byte
	// (later exports only append their own audit events).
	full, audit := &service.MemSink{}, &service.MemSink{}
	tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportFull, service.FormatCSV, full))
	tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportAudit, service.FormatCSV, audit))
	fb, ab := full.Bytes("audit_events.csv"), audit.Bytes("audit_events.csv")
	if len(fb) == 0 || len(ab) == 0 {
		t.Fatalf("audit_events.csv missing: full %v, audit %v", full.Names(), audit.Names())
	}
	if !bytes.HasPrefix(ab, fb) {
		t.Error("audit-scope audit_events.csv does not extend the full export's audit_events.csv byte for byte")
	}
	if len(ab) == len(fb) {
		t.Error("the full export was not itself recorded as an audit event")
	}
}
