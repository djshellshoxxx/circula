package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func TestOperatorExportAuthorizationAndValidation(t *testing.T) {
	w := newWorld(t, nil)
	op := domain.OperatorActor("req-exp", "Olga Operator")
	sink := &service.MemSink{}

	// Non-system actors are refused.
	for _, a := range []domain.Actor{w.admin, w.a} {
		_, err := w.Svc.OperatorExport(w.Ctx, a, service.OperatorExportInput{
			Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
		}, sink)
		wantCode(t, err, domain.ErrForbidden)
	}

	// Missing operator label is refused.
	_, err := w.Svc.OperatorExport(w.Ctx, domain.SystemActor("req-exp"), service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
	}, sink)
	wantCode(t, err, domain.ErrValidation)

	// Missing/short reason is refused.
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "no",
	}, sink)
	wantCode(t, err, domain.ErrValidation)

	// Forbidden / unknown / wildcard / mine scopes are refused.
	for _, sc := range []service.ExportScope{"", "*", "all", service.ExportMine, "bogus"} {
		_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
			Network: "demo", Scope: sc, Format: service.FormatJSON, Reason: "audit request 1",
		}, sink)
		wantCode(t, err, domain.ErrValidation)
	}

	// Invalid format is refused.
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: "xml", Reason: "audit request 1",
	}, sink)
	wantCode(t, err, domain.ErrValidation)

	// Missing network or nil sink is refused.
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
	}, sink)
	wantCode(t, err, domain.ErrValidation)
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
	}, nil)
	wantCode(t, err, domain.ErrValidation)

	// Without a live break-glass session -> Forbidden.
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
	}, sink)
	wantCode(t, err, domain.ErrForbidden)

	// Break-glass on another network does not authorize "demo".
	otherNet, _ := w.Network(w.admin, "other", nil)
	bgOther := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: otherNet.Slug, Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "other net", TTL: time.Hour,
	}))
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1", BreakGlassSessionID: bgOther.ID,
	}, sink)
	wantCode(t, err, domain.ErrForbidden)

	// Two live break-glass sessions on "demo" without explicit session -> Validation.
	bg1 := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "ticket 1", TTL: time.Hour,
	}))
	_ = tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "ticket 2", TTL: time.Hour,
	}))
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
	}, sink)
	wantCode(t, err, domain.ErrValidation)

	// Closed break-glass session -> Forbidden.
	_ = tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, bg1.ID, "done"))
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1", BreakGlassSessionID: bg1.ID,
	}, sink)
	wantCode(t, err, domain.ErrForbidden)

	// Expired break-glass session -> Forbidden.
	w.Clock.Advance(2 * time.Hour)
	_, err = w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
		Network: "demo", Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "audit request 1",
	}, sink)
	wantCode(t, err, domain.ErrForbidden)
}

func TestOperatorExportScopedFormatsAuditAndAdminNotice(t *testing.T) {
	w := newWorld(t, nil)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1500)

	// Separate network to verify strict tenant isolation.
	otherAdmin := w.Person("other-admin@example.org")
	otherNet, _ := w.Network(otherAdmin, "isolated-net", nil)
	otherA, otherAM := w.Member(otherAdmin, otherNet, "other-a@example.org")
	otherB, otherBM := w.Member(otherAdmin, otherNet, "other-b@example.org")
	w.Trade(otherNet.ID, otherA, otherB, otherAM, otherBM, 9999)

	bg := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "compliance ticket 77", TTL: time.Hour,
	}))
	op := domain.OperatorActor("req-exp-ok", "Olga Operator")

	cases := []struct {
		scope  service.ExportScope
		format service.ExportFormat
		hasRec bool
	}{
		{service.ExportLedger, service.FormatJSON, true},
		{service.ExportLedger, service.FormatCSV, true},
		{service.ExportMembers, service.FormatJSON, false},
		{service.ExportAudit, service.FormatCSV, false},
		{service.ExportFull, service.FormatJSON, true},
	}

	for _, tc := range cases {
		sink := &service.MemSink{}
		man, err := w.Svc.OperatorExport(w.Ctx, op, service.OperatorExportInput{
			Network:             "demo",
			Scope:               tc.scope,
			Format:              tc.format,
			Reason:              "compliance ticket 77 export",
			BreakGlassSessionID: bg.ID,
		}, sink)
		if err != nil {
			t.Fatalf("scope=%s format=%s: %v", tc.scope, tc.format, err)
		}
		if man.SchemaVersion != service.ExportSchemaVersion || man.NetworkID != w.net.ID || man.Scope != tc.scope || man.Format != tc.format {
			t.Errorf("manifest header mismatch: %+v", man)
		}
		if len(man.Files) == 0 || len(sink.Bytes("manifest.json")) == 0 {
			t.Errorf("scope=%s format=%s missing files or manifest.json", tc.scope, tc.format)
		}
		if tc.hasRec {
			if man.Reconciliation == nil || man.Reconciliation.EntrySum != 0 || man.Reconciliation.BalanceTotal != 0 || man.Reconciliation.Accounts == nil {
				t.Errorf("scope=%s reconciliation = %+v, want balanced with account digest", tc.scope, man.Reconciliation)
			}
		}
		// Never expose secrets, password hashes, or other network's data.
		for _, name := range sink.Names() {
			content := string(sink.Bytes(name))
			for _, bad := range []string{"$argon2id$", otherNet.ID, "isolated-net", "other-a@example.org", "correct horse battery"} {
				if strings.Contains(content, bad) {
					t.Errorf("export %s/%s file %s leaked %q", tc.scope, tc.format, name, bad)
				}
			}
		}
	}

	// Dual-scope audit: platform + target network, ZERO in isolated-net.
	if got := countStr(w.auditActions(""), domain.ActExport); got != len(cases) {
		t.Errorf("platform ActExport count = %d, want %d", got, len(cases))
	}
	if got := countStr(w.auditActions(w.net.ID), domain.ActExport); got != len(cases) {
		t.Errorf("network ActExport count = %d, want %d", got, len(cases))
	}
	if got := countStr(w.auditActions(otherNet.ID), domain.ActExport); got != 0 {
		t.Errorf("other network ActExport count = %d, want 0", got)
	}

	// Verify audit attribution fields on target network's ActExport.
	var netEvs []*domain.AuditEvent
	if err := w.Store.View(w.Ctx, func(tx store.Tx) error {
		var err error
		netEvs, err = tx.ListAudit(w.net.ID, store.AuditFilter{Action: domain.ActExport, Limit: 10})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(netEvs) == 0 {
		t.Fatal("missing network ActExport audit events")
	}
	after := netEvs[0].SummaryAfter
	for _, want := range []string{bg.ID, "Olga Operator", "Sam Approver", "scope", "format"} {
		if !strings.Contains(after, want) {
			t.Errorf("network ActExport summary missing %q: %s", want, after)
		}
	}

	// Verify active network admin received inbox notification, and other network's admin did not.
	var demoNotifs, otherNotifs int
	var sampleBody string
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*), COALESCE(MAX(body),'') FROM notifications WHERE network_id = ? AND kind = ?`,
		w.net.ID, service.NotifOperatorExport).Scan(&demoNotifs, &sampleBody); err != nil {
		t.Fatal(err)
	}
	if demoNotifs != len(cases) {
		t.Errorf("admin inbox notifications = %d, want %d", demoNotifs, len(cases))
	}
	for _, want := range []string{"Olga Operator", "Sam Approver", "compliance ticket 77 export", bg.ID} {
		if !strings.Contains(sampleBody, want) {
			t.Errorf("admin notification body missing %q: %s", want, sampleBody)
		}
	}
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM notifications WHERE network_id = ? AND kind = ?`,
		otherNet.ID, service.NotifOperatorExport).Scan(&otherNotifs); err != nil {
		t.Fatal(err)
	}
	if otherNotifs != 0 {
		t.Errorf("other network admin notifications = %d, want 0", otherNotifs)
	}
}

func TestOperatorExportEnforcesMaxBytesBound(t *testing.T) {
	e := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.ExportMaxBytes = 128
	})
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "bounded", nil)
	bg := tu.Must(e.Svc.OpenBreakGlass(e.Ctx, sys, service.OpenBreakGlassInput{
		Network: net.Slug, Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "size test", TTL: time.Hour,
	}))
	op := domain.OperatorActor("req-exp-size", "Olga Operator")
	sink := &service.MemSink{}
	_, err := e.Svc.OperatorExport(e.Ctx, op, service.OperatorExportInput{
		Network: net.Slug, Scope: service.ExportFull, Format: service.FormatJSON, Reason: "size test export", BreakGlassSessionID: bg.ID,
	}, sink)
	wantCode(t, err, domain.ErrValidation)
	if !strings.Contains(err.Error(), "maximum allowed size") {
		t.Errorf("unexpected error: %v", err)
	}
}

type viewHookStore struct {
	store.Store
	beforeView func()
}

func (v *viewHookStore) View(ctx context.Context, fn func(store.Tx) error) error {
	if v.beforeView != nil {
		v.beforeView()
	}
	return v.Store.View(ctx, fn)
}

func TestOperatorExportRechecksBreakGlassInSnapshot(t *testing.T) {
	var clk *tu.Clock
	armed := false
	e := tu.NewEnvWith(t, func(inner store.Store) store.Store {
		return &viewHookStore{
			Store: inner,
			beforeView: func() {
				if armed && clk != nil {
					// Expire the break-glass session between audit commit and read snapshot.
					armed = false
					clk.Advance(2 * time.Hour)
				}
			},
		}
	})
	clk = e.Clock
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "sa217", nil)
	bg := tu.Must(e.Svc.OpenBreakGlass(e.Ctx, sys, service.OpenBreakGlassInput{
		Network: net.Slug, Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "snapshot test", TTL: time.Hour,
	}))
	op := domain.OperatorActor("req-exp-snap", "Olga Operator")
	sink := &service.MemSink{}
	armed = true
	_, err := e.Svc.OperatorExport(e.Ctx, op, service.OperatorExportInput{
		Network: net.Slug, Scope: service.ExportLedger, Format: service.FormatJSON, Reason: "snapshot check", BreakGlassSessionID: bg.ID,
	}, sink)
	wantCode(t, err, domain.ErrForbidden)
	if len(sink.Names()) != 0 {
		t.Fatalf("expired session wrote files to sink: %v", sink.Names())
	}
}
