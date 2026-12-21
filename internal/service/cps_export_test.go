package service_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type exportFacts struct {
	Actor               string
	Read, Admin, Erased bool
	Visible             bool `json:"network_visible"`
	MissingMFA          bool `json:"mfa_missing"`
	Conflict            bool `json:"report_conflict"`
}

type exportVector struct {
	ID    string
	Input struct {
		Operation string
		Scope     service.ExportScope
		Format    service.ExportFormat
		Facts     exportFacts
		Snapshot  *exportFacts
		Limit     int `json:"hour_limit"`
		Prior     int `json:"prior_exports"`
	}
	Expected struct {
		Result, Projection string
		Audited            bool
	}
}

// CPS-014: apply the same vectors to creation and retained-download authority.
// Snapshot changes use a second committed service command after admission.
func TestCPSExportGuards(t *testing.T) {
	var suite struct {
		Protocol string
		Vectors  []exportVector
	}
	raw, err := os.ReadFile("../../docs/protocols/export-vectors.json")
	noErr(t, err)
	noErr(t, json.Unmarshal(raw, &suite))
	if suite.Protocol != "CPS-014" || len(suite.Vectors) != 43 {
		t.Fatalf("unexpected suite %q with %d vectors", suite.Protocol, len(suite.Vectors))
	}
	for _, v := range suite.Vectors {
		t.Run(v.ID, func(t *testing.T) { runExportVector(t, v) })
	}
}

func runExportVector(t *testing.T, v exportVector) {
	w, boundary := exportBoundaryWorld(t)
	in, f := v.Input, v.Input.Facts
	net := w.net.ID
	actor := w.a
	if f.Admin {
		noErr(t, w.Svc.AssignRole(w.Ctx, w.admin, net, w.aM.ID, domain.RoleAdmin))
	}
	// Exercise real projections with both visible and out-of-scope records.
	var own []string
	switch v.Expected.Projection {
	case "mine":
		own = []string{
			w.Trade(net, w.a, w.b, w.aM, w.bM, 10).ID,
			w.Trade(net, w.b, w.a, w.bM, w.aM, 10).ID,
		}
		w.Trade(net, w.admin, w.b, w.adminM, w.bM, 1)
	case "exclude-viewer-signals", "operator-full":
		tu.Must(w.setPolicy(lowSignalThresholds, iptr(0), "fixture"))
		for range 4 {
			w.proposeSmall(t, w.a, w.bM)
			w.proposeSmall(t, w.b, w.aM)
		}
		if len(signalRows(t, w.Env, net)) != 2 {
			t.Fatal("expected two signal subjects")
		}
	}
	switch f.Actor {
	case "active":
	case "pending":
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.JoinMode = domain.JoinApproval }, iptr(0), "fixture"))
		actor = w.Person("applicant@example.org")
		tu.Must(w.Svc.JoinNetwork(w.Ctx, actor, net, "Applicant"))
	case "suspended":
		noErr(t, w.Svc.SuspendMember(w.Ctx, w.admin, net, w.aM.ID, "suspended"))
	case "departed":
		w.Network(w.a, "other", nil)
		w.depart(w.a, w.aM)
	case "anonymous":
		actor.PersonID = ""
	case "nonmember":
		actor = w.Person("other@example.org")
	case "system":
		actor = domain.SystemActor("export")
	default:
		t.Fatalf("unknown actor %s", f.Actor)
	}
	if !f.Read {
		actor.Scopes = nil
	}
	if !f.Visible {
		actor.NetworkScope = "other"
	}
	erase := func() { tu.Must(w.Svc.EraseMyData(w.Ctx, w.a, net, "", "correct horse battery")) }
	report := func() { tu.Must(w.report(w.b, service.ReportMember, w.aM.ID, "other", "private")) }
	if f.Erased {
		erase()
	}
	if f.Conflict {
		report()
	}
	if in.Limit == 0 {
		in.Limit = -1
	}
	svc := tu.Must(service.New(boundary, service.Config{Clock: w.Clock, ExportsPerHour: in.Limit, RequireMFAForAdmins: f.MissingMFA}))
	for range in.Prior {
		scope := service.ExportMine
		if actor.System {
			scope = service.ExportLedger
		}
		tu.Must(svc.Export(w.Ctx, actor, net, scope, service.FormatJSON, &service.MemSink{}))
	}
	if next := in.Snapshot; next != nil {
		mutate := func() {
			switch {
			case f.Admin && !next.Admin:
				noErr(t, w.Svc.RevokeRole(w.Ctx, w.admin, net, w.aM.ID, domain.RoleAdmin))
			case next.Erased:
				erase()
			case next.Conflict:
				report()
			case next.Actor == "suspended":
				noErr(t, w.Svc.SuspendMember(w.Ctx, w.admin, net, w.aM.ID, "snapshot"))
			default:
				t.Fatal("unsupported snapshot mutation")
			}
		}
		boundary.beforeView.Store(&mutate)
	}
	audits := func() int {
		return w.count(t, "SELECT count(*) FROM audit_events WHERE network_id=? AND action=?", net, domain.ActExport)
	}
	before := audits()
	sink := &service.MemSink{}
	var man *service.Manifest
	var err error
	switch in.Operation {
	case "create":
		man, err = svc.Export(w.Ctx, actor, net, in.Scope, in.Format, sink)
	case "download":
		err = svc.AuthorizeExportDownload(w.Ctx, actor, net, in.Scope)
	default:
		t.Fatalf("unexpected operation %s", in.Operation)
	}
	got := "allowed"
	if err != nil {
		got = string(domain.CodeOf(err))
	}
	if got != v.Expected.Result {
		t.Fatalf("got %s (%v), want %s", got, err, v.Expected.Result)
	}
	want := 0
	if v.Expected.Audited {
		want = 1
	}
	if delta := audits() - before; delta != want || boundary.beforeView.Load() != nil {
		t.Fatalf("export audit delta %d, want %d and all snapshot changes applied", delta, want)
	}
	if v.Expected.Projection == "none" {
		if man != nil || len(sink.Files) != 0 {
			t.Fatal("unexpected export data")
		}
		return
	}
	if man == nil || man.Scope != in.Scope || man.Format != in.Format || man.NetworkID != net {
		t.Fatal("incorrect export manifest")
	}
	tables := exportedTables(t, sink, man)
	switch v.Expected.Projection {
	case "mine":
		if len(tables) != 2 || len(tables["transactions"]) != 2 || len(tables["entries"]) != 2 {
			t.Fatal("personal projection includes unrelated records or omits history")
		}
		for i, id := range own {
			if tables["transactions"][i]["id"] != id || tables["entries"][i]["tx_id"] != id {
				t.Fatal("personal export must cover only the caller's trades and entries")
			}
		}
	case "network":
		names := map[service.ExportScope][]string{
			service.ExportLedger:  {"accounts", "entries", "transactions", "transaction_status_events"},
			service.ExportMembers: {"members", "role_assignments"},
			service.ExportAudit:   {"audit_events"},
		}[in.Scope]
		if len(names) == 0 || len(tables) != len(names) {
			t.Fatal("wrong network projection")
		}
		for _, name := range names {
			if _, ok := tables[name]; !ok {
				t.Fatalf("missing table %s", name)
			}
		}
	case "exclude-viewer-signals", "operator-full":
		var subjects []string
		for _, row := range tables["activity_signals"] {
			subjects = append(subjects, row["member_id"])
		}
		expected := []string{w.bM.ID}
		if v.Expected.Projection == "operator-full" {
			expected = append(expected, w.aM.ID)
		}
		slices.Sort(subjects)
		slices.Sort(expected)
		if !slices.Equal(subjects, expected) {
			t.Fatal("incorrect activity signal visibility")
		}
	default:
		t.Fatal("unknown projection")
	}
}
