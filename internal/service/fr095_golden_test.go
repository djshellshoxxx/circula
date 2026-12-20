package service_test

import (
	"bytes"
	"os"
	"path/filepath"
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
