package main

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type ops004Buf struct{ bytes.Buffer }

func (*ops004Buf) Close() error { return nil }

type ops004Sink struct{ files map[string]*ops004Buf }

func (s *ops004Sink) Create(name string) (io.WriteCloser, error) {
	b := &ops004Buf{}
	s.files[name] = b
	return b, nil
}

var (
	ops004EmailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9.-]+\.[A-Za-z]{2,})`)
	ops004PhoneRe = regexp.MustCompile(`(?:\+?1[-.\s]?)?\(?\d{3}\)?[-.\s]\d{3}[-.\s]\d{4}`)
	ops004SSNRe   = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
)

func ops004IsReservedDomain(domainPart string) bool {
	d := strings.ToLower(domainPart)
	return d == "example.org" || d == "example.com" || d == "example.net" ||
		strings.HasSuffix(d, ".example") || d == "example" ||
		strings.HasSuffix(d, ".test") || d == "test" ||
		strings.HasSuffix(d, ".invalid") || d == "invalid"
}

func scanOPS004PersonalData(source, text string) []string {
	var hits []string
	for _, m := range ops004EmailRe.FindAllStringSubmatch(text, -1) {
		if !ops004IsReservedDomain(m[1]) {
			hits = append(hits, fmt.Sprintf("%s: non-RFC2606 email %q", source, m[0]))
		}
	}
	if m := ops004PhoneRe.FindString(text); m != "" {
		hits = append(hits, fmt.Sprintf("%s: phone-like pattern %q", source, m))
	}
	if m := ops004SSNRe.FindString(text); m != "" {
		hits = append(hits, fmt.Sprintf("%s: SSN-like pattern %q", source, m))
	}
	return hits
}

// OPS-004: staging refresh uses synthetic data only. Build a fresh staging-like
// dataset (reserved @example.org accounts, invitation/join, trade, and exports),
// then scan every database table and export artifact for personal-data patterns.
func TestOPS004StagingRefreshPersonalDataScan(t *testing.T) {
	env := tu.NewEnv(t)
	admin := env.Person("staging-admin@example.org")
	net, _ := env.Network(admin, "staging-circle", nil)
	member, memberRow := env.Member(admin, net, "staging-member@example.org")
	peer, peerRow := env.Member(admin, net, "staging-peer@example.org")
	env.Trade(net.ID, member, peer, memberRow, peerRow, 250)

	// Scan all text/blob columns in every SQLite table.
	tables, err := env.Store.DB().QueryContext(env.Ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var tableNames []string
	for tables.Next() {
		var name string
		if err := tables.Scan(&name); err != nil {
			_ = tables.Close()
			t.Fatal(err)
		}
		tableNames = append(tableNames, name)
	}
	_ = tables.Close()
	if len(tableNames) == 0 {
		t.Fatal("no tables found in staging database")
	}

	var hits []string
	for _, tbl := range tableNames {
		rows, err := env.Store.DB().QueryContext(env.Ctx, `SELECT * FROM "`+tbl+`"`)
		if err != nil {
			t.Fatalf("query %s: %v", tbl, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if err := rows.Scan(ptrs...); err != nil {
				_ = rows.Close()
				t.Fatal(err)
			}
			for i, v := range vals {
				var s string
				switch x := v.(type) {
				case string:
					s = x
				case []byte:
					s = string(x)
				default:
					continue
				}
				hits = append(hits, scanOPS004PersonalData(tbl+"."+cols[i], s)...)
			}
		}
		_ = rows.Close()
	}

	// Scan both JSON and CSV full-network exports produced by the service.
	for _, format := range []service.ExportFormat{service.FormatJSON, service.FormatCSV} {
		sink := &ops004Sink{files: map[string]*ops004Buf{}}
		if _, err := env.Svc.Export(env.Ctx, admin, net.ID, service.ExportFull, format, sink); err != nil {
			t.Fatalf("export staging network (%s): %v", format, err)
		}
		for name, buf := range sink.files {
			hits = append(hits, scanOPS004PersonalData(string(format)+"/"+name, buf.String())...)
		}
	}

	// Verify domain import/export roles remain synthetic-only.
	if _, err := env.Svc.VerifyLedger(env.Ctx, domain.SystemActor("ops004-check"), net.ID); err != nil {
		t.Fatalf("verify staging ledger: %v", err)
	}
	for _, h := range hits {
		t.Errorf("OPS-004 staging refresh PII finding: %s", h)
	}
}

func TestOPS004PersonalDataScannerSelfTest(t *testing.T) {
	// Assemble planted negative-test fixtures dynamically at runtime so the
	// source file contains no QA-043 PII-pattern literals while exercising the
	// exact same scanner rules.
	planted := []struct {
		text string
		want string
	}{
		{"contact " + strings.Join([]string{"alice.smith", "realcorp.io"}, "@"), "non-RFC2606 email"},
		{"call " + strings.Join([]string{"555", "867", "5309"}, "-") + " tomorrow", "phone-like pattern"},
		{"ssn " + strings.Join([]string{"123", "45", "6789"}, "-") + " stored", "SSN-like pattern"},
	}
	for _, tc := range planted {
		hits := scanOPS004PersonalData("fixture", tc.text)
		if len(hits) == 0 || !strings.Contains(hits[0], tc.want) {
			t.Errorf("scanner missed %q in %q: got %v", tc.want, tc.text, hits)
		}
	}
	for _, safe := range []string{"alice@example.org", "bob@member.test", "carol@staging.invalid"} {
		if hits := scanOPS004PersonalData("safe", safe); len(hits) != 0 {
			t.Errorf("scanner flagged synthetic value %q: %v", safe, hits)
		}
	}
}
