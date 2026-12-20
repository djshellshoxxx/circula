package service_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// fr095Export builds the fixture network (fixed clock, sequential ids, three
// trades and adjustments, one reason that needs CSV quoting and the SEC-017
// apostrophe) and returns every file of its ledger export.
func fr095Export(t *testing.T, format service.ExportFormat) map[string][]byte {
	t.Helper()
	w := newWorld(t, nil)
	w.Clock.Advance(time.Hour)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 2500)
	w.Clock.Advance(90 * time.Minute)
	w.Trade(w.net.ID, w.b, w.admin, w.bM, w.adminM, 700)
	w.Clock.Advance(time.Hour)
	tu.Must(w.adjust(w.admin, w.aM, 100, service.AdjustCredit, `=bonus, "Q3" round`))
	w.Clock.Advance(time.Minute)
	sink := &service.MemSink{}
	tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportLedger, format, sink))
	out := map[string][]byte{}
	for _, name := range sink.Names() {
		out[name] = sink.Bytes(name)
	}
	return out
}

// FR-095: the export of the fixture network equals the committed expected
// package byte for byte, for CSV and for JSON (stricter than the "semantically
// equal" the requirement asks of JSON). Any change to a column, a value format,
// a line ending, a quoting rule, the manifest or a checksum fails the test. Set
// CIRCULA_UPDATE_GOLDEN=1 to rewrite the fixtures after a reviewed change, and
// raise the export schema version when the change is not backward compatible
// (docs/api/export-schema.md).
func TestFR095ExportMatchesGoldenBytes(t *testing.T) {
	for _, tc := range []struct {
		format service.ExportFormat
		dir    string
	}{{service.FormatCSV, "ledger_csv"}, {service.FormatJSON, "ledger_json"}} {
		t.Run(tc.dir, func(t *testing.T) {
			got := fr095Export(t, tc.format)
			// The fixture must be reproducible, or no golden file can hold it.
			again := fr095Export(t, tc.format)
			for name, b := range got {
				if !bytes.Equal(b, again[name]) {
					t.Fatalf("%s differs between two builds of the same fixture: the export is not deterministic", name)
				}
			}
			dir := filepath.Join("testdata", "fr095", tc.dir)
			if os.Getenv("CIRCULA_UPDATE_GOLDEN") == "1" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				for name, b := range got {
					if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("golden package missing: %v", err)
			}
			var want, have []string
			for _, e := range ents {
				want = append(want, e.Name())
			}
			for name := range got {
				have = append(have, name)
			}
			sort.Strings(want)
			sort.Strings(have)
			if len(want) != len(have) {
				t.Fatalf("package files %v, golden has %v", have, want)
			}
			for i := range want {
				if want[i] != have[i] {
					t.Fatalf("package files %v, golden has %v", have, want)
				}
			}
			for _, name := range want {
				golden, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(golden, got[name]) {
					off := 0
					for off < len(golden) && off < len(got[name]) && golden[off] == got[name][off] {
						off++
					}
					t.Errorf("%s differs from the golden file at byte %d (got %d bytes, golden %d)", name, off, len(got[name]), len(golden))
				}
			}
		})
	}
}

// FR-090/095: one real payment, viewed by the payer. Only opaque IDs come
// from setup. The expected rows use no export projection or money formatter.
func TestFR095MemberExportGolden(t *testing.T) {
	f := tu.NewFixture(t)
	proposedAt := f.Clock.Now().UnixMilli()
	tx := tu.Must(f.Svc.ProposeTransaction(f.Ctx, f.Alice, f.Net.ID, service.ProposeInput{
		CounterpartyID: f.BobM.ID, Direction: service.ProposerPays, Amount: 1205,
		Note: `=tea, "leaf"`, IdempotencyKey: f.Key(),
	}))
	f.Clock.Advance(time.Second)
	postedAt := f.Clock.Now().UnixMilli()
	tu.Must(f.Svc.AcceptTransaction(f.Ctx, f.Bob, f.Net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: f.Key()}))
	history := tu.Must(f.Svc.GetTransaction(f.Ctx, f.Alice, f.Net.ID, tx.ID))
	var debitID string
	for _, entry := range history.Entries {
		if entry.AccountID == tx.PayerAccountID {
			debitID = entry.ID
		}
	}
	if debitID == "" {
		t.Fatal("fixture lacks a payer entry")
	}
	f.Clock.Advance(time.Second)
	generated := f.Clock.Now().Format(time.RFC3339Nano)

	// LF terminators, a literal signed debit, and CSV-only spreadsheet
	// protection with embedded comma and quote escaping (SEC-017).
	transactions := fmt.Sprintf(`id,kind,status,my_role,amount,amount_formatted,payer_name,payee_name,note,reason,original_tx_id,proposed_at,completed_at,ledger_seq
%s,trade,completed,payer,1205,12.05,alice,bob,"'=tea, ""leaf""",,,%d,%d,1
`, tx.ID, proposedAt, postedAt)
	entries := fmt.Sprintf(`id,tx_id,amount,amount_formatted,ledger_seq,posted_at
%s,%s,-1205,-12.05,1,%d
`, debitID, tx.ID, postedAt)
	document := fmt.Sprintf(`{
      "schema_version":1,"network_id":%q,"scope":"mine","decimals":2,"ledger_seq":1,"generated_at":%q,
      "tables":{
        "transactions":[{"id":%q,"kind":"trade","status":"completed","my_role":"payer",
          "amount":1205,"amount_formatted":"12.05","payer_name":"alice","payee_name":"bob",
          "note":"=tea, \"leaf\"","reason":"","original_tx_id":"","proposed_at":%d,"completed_at":%d,"ledger_seq":1}],
        "entries":[{"id":%q,"tx_id":%q,"amount":-1205,"amount_formatted":"-12.05","ledger_seq":1,"posted_at":%d}]
      }
    }`, f.Net.ID, generated, tx.ID, proposedAt, postedAt, debitID, tx.ID, postedAt)

	compareJSON := func(name string, got []byte, want string) {
		t.Helper()
		var actual, expected any
		noErr(t, json.Unmarshal(got, &actual))
		noErr(t, json.Unmarshal([]byte(want), &expected))
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("%s differs from expected fixture: %s", name, got)
		}
	}
	file := func(name string, rows int, data []byte) string {
		return fmt.Sprintf(`{"name":%q,"rows":%d,"bytes":%d,"sha256":"%x"}`, name, rows, len(data), sha256.Sum256(data))
	}
	for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			sink := &service.MemSink{}
			tu.Must(f.Svc.Export(f.Ctx, f.Alice, f.Net.ID, service.ExportMine, format, sink))
			var files string
			if format == service.FormatCSV {
				if !slices.Equal(sink.Names(), []string{"entries.csv", "manifest.json", "transactions.csv"}) {
					t.Fatal("unexpected CSV file set")
				}
				for name, want := range map[string]string{"transactions.csv": transactions, "entries.csv": entries} {
					if got := string(sink.Bytes(name)); got != want {
						t.Fatalf("%s: got %q, want %q", name, got, want)
					}
				}
				files = file("transactions.csv", 1, []byte(transactions)) + "," + file("entries.csv", 1, []byte(entries))
			} else {
				if !slices.Equal(sink.Names(), []string{"manifest.json", "mine.json"}) {
					t.Fatal("unexpected JSON file set")
				}
				data := sink.Bytes("mine.json")
				compareJSON("mine.json", data, document)
				// JSON key order is immaterial, but the manifest must bind
				// the exact bytes of the semantically checked document.
				files = file("mine.json", 2, data)
			}
			compareJSON("manifest.json", sink.Bytes("manifest.json"), fmt.Sprintf(`{
              "schema_version":1,"network_id":%q,"scope":"mine","format":%q,"decimals":2,
              "ledger_seq":1,"generated_at":%q,"files":[%s],
              "reconciliation":{"entries":1,"entry_sum":-1205,"balance_total":-1205}
            }`, f.Net.ID, format, generated, files))
		})
	}
}
