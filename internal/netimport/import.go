package netimport

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/repository"
)

// minTargetSchemaVersion is the earliest database schema version containing
// every table and column populated by a full export import (0027 added
// activity_signals).
const minTargetSchemaVersion = 27

// importedPasswordMarker is stored as persons.password_hash for imported
// placeholder identities. It is never a valid Argon2id PHC string and is
// always rejected by password verification; operators must reset or re-onboard
// credentials explicitly (SEC-017, GOV-022).
const importedPasswordMarker = "!imported-credential-not-exported" //nolint:gosec // G101: unusable hash marker, never a real credential

// Closure schedule audit actions mirrored from internal/service without
// introducing a dependency on internal/service.
const (
	actClosureScheduled = "network.closure_scheduled"
	actClosureCancelled = "network.closure_cancelled"
)

// ImportArchive verifies the full JSON export package at archivePath and
// atomically imports it into an empty target network inside db.
func ImportArchive(ctx context.Context, db *sql.DB, archivePath string, opts ImportOptions) (*ImportResult, error) {
	v, err := VerifyArchive(archivePath, opts.Verify)
	if err != nil {
		return nil, err
	}
	return ImportVerified(ctx, db, v, opts)
}

// ImportVerified atomically imports a previously verified full export into an
// empty target network inside db using a single BEGIN IMMEDIATE transaction.
//
// Preconditions enforced before any write:
//   - target schema is migrated to at least v27;
//   - neither the network ID, the target slug, nor any network-scoped row or
//     primary-key entity ID already exists in db (GOV-022 empty-target rule).
//
// Post-insert verification:
//   - integrity.CheckLedger runs inside the same transaction BEFORE COMMIT;
//   - if Operator is set, a platform-scope network.imported audit event is
//     appended and verified with integrity.CheckAudit BEFORE COMMIT;
//   - any error or finding rolls back the entire transaction so db stays
//     unchanged.
func ImportVerified(ctx context.Context, db *sql.DB, v *VerifiedArchive, opts ImportOptions) (*ImportResult, error) {
	if db == nil {
		return nil, fail(ErrSchemaVersion, "nil_db", "target database handle is required")
	}
	if v == nil {
		return nil, fail(ErrInvalidManifest, "nil_archive", "verified archive is required")
	}
	if v.Manifest.SchemaVersion != ExportSchemaVersion || v.Manifest.Scope != "full" || v.Manifest.Format != "json" {
		return nil, fail(ErrInvalidManifest, "unverified_archive", "archive must be a verified schema-v1 full json export")
	}
	netID := v.Manifest.NetworkID
	if !validIdentifier(netID) {
		return nil, fail(ErrInvalidManifest, "invalid_network_id", "archive network_id is invalid")
	}
	slug := strings.TrimSpace(opts.NetworkSlug)
	if slug == "" {
		slug = v.DerivedSlug
	}
	if !slugRE.MatchString(slug) {
		return nil, fail(ErrInvalidManifest, "invalid_slug",
			"network slug %q must be 3 to 40 lowercase letters, digits or hyphens", slug)
	}
	name := strings.TrimSpace(opts.NetworkName)
	if name == "" {
		name = slug
	}
	if len(name) > 100 {
		return nil, fail(ErrInvalidManifest, "invalid_name", "network name must be 1 to 100 characters")
	}
	status := v.DerivedStatus
	if status == "" {
		status = string(domain.NetworkActive)
	}
	switch domain.NetworkStatus(status) {
	case domain.NetworkSetup, domain.NetworkActive, domain.NetworkClosed:
	default:
		return nil, fail(ErrInvalidManifest, "invalid_status", "derived network status %q is invalid", status)
	}

	if err := CheckImportLifecycle(v); err != nil {
		return nil, err
	}

	parsedPolicies, err := decodePolicyIndex(v.Policies)
	if err != nil {
		return nil, err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("netimport: acquire db connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	// Ensure foreign keys and recursive triggers are active on this connection
	// before starting the transaction (SQLite ignores PRAGMA foreign_keys
	// changes made inside a transaction).
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		return nil, fmt.Errorf("netimport: enable foreign_keys: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA recursive_triggers = ON`); err != nil {
		return nil, fmt.Errorf("netimport: enable recursive_triggers: %w", err)
	}

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, fmt.Errorf("netimport: begin immediate: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		rollbackOrDiscard(conn)
		if r := recover(); r != nil {
			panic(r)
		}
	}()

	if err := checkTargetSchema(ctx, conn); err != nil {
		return nil, err
	}
	if err := checkEmptyTarget(ctx, conn, v, netID, slug); err != nil {
		return nil, err
	}

	if err := insertNetworkData(ctx, conn, v, parsedPolicies, netID, name, slug, status); err != nil {
		return nil, err
	}

	op := strings.TrimSpace(opts.Operator)
	if op != "" {
		if err := appendPlatformImportAudit(ctx, conn, v, netID, slug, op, opts); err != nil {
			return nil, err
		}
	}

	// Post-insert verification BEFORE COMMIT (GOV-022): run canonical
	// integrity.CheckLedger inside the uncommitted transaction. Any finding
	// aborts and triggers full ROLLBACK.
	reader := &connLedgerReader{ctx: ctx, conn: conn}
	rep, err := integrity.CheckLedger(reader, netID, integrity.Options{})
	if err != nil {
		return nil, fail(ErrPostVerifyFailed, "verify_query_failed", "post-import ledger check error: %v", err)
	}
	if len(rep.Findings) > 0 {
		return nil, failDetails(ErrPostVerifyFailed, "ledger_findings",
			fmt.Sprintf("post-import ledger verification reported %d finding(s)", len(rep.Findings)), rep.Findings)
	}
	if rep.LedgerSeq != v.Manifest.LedgerSeq {
		return nil, fail(ErrPostVerifyFailed, "ledger_seq_mismatch",
			"post-import ledger_seq %d != manifest %d", rep.LedgerSeq, v.Manifest.LedgerSeq)
	}
	if rep.AuditEvents != int64(len(v.AuditEvents)) {
		return nil, fail(ErrPostVerifyFailed, "audit_count_mismatch",
			"post-import audit count %d != exported %d", rep.AuditEvents, len(v.AuditEvents))
	}
	if op != "" {
		prep, err := integrity.CheckAudit(reader, "", integrity.Options{})
		if err != nil {
			return nil, fail(ErrPostVerifyFailed, "platform_audit_check_failed", "post-import platform audit check error: %v", err)
		}
		if len(prep.Findings) > 0 {
			return nil, failDetails(ErrPostVerifyFailed, "platform_audit_findings",
				fmt.Sprintf("post-import platform audit verification reported %d finding(s)", len(prep.Findings)), prep.Findings)
		}
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return nil, fmt.Errorf("netimport: commit: %w", err)
	}
	committed = true

	return &ImportResult{
		NetworkID:     netID,
		NetworkName:   name,
		NetworkSlug:   slug,
		NetworkStatus: status,
		LedgerSeq:     v.Manifest.LedgerSeq,
		Operator:      op,
		Summary:       v.Summary,
	}, nil
}

// CheckImportLifecycle reports whether this importer can preserve the lifecycle
// restrictions of an already verified archive, without consulting a target DB.
// The verified audit events are in chain sequence order, not wall-clock order.
func CheckImportLifecycle(v *VerifiedArchive) error {
	if v == nil {
		return fail(ErrInvalidManifest, "nil_archive", "verified archive is required")
	}
	var adminSuspended, platformSuspended, closureScheduled bool
	for _, ev := range v.AuditEvents {
		switch ev.Action {
		case domain.ActNetworkSuspended:
			adminSuspended = true
		case domain.ActNetworkResumed:
			adminSuspended = false
		case domain.ActNetworkPlatformSuspended:
			platformSuspended = true
		case domain.ActNetworkPlatformResumed:
			platformSuspended = false
		case actClosureScheduled:
			closureScheduled = true
		case actClosureCancelled:
			closureScheduled = false
		case domain.ActNetworkClosed:
			closureScheduled = false
			// A legitimately closed network imports as closed: trading remains
			// disabled and earlier suspension events are historical restrictions.
			if v.DerivedStatus == string(domain.NetworkClosed) {
				adminSuspended, platformSuspended = false, false
			}
		default:
			continue
		}
		if ev.TargetType != "network" || ev.TargetID != v.Manifest.NetworkID {
			return fail(ErrUnsupportedNetworkState, "unexpected_lifecycle_target",
				"archive lifecycle event has an unexpected network target; import refused")
		}
	}
	if adminSuspended || platformSuspended || closureScheduled {
		return fail(ErrUnsupportedNetworkState, "active_lifecycle_restriction",
			"archive contains an active suspension or scheduled closure that this importer cannot preserve; import refused before any target write")
	}
	return nil
}

func rollbackOrDiscard(conn *sql.Conn) {
	if _, err := conn.ExecContext(context.Background(), `ROLLBACK`); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	}
}

func checkTargetSchema(ctx context.Context, conn *sql.Conn) error {
	var applied int
	err := conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&applied)
	if err != nil {
		return fail(ErrSchemaVersion, "unmigrated_target", "target database is not migrated: %v", err)
	}
	if applied < minTargetSchemaVersion {
		return fail(ErrSchemaVersion, "schema_too_old",
			"target database schema v%d is older than minimum v%d; run `circula migrate` first", applied, minTargetSchemaVersion)
	}
	return nil
}

// sqlIdentRE validates SQLite table identifiers discovered from sqlite_master
// before quoting them in empty-target queries (prevents SQL injection / G202).
var sqlIdentRE = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// discoverNetworkScopedTables queries sqlite_master and pragma_table_info
// inside the active transaction to discover every user table carrying a
// network_id column (GOV-022 complete empty-target rule).
func discoverNetworkScopedTables(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT m.name
		FROM sqlite_master AS m
		WHERE m.type = 'table'
		  AND m.name NOT LIKE 'sqlite_%'
		  AND EXISTS (
		      SELECT 1 FROM pragma_table_info(m.name) AS p WHERE p.name = 'network_id'
		  )
		ORDER BY m.name`)
	if err != nil {
		return nil, fmt.Errorf("netimport: discover network-scoped tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("netimport: scan table name: %w", err)
		}
		if !sqlIdentRE.MatchString(name) {
			return nil, fail(ErrSchemaVersion, "invalid_table_name",
				"target database contains unsupported table identifier %q", name)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("netimport: iterate network-scoped tables: %w", err)
	}
	if len(tables) == 0 {
		return nil, fail(ErrSchemaVersion, "no_network_tables",
			"target database schema has no network_id tables")
	}
	return tables, nil
}

func checkEmptyTarget(ctx context.Context, conn *sql.Conn, v *VerifiedArchive, netID, slug string) error {
	var exists int
	if err := conn.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM networks WHERE id = ? OR slug = ?)`, netID, slug).Scan(&exists); err != nil {
		return fmt.Errorf("netimport: check existing networks: %w", err)
	}
	if exists != 0 {
		return fail(ErrTargetNotEmpty, "network_exists",
			"target database already contains network id %q or slug %q", netID, slug)
	}

	tables, err := discoverNetworkScopedTables(ctx, conn)
	if err != nil {
		return err
	}
	for _, tbl := range tables {
		var count int64
		q := `SELECT COUNT(*) FROM "` + tbl + `" WHERE network_id = ?` //nolint:gosec // G202: tbl is validated against sqlIdentRE (^[a-z_][a-z0-9_]*$)
		if err := conn.QueryRowContext(ctx, q, netID).Scan(&count); err != nil {
			return fmt.Errorf("netimport: check %s: %w", tbl, err)
		}
		if count != 0 {
			return fail(ErrTargetNotEmpty, "existing_network_rows",
				"target database already has %d row(s) in %s for network %q", count, tbl, netID)
		}
	}

	// Verify none of the archive's globally unique primary keys or placeholder
	// person rows already exist in the target database.
	for _, m := range v.Members {
		pid := placeholderPersonID(netID, m.ID)
		login := placeholderPersonLogin(m.ID)
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM persons WHERE id = ? OR login = ?)`,
			"persons", m.ID, pid, login); err != nil {
			return err
		}
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM members WHERE id = ?)`, "members", m.ID, m.ID); err != nil {
			return err
		}
	}
	for _, r := range v.Roles {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM role_assignments WHERE id = ?)`, "role_assignments", r.ID, r.ID); err != nil {
			return err
		}
	}
	for _, a := range v.Accounts {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM accounts WHERE id = ?)`, "accounts", a.ID, a.ID); err != nil {
			return err
		}
	}
	for _, l := range v.Listings {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM listings WHERE id = ?)`, "listings", l.ID, l.ID); err != nil {
			return err
		}
	}
	for _, t := range v.Transactions {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM transactions WHERE id = ?)`, "transactions", t.ID, t.ID); err != nil {
			return err
		}
	}
	for _, se := range v.StatusEvents {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM transaction_status_events WHERE id = ?)`, "transaction_status_events", se.ID, se.ID); err != nil {
			return err
		}
	}
	for _, e := range v.Entries {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM entries WHERE id = ?)`, "entries", e.ID, e.ID); err != nil {
			return err
		}
	}
	for _, d := range v.Disputes {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM disputes WHERE id = ?)`, "disputes", d.ID, d.ID); err != nil {
			return err
		}
	}
	for _, ev := range v.AuditEvents {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM audit_events WHERE id = ?)`, "audit_events", ev.ID, ev.ID); err != nil {
			return err
		}
	}
	for _, s := range v.Signals {
		if err := checkNoRow(ctx, conn, `SELECT EXISTS(SELECT 1 FROM activity_signals WHERE id = ?)`, "activity_signals", s.ID, s.ID); err != nil {
			return err
		}
	}
	return nil
}

func checkNoRow(ctx context.Context, conn *sql.Conn, query, table, id string, args ...any) error {
	var found int
	if err := conn.QueryRowContext(ctx, query, args...).Scan(&found); err != nil {
		return fmt.Errorf("netimport: check collision in %s: %w", table, err)
	}
	if found != 0 {
		return fail(ErrTargetNotEmpty, "id_collision", "target database already contains %s record %q", table, id)
	}
	return nil
}

func placeholderPersonID(netID, memberID string) string {
	return "imported:" + netID + ":" + memberID
}

func placeholderPersonLogin(memberID string) string {
	return "imported+" + memberID + "@imported.invalid"
}

type parsedPolicy struct {
	version     int
	effectiveAt int64
	policy      domain.Policy
}

func decodePolicyIndex(policies []PolicyRecord) ([]parsedPolicy, error) {
	if len(policies) == 0 {
		return nil, fail(ErrReconciliation, "missing_policies", "archive contains no network_policies")
	}
	out := make([]parsedPolicy, 0, len(policies))
	for _, p := range policies {
		pol := domain.DefaultPolicy()
		if err := json.Unmarshal([]byte(p.PolicyJSON), &pol); err != nil {
			return nil, fail(ErrReconciliation, "invalid_policy_json", "policy v%d json: %v", p.Version, err)
		}
		out = append(out, parsedPolicy{version: p.Version, effectiveAt: p.EffectiveAt, policy: pol})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// policyInForceAt mirrors repository.NetworkRepo.PolicyInForceAt: highest
// version whose effective_at <= atMS.
func policyInForceAt(policies []parsedPolicy, atMS int64) (parsedPolicy, bool) {
	for i := len(policies) - 1; i >= 0; i-- {
		if policies[i].effectiveAt <= atMS {
			return policies[i], true
		}
	}
	return parsedPolicy{}, false
}

type limitAuditEvent struct {
	seq                int64
	occurredAt         int64
	beforeLimit        int64
	hasBefore          bool
	afterLimit         int64
	hasAfter           bool
	isOverride         bool
	hasOverrideFlag    bool
	hasExpires         bool
	limitOverrideUntil *int64
}

func decodeAuditSummaryMap(raw string) (map[string]any, bool) {
	if raw == "" {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func parseLimitAuditHistory(events []AuditRecord) map[string][]limitAuditEvent {
	out := map[string][]limitAuditEvent{}
	for _, ev := range events {
		if ev.Action != domain.ActLimitChanged || ev.TargetType != "account" || ev.TargetID == "" {
			continue
		}
		item := limitAuditEvent{
			seq:        ev.Seq,
			occurredAt: ev.OccurredAt,
		}
		if bm, ok := decodeAuditSummaryMap(ev.SummaryBefore); ok {
			if v, ok := jsonInt64(bm["effective_limit"]); ok {
				item.beforeLimit, item.hasBefore = v, true
			}
		}
		if am, ok := decodeAuditSummaryMap(ev.SummaryAfter); ok {
			if v, ok := jsonInt64(am["effective_limit"]); ok {
				item.afterLimit, item.hasAfter = v, true
			}
			if ov, ok := am["override"].(bool); ok {
				item.isOverride, item.hasOverrideFlag = ov, true
			}
			if exp, ok := am["expires"].(bool); ok {
				item.hasExpires = exp
			}
			if until, ok := jsonInt64(am["limit_override_until"]); ok {
				item.limitOverrideUntil = &until
			} else if until, ok := jsonInt64(am["expires_at"]); ok {
				item.limitOverrideUntil = &until
			}
		}
		out[ev.TargetID] = append(out[ev.TargetID], item)
	}
	for accID := range out {
		evs := out[accID]
		sort.Slice(evs, func(i, j int) bool {
			if evs[i].occurredAt != evs[j].occurredAt {
				return evs[i].occurredAt < evs[j].occurredAt
			}
			return evs[i].seq < evs[j].seq
		})
		out[accID] = evs
	}
	return out
}

func jsonInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		if math.Trunc(x) == x && x >= math.MinInt64 && x <= math.MaxInt64 {
			return int64(x), true
		}
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
	}
	return 0, false
}

func insertNetworkData(
	ctx context.Context,
	conn *sql.Conn,
	v *VerifiedArchive,
	policies []parsedPolicy,
	netID, name, slug, status string,
) error {
	// 1. Network shell.
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES (?,?,?,?,?,?)`,
		netID, name, slug, status, v.Manifest.LedgerSeq, v.DerivedAt); err != nil {
		return fmt.Errorf("netimport: insert network: %w", err)
	}

	// 2. Policies (in ascending version order).
	for _, p := range v.Policies {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO network_policies(network_id,version,policy_json,changed_by,reason,effective_at) VALUES (?,?,?,?,?,?)`,
			netID, p.Version, p.PolicyJSON, p.ChangedBy, p.Reason, p.EffectiveAt); err != nil {
			return fmt.Errorf("netimport: insert policy v%d: %w", p.Version, err)
		}
	}

	// 3. Placeholder restoration-ready persons and members (never inventing
	// usable credentials — SEC-017, GOV-022).
	for _, m := range v.Members {
		pid := placeholderPersonID(netID, m.ID)
		login := placeholderPersonLogin(m.ID)
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO persons(id,login,password_hash,created_at) VALUES (?,?,?,?)`,
			pid, login, importedPasswordMarker, m.JoinedAt); err != nil {
			return fmt.Errorf("netimport: insert placeholder person for member %s: %w", m.ID, err)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,default_flag,joined_at,departed_at)
			 VALUES (?,?,?,?,?,?,?,?,?)`,
			m.ID, netID, pid, m.DisplayName, m.Status, m.JoinMethod, boolToInt(m.DefaultFlag), m.JoinedAt, nullableInt64(m.DepartedAt)); err != nil {
			return fmt.Errorf("netimport: insert member %s: %w", m.ID, err)
		}
	}

	// 4. Role assignments.
	for _, r := range v.Roles {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO role_assignments(id,network_id,member_id,role,granted_at,granted_by,revoked_at)
			 VALUES (?,?,?,?,?,?,?)`,
			r.ID, netID, r.MemberID, r.Role, r.GrantedAt, r.GrantedBy, nullableInt64(r.RevokedAt)); err != nil {
			return fmt.Errorf("netimport: insert role %s: %w", r.ID, err)
		}
	}

	// 5. Accounts (cached balances verified before and after commit).
	accountIndex := make(map[string]AccountRecord, len(v.Accounts))
	for _, a := range v.Accounts {
		accountIndex[a.ID] = a
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO accounts(id,network_id,member_id,is_system,balance,limit_override,limit_override_until)
			 VALUES (?,?,?,?,?,?,?)`,
			a.ID, netID, nullableString(a.MemberID), boolToInt(a.IsSystem), a.Balance,
			nullableInt64(a.LimitOverride), nullableInt64(a.LimitOverrideUntil)); err != nil {
			return fmt.Errorf("netimport: insert account %s: %w", a.ID, err)
		}
	}

	// 6. Listings.
	for _, l := range v.Listings {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO listings(id,network_id,member_id,type,title,description,price,status,created_at,updated_at)
			 VALUES (?,?,?,?,?,?,?,?,?,?)`,
			l.ID, netID, l.MemberID, l.Type, l.Title, l.Description, nullableInt64(l.Price), l.Status, l.CreatedAt, l.UpdatedAt); err != nil {
			return fmt.Errorf("netimport: insert listing %s: %w", l.ID, err)
		}
	}

	// 7. Transactions, entries, and posting credit-limit witnesses (trigger-safe).
	if err := insertTransactionsAndEntries(ctx, conn, v, policies, accountIndex, netID); err != nil {
		return err
	}

	// 8. Transaction status events (ordered chronologically so the
	// status_event_record_order trigger preserves display ordering).
	statusEvents := append([]StatusEventRecord(nil), v.StatusEvents...)
	sort.Slice(statusEvents, func(i, j int) bool {
		if statusEvents[i].OccurredAt != statusEvents[j].OccurredAt {
			return statusEvents[i].OccurredAt < statusEvents[j].OccurredAt
		}
		return statusEvents[i].ID < statusEvents[j].ID
	})
	for _, se := range statusEvents {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO transaction_status_events(id,network_id,tx_id,from_status,to_status,actor_id,request_id,occurred_at)
			 VALUES (?,?,?,?,?,?,?,?)`,
			se.ID, netID, se.TxID, se.FromStatus, se.ToStatus, se.ActorID, se.RequestID, se.OccurredAt); err != nil {
			return fmt.Errorf("netimport: insert status event %s: %w", se.ID, err)
		}
	}

	// 9. Disputes (bound to the policy version in force at opening per 0019).
	for _, d := range v.Disputes {
		pol, ok := policyInForceAt(policies, d.OpenedAt)
		if !ok {
			return fail(ErrReconciliation, "dispute_policy_missing",
				"dispute %s opened_at %d precedes every exported policy version", d.ID, d.OpenedAt)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO disputes(id,network_id,tx_id,opened_by,category,statement,status,outcome,
			 reversal_amount,reviewer_id,rationale,opened_at,decided_at,policy_version)
			 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			d.ID, netID, d.TxID, d.OpenedBy, d.Category, d.Statement, d.Status, nullableString(d.Outcome),
			d.ReversalAmount, nullableString(d.ReviewerID), d.Rationale, d.OpenedAt, nullableInt64(d.DecidedAt), pol.version); err != nil {
			return fmt.Errorf("netimport: insert dispute %s: %w", d.ID, err)
		}
	}

	// 10. Audit events, audit_subjects, and audit_heads (LED-6, SA-09).
	for _, ev := range v.AuditEvents {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,
			 target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash)
			 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			ev.ID, netID, ev.Seq, ev.OccurredAt, ev.ActorType, ev.ActorID, ev.Action, ev.TargetType,
			ev.TargetID, ev.RequestID, ev.IdemRef, ev.SummaryBefore, ev.SummaryAfter, ev.Reason,
			ev.PrevHash, ev.Hash); err != nil {
			return fmt.Errorf("netimport: insert audit event %d (%s): %w", ev.Seq, ev.ID, err)
		}
		for _, subj := range ev.SubjectIDs {
			if _, err := conn.ExecContext(ctx,
				`INSERT INTO audit_subjects(audit_id,network_id,member_id) VALUES (?,?,?)`,
				ev.ID, netID, subj); err != nil {
				return fmt.Errorf("netimport: insert audit subject %s/%s: %w", ev.ID, subj, err)
			}
		}
	}
	if len(v.AuditEvents) > 0 {
		last := v.AuditEvents[len(v.AuditEvents)-1]
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO audit_heads(network_id,seq,hash) VALUES (?,?,?)`,
			netID, last.Seq, last.Hash); err != nil {
			return fmt.Errorf("netimport: insert audit head: %w", err)
		}
	}

	// 11. Activity signals (migration 0027 requires insert open, then update
	// to resolved when resolved_at is present).
	for _, s := range v.Signals {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO activity_signals(id,network_id,kind,member_id,other_member_id,period_start,window_ms,
			 observed,threshold,raised_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			s.ID, netID, s.Kind, s.MemberID, nullableString(s.OtherMemberID), s.PeriodStart, s.WindowMS,
			s.Observed, s.Threshold, s.RaisedAt); err != nil {
			return fmt.Errorf("netimport: insert activity signal %s: %w", s.ID, err)
		}
		if s.ResolvedAt != nil {
			if _, err := conn.ExecContext(ctx,
				`UPDATE activity_signals SET resolved_at = ?, resolved_by = ?, outcome = ?, resolution_reason = ?
				 WHERE network_id = ? AND id = ?`,
				*s.ResolvedAt, s.ResolvedBy, s.Outcome, s.ResolutionReason, netID, s.ID); err != nil {
				return fmt.Errorf("netimport: resolve activity signal %s: %w", s.ID, err)
			}
		}
	}

	return nil
}

func insertTransactionsAndEntries(
	ctx context.Context,
	conn *sql.Conn,
	v *VerifiedArchive,
	policies []parsedPolicy,
	accounts map[string]AccountRecord,
	netID string,
) error {
	// Precompute exact running prior balance for every entry in the canonical
	// (account_id, ledger_seq, id) order evaluated by integrity.CheckLedger.
	balanceBeforeByEntry, err := computeEntryPriorBalances(v.Entries)
	if err != nil {
		return err
	}
	limitHistory := parseLimitAuditHistory(v.AuditEvents)

	entriesByTx := make(map[string][]EntryRecord, len(v.Transactions))
	for _, e := range v.Entries {
		entriesByTx[e.TxID] = append(entriesByTx[e.TxID], e)
	}
	for txID := range entriesByTx {
		es := entriesByTx[txID]
		sort.Slice(es, func(i, j int) bool { return es[i].ID < es[j].ID })
		entriesByTx[txID] = es
	}

	var posted, unposted []TransactionRecord
	for _, t := range v.Transactions {
		if isPostedStatus(t.Status) {
			posted = append(posted, t)
		} else {
			unposted = append(unposted, t)
		}
	}

	// Phase A: posted transactions sorted by ledger_seq ASC, id ASC so every
	// original_tx_id (reversal) and related_tx_id (adjustment) is already
	// inserted and completed before any transaction referencing it.
	sort.Slice(posted, func(i, j int) bool {
		if posted[i].LedgerSeq != posted[j].LedgerSeq {
			return posted[i].LedgerSeq < posted[j].LedgerSeq
		}
		return posted[i].ID < posted[j].ID
	})

	for _, t := range posted {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,
			 listing_id,note,reason,original_tx_id,created_by,reversed_total,proposed_at,expires_at,related_tx_id)
			 VALUES (?,?,?,'proposed',?,?,?,?,?,?,?,?,0,?,?,?)`,
			t.ID, netID, t.Kind, t.PayerAccountID, t.PayeeAccountID, t.Amount,
			nullableString(t.ListingID), t.Note, t.Reason, nullableString(t.OriginalTxID),
			nullableString(t.CreatedBy), t.ProposedAt, nullableInt64(t.ExpiresAt), nullableString(t.RelatedTxID)); err != nil {
			return fmt.Errorf("netimport: insert transaction %s: %w", t.ID, err)
		}

		for _, e := range entriesByTx[t.ID] {
			if _, err := conn.ExecContext(ctx,
				`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at)
				 VALUES (?,?,?,?,?,?,?)`,
				e.ID, netID, e.TxID, e.AccountID, e.Amount, e.LedgerSeq, e.PostedAt); err != nil {
				return fmt.Errorf("netimport: insert entry %s: %w", e.ID, err)
			}
			if e.Amount < 0 {
				balBefore := balanceBeforeByEntry[e.ID]
				w, err := buildCreditWitness(e, accounts[e.AccountID], balBefore, policies, limitHistory[e.AccountID])
				if err != nil {
					return err
				}
				if _, err := conn.ExecContext(ctx,
					`INSERT INTO posting_credit_checks(entry_id,network_id,legacy_unverified,checked_at,
					 policy_version,balance_before,is_system,limit_override,limit_override_until,effective_limit)
					 VALUES (?,?,0,?,?,?,?,?,?,?)`,
					w.entryID, netID, w.checkedAt, w.policyVersion, w.balanceBefore,
					boolToInt(w.isSystem), nullableInt64(w.limitOverride), nullableInt64(w.limitOverrideUntil), w.effectiveLimit); err != nil {
					return fmt.Errorf("netimport: insert credit witness for entry %s: %w", e.ID, err)
				}
			}
		}

		var disputeDeadline any
		var disputePolicyVersion any
		if t.Kind == string(domain.KindTrade) {
			pol, ok := policyInForceAt(policies, *t.CompletedAt)
			if !ok {
				return fail(ErrReconciliation, "trade_policy_missing",
					"completed trade %s completed_at %d precedes every exported policy version", t.ID, *t.CompletedAt)
			}
			windowMS := int64(pol.policy.DisputeWindowDays) * 86400000
			dl, ok := domain.AddChecked(*t.CompletedAt, windowMS)
			if !ok {
				return fail(ErrReconciliation, "dispute_deadline_overflow",
					"completed trade %s dispute deadline overflows int64", t.ID)
			}
			disputeDeadline = dl
			disputePolicyVersion = pol.version
		}

		// Transition proposed -> completed (satisfying tx_complete_needs_entries
		// and tx_trade_completion_needs_deadline).
		if _, err := conn.ExecContext(ctx,
			`UPDATE transactions SET status = 'completed', accepted_by = ?, reversed_total = ?,
			 completed_at = ?, ledger_seq = ?, dispute_deadline_at = ?, dispute_policy_version = ?
			 WHERE network_id = ? AND id = ?`,
			nullableString(t.AcceptedBy), t.ReversedTotal, *t.CompletedAt, t.LedgerSeq,
			disputeDeadline, disputePolicyVersion, netID, t.ID); err != nil {
			return fmt.Errorf("netimport: complete transaction %s: %w", t.ID, err)
		}

		// If the final status is disputed or reversed, perform the second legal
		// state-machine step (completed -> disputed | reversed).
		if t.Status == string(domain.TxDisputed) || t.Status == string(domain.TxReversed) {
			if _, err := conn.ExecContext(ctx,
				`UPDATE transactions SET status = ? WHERE network_id = ? AND id = ?`,
				t.Status, netID, t.ID); err != nil {
				return fmt.Errorf("netimport: transition transaction %s to %s: %w", t.ID, t.Status, err)
			}
		}
	}

	// Phase B: non-posted transactions (proposed, declined, cancelled, expired).
	// Insert non-reversals before reversals just in case an unposted reversal
	// references an unposted original.
	sort.Slice(unposted, func(i, j int) bool {
		ri := unposted[i].Kind == string(domain.KindReversal)
		rj := unposted[j].Kind == string(domain.KindReversal)
		if ri != rj {
			return !ri
		}
		if unposted[i].ProposedAt != unposted[j].ProposedAt {
			return unposted[i].ProposedAt < unposted[j].ProposedAt
		}
		return unposted[i].ID < unposted[j].ID
	})

	for _, t := range unposted {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,
			 listing_id,note,reason,original_tx_id,created_by,reversed_total,proposed_at,expires_at,related_tx_id)
			 VALUES (?,?,?,'proposed',?,?,?,?,?,?,?,?,0,?,?,?)`,
			t.ID, netID, t.Kind, t.PayerAccountID, t.PayeeAccountID, t.Amount,
			nullableString(t.ListingID), t.Note, t.Reason, nullableString(t.OriginalTxID),
			nullableString(t.CreatedBy), t.ProposedAt, nullableInt64(t.ExpiresAt), nullableString(t.RelatedTxID)); err != nil {
			return fmt.Errorf("netimport: insert unposted transaction %s: %w", t.ID, err)
		}
		if t.Status != string(domain.TxProposed) {
			if _, err := conn.ExecContext(ctx,
				`UPDATE transactions SET status = ?, accepted_by = ? WHERE network_id = ? AND id = ?`,
				t.Status, nullableString(t.AcceptedBy), netID, t.ID); err != nil {
				return fmt.Errorf("netimport: transition unposted transaction %s to %s: %w", t.ID, t.Status, err)
			}
		}
	}
	return nil
}

func computeEntryPriorBalances(entries []EntryRecord) (map[string]int64, error) {
	sorted := append([]EntryRecord(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].AccountID != sorted[j].AccountID {
			return sorted[i].AccountID < sorted[j].AccountID
		}
		if sorted[i].LedgerSeq != sorted[j].LedgerSeq {
			return sorted[i].LedgerSeq < sorted[j].LedgerSeq
		}
		return sorted[i].ID < sorted[j].ID
	})
	out := make(map[string]int64, len(sorted))
	var acc string
	var running big.Int
	for _, e := range sorted {
		if e.AccountID != acc {
			acc = e.AccountID
			running.SetInt64(0)
		}
		if !running.IsInt64() {
			return nil, fail(ErrReconciliation, "balance_prefix_overflow",
				"account %s running balance before entry %s overflows int64", e.AccountID, e.ID)
		}
		out[e.ID] = running.Int64()
		running.Add(&running, big.NewInt(e.Amount))
	}
	return out, nil
}

type creditWitness struct {
	entryID            string
	checkedAt          int64
	policyVersion      int
	balanceBefore      int64
	isSystem           bool
	limitOverride      *int64
	limitOverrideUntil *int64
	effectiveLimit     int64
}

// buildCreditWitness reconstructs the posting_credit_checks witness for a
// negative entry from the exported policies, account state, and audit history
// (account.limit_changed events) so integrity.CheckLedger can verify every
// imported debit under schema v24+.
func buildCreditWitness(
	e EntryRecord,
	acc AccountRecord,
	balBefore int64,
	policies []parsedPolicy,
	limitEvents []limitAuditEvent,
) (creditWitness, error) {
	pol, ok := policyInForceAt(policies, e.PostedAt)
	if !ok {
		return creditWitness{}, fail(ErrReconciliation, "debit_policy_missing",
			"debit entry %s posted_at %d precedes every exported policy version", e.ID, e.PostedAt)
	}

	if acc.IsSystem {
		return creditWitness{
			entryID:        e.ID,
			checkedAt:      e.PostedAt,
			policyVersion:  pol.version,
			balanceBefore:  balBefore,
			isSystem:       true,
			effectiveLimit: pol.policy.DefaultCreditLimit,
		}, nil
	}

	var nextBal big.Int
	nextBal.Add(big.NewInt(balBefore), big.NewInt(e.Amount))
	allows := func(limit int64) bool {
		if limit < 0 || limit > domain.MaxPolicyAmount {
			return false
		}
		var floor big.Int
		floor.Neg(big.NewInt(limit))
		return nextBal.Cmp(&floor) >= 0
	}

	// Locate the single most recent account.limit_changed event at or before
	// PostedAt (prevIdx) and the immediately following one strictly after
	// PostedAt (nextIdx). limitEvents is sorted by (occurredAt, seq).
	prevIdx := -1
	nextIdx := -1
	for i, ev := range limitEvents {
		if ev.occurredAt <= e.PostedAt {
			prevIdx = i
		} else {
			nextIdx = i
			break
		}
	}

	// resolveEventOverride determines the override established by
	// limitEvents[idx] evaluated at e.PostedAt, respecting limit_override_until
	// when present in the audit event or carried on the exported account row
	// for the final limit_changed event.
	resolveEventOverride := func(idx int) (hasOv bool, defActive bool, lim int64, until *int64) {
		ev := limitEvents[idx]
		if !ev.hasAfter {
			return false, false, 0, nil
		}
		if ev.hasOverrideFlag && !ev.isOverride {
			// Event explicitly cleared the override; network default applies.
			return false, false, 0, nil
		}
		// 1. Explicit limit_override_until recorded on the audit event.
		if ev.limitOverrideUntil != nil {
			if e.PostedAt >= *ev.limitOverrideUntil {
				return false, false, 0, nil
			}
			return true, true, ev.afterLimit, ev.limitOverrideUntil
		}
		// 2. Final limit_changed event for this account: account row holds the
		// exact limit_override_until when it matches.
		if idx == len(limitEvents)-1 {
			if ev.hasExpires {
				if acc.LimitOverride != nil && *acc.LimitOverride == ev.afterLimit && acc.LimitOverrideUntil != nil {
					if e.PostedAt >= *acc.LimitOverrideUntil {
						return false, false, 0, nil
					}
					return true, true, ev.afterLimit, acc.LimitOverrideUntil
				}
				// Audit event declared an expiring override on the final change,
				// yet no matching expiry timestamp is present on the exported
				// account. Fail closed rather than treating it as non-expiring.
				return false, false, 0, nil
			}
			return true, true, ev.afterLimit, nil
		}
		// 3. Non-expiring override replaced only by a later limit_changed event.
		if !ev.hasExpires {
			return true, true, ev.afterLimit, nil
		}
		// 4. Earlier expiring override without recorded expiry timestamp.
		// If PostedAt equals the grant instant, or if the next event's
		// beforeLimit still equals ev.afterLimit (and differs from the default
		// in force then), ev had not yet expired at PostedAt.
		nxt := limitEvents[idx+1]
		polNxt, okNxt := policyInForceAt(policies, nxt.occurredAt)
		if e.PostedAt == ev.occurredAt ||
			(nxt.hasBefore && nxt.beforeLimit == ev.afterLimit && (!okNxt || polNxt.policy.DefaultCreditLimit != ev.afterLimit)) {
			return true, true, ev.afterLimit, nil
		}
		// Expired at some unknown time in (ev.occurredAt, nxt.occurredAt]:
		// override may still have been active at PostedAt, or already reverted
		// to DefaultCreditLimit.
		return true, false, ev.afterLimit, nil
	}

	// Candidate 1: before falling back to DefaultCreditLimit, check whether an
	// active stricter (lower) limit_override existed at PostedAt (from the
	// latest account.limit_changed at or before PostedAt — respecting its
	// limit_override_until if present/known — or from the exported account row
	// when no limit_changed audit history exists).
	activeStricterOverride := false
	if prevIdx >= 0 {
		if hasOv, defActive, ovLim, ovUntil := resolveEventOverride(prevIdx); hasOv && defActive && ovLim < pol.policy.DefaultCreditLimit {
			activeStricterOverride = true
			if allows(ovLim) {
				ov := ovLim
				return creditWitness{
					entryID:            e.ID,
					checkedAt:          e.PostedAt,
					policyVersion:      pol.version,
					balanceBefore:      balBefore,
					isSystem:           false,
					limitOverride:      &ov,
					limitOverrideUntil: ovUntil,
					effectiveLimit:     ovLim,
				}, nil
			}
		}
	} else if len(limitEvents) == 0 && acc.LimitOverride != nil &&
		(acc.LimitOverrideUntil == nil || e.PostedAt < *acc.LimitOverrideUntil) &&
		*acc.LimitOverride < pol.policy.DefaultCreditLimit {
		activeStricterOverride = true
		if allows(*acc.LimitOverride) {
			return creditWitness{
				entryID:            e.ID,
				checkedAt:          e.PostedAt,
				policyVersion:      pol.version,
				balanceBefore:      balBefore,
				isSystem:           false,
				limitOverride:      acc.LimitOverride,
				limitOverrideUntil: acc.LimitOverrideUntil,
				effectiveLimit:     *acc.LimitOverride,
			}, nil
		}
	}

	if !activeStricterOverride && allows(pol.policy.DefaultCreditLimit) {
		return creditWitness{
			entryID:        e.ID,
			checkedAt:      e.PostedAt,
			policyVersion:  pol.version,
			balanceBefore:  balBefore,
			isSystem:       false,
			effectiveLimit: pol.policy.DefaultCreditLimit,
		}, nil
	}

	// Candidate 2: exported current account override if it was already in
	// force at PostedAt (consistent with the final limit_changed event when
	// audit history is present, and never retroactively applied from a later
	// override).
	if acc.LimitOverride != nil {
		accOverrideValidAtPost := len(limitEvents) == 0
		if len(limitEvents) > 0 {
			lastEv := limitEvents[len(limitEvents)-1]
			accOverrideValidAtPost = lastEv.occurredAt <= e.PostedAt &&
				(!lastEv.hasOverrideFlag || lastEv.isOverride) &&
				lastEv.hasAfter && *acc.LimitOverride == lastEv.afterLimit &&
				(!lastEv.hasExpires || acc.LimitOverrideUntil != nil)
		}
		if accOverrideValidAtPost {
			domAcc := domain.Account{LimitOverride: acc.LimitOverride}
			if acc.LimitOverrideUntil != nil {
				t := time.UnixMilli(*acc.LimitOverrideUntil).UTC()
				domAcc.LimitOverrideExpires = &t
			}
			eff := domAcc.EffectiveLimit(pol.policy.DefaultCreditLimit, time.UnixMilli(e.PostedAt).UTC())
			if allows(eff) {
				return creditWitness{
					entryID:            e.ID,
					checkedAt:          e.PostedAt,
					policyVersion:      pol.version,
					balanceBefore:      balBefore,
					isSystem:           false,
					limitOverride:      acc.LimitOverride,
					limitOverrideUntil: acc.LimitOverrideUntil,
					effectiveLimit:     eff,
				}, nil
			}
		}
	}

	// Candidate 3: equal-timestamp policy ties only (p.effectiveAt == e.PostedAt);
	// never scan superseded policies with p.effectiveAt < e.PostedAt.
	if !activeStricterOverride {
		for i := len(policies) - 1; i >= 0; i-- {
			p := policies[i]
			if p.effectiveAt == e.PostedAt && allows(p.policy.DefaultCreditLimit) {
				return creditWitness{
					entryID:        e.ID,
					checkedAt:      e.PostedAt,
					policyVersion:  p.version,
					balanceBefore:  balBefore,
					isSystem:       false,
					effectiveLimit: p.policy.DefaultCreditLimit,
				}, nil
			}
		}
	}

	// Candidate 4: strictly the single most recent account.limit_changed event
	// at or before PostedAt, plus any equal-timestamp ties at PostedAt (never
	// scanning backwards past an intermediate event that lowered or cleared the
	// override).
	if prevIdx >= 0 {
		for i := prevIdx; i >= 0; i-- {
			if i < prevIdx && limitEvents[i].occurredAt != e.PostedAt {
				break
			}
			hasOv, _, lim, until := resolveEventOverride(i)
			if !hasOv || !allows(lim) {
				continue
			}
			ov := lim
			return creditWitness{
				entryID:            e.ID,
				checkedAt:          e.PostedAt,
				policyVersion:      pol.version,
				balanceBefore:      balBefore,
				isSystem:           false,
				limitOverride:      &ov,
				limitOverrideUntil: until,
				effectiveLimit:     lim,
			}, nil
		}
	}

	// Candidate 5: strictly the immediately following account.limit_changed
	// event after PostedAt when no prior event exists (never scanning arbitrary
	// future events).
	if prevIdx == -1 && nextIdx >= 0 {
		ev := limitEvents[nextIdx]
		if ev.hasBefore && allows(ev.beforeLimit) {
			polNext, okNext := policyInForceAt(policies, ev.occurredAt)
			fromLaterPolicyDefault := okNext && polNext.version != pol.version && ev.beforeLimit == polNext.policy.DefaultCreditLimit
			if !fromLaterPolicyDefault {
				lim := ev.beforeLimit
				var ov *int64
				if lim != pol.policy.DefaultCreditLimit {
					ov = &lim
				}
				return creditWitness{
					entryID:        e.ID,
					checkedAt:      e.PostedAt,
					policyVersion:  pol.version,
					balanceBefore:  balBefore,
					isSystem:       false,
					limitOverride:  ov,
					effectiveLimit: lim,
				}, nil
			}
		}
	}

	return creditWitness{}, fail(ErrReconciliation, "debit_exceeds_credit_limit",
		"debit entry %s leaves account %s at %s below any exported policy or audited credit limit",
		e.ID, e.AccountID, nextBal.String())
}

func appendPlatformImportAudit(
	ctx context.Context,
	conn *sql.Conn,
	v *VerifiedArchive,
	netID, slug, operator string,
	opts ImportOptions,
) error {
	var seq int64
	var prevHash string
	err := conn.QueryRowContext(ctx,
		`SELECT seq, hash FROM audit_events WHERE network_id = '' ORDER BY seq DESC LIMIT 1`).Scan(&seq, &prevHash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("netimport: read platform audit tail: %w", err)
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	idFn := opts.NewID
	if idFn == nil {
		idFn = generateID
	}
	occurredAt := nowFn().UTC().Truncate(time.Millisecond)
	afterBytes, err := json.Marshal(map[string]any{
		"audit_events": len(v.AuditEvents),
		"entries":      len(v.Entries),
		"ledger_seq":   v.Manifest.LedgerSeq,
		"operator":     operator,
		"slug":         slug,
	})
	if err != nil {
		return err
	}
	ev := &domain.AuditEvent{
		ID:           idFn(),
		NetworkID:    "",
		Seq:          seq + 1,
		OccurredAt:   occurredAt,
		ActorType:    domain.ActorOperator,
		ActorID:      "",
		Action:       "network.imported",
		TargetType:   "network",
		TargetID:     netID,
		RequestID:    "cli-import-network",
		SummaryAfter: string(afterBytes),
		PrevHash:     prevHash,
	}
	ev.Hash = integrity.AuditHash(ev)

	if _, err := conn.ExecContext(ctx,
		`INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,
		 target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ev.ID, "", ev.Seq, ev.OccurredAt.UnixMilli(), string(ev.ActorType), ev.ActorID, ev.Action,
		ev.TargetType, ev.TargetID, ev.RequestID, ev.IdemRef, ev.SummaryBefore, ev.SummaryAfter,
		ev.Reason, ev.PrevHash, ev.Hash); err != nil {
		return fmt.Errorf("netimport: insert platform audit event: %w", err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO audit_heads(network_id,seq,hash) VALUES ('',?,?)
		 ON CONFLICT(network_id) DO UPDATE SET seq = excluded.seq, hash = excluded.hash`,
		ev.Seq, ev.Hash); err != nil {
		return fmt.Errorf("netimport: advance platform audit head: %w", err)
	}
	return nil
}

func generateID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// connLedgerReader implements integrity.LedgerReader directly against an open
// transaction on *sql.Conn so integrity.CheckLedger runs BEFORE COMMIT.
type connLedgerReader struct {
	ctx  context.Context
	conn *sql.Conn
}

var _ integrity.LedgerReader = (*connLedgerReader)(nil)

func (r *connLedgerReader) BalanceMismatches(netID string) ([]repository.BalanceMismatch, error) {
	rows, err := r.conn.QueryContext(r.ctx, `SELECT a.id, a.balance, COALESCE(SUM(e.amount),0) FROM accounts a
		LEFT JOIN entries e ON e.account_id = a.id WHERE a.network_id = ?
		GROUP BY a.id HAVING a.balance <> COALESCE(SUM(e.amount),0)`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []repository.BalanceMismatch
	for rows.Next() {
		var m repository.BalanceMismatch
		if err := rows.Scan(&m.AccountID, &m.Cached, &m.Summed); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *connLedgerReader) TxProblems(netID string) ([]string, error) {
	rows, err := r.conn.QueryContext(r.ctx, `SELECT t.id, t.status, COUNT(e.id), COALESCE(SUM(e.amount),0) FROM transactions t
		LEFT JOIN entries e ON e.tx_id = t.id WHERE t.network_id = ? GROUP BY t.id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id, status string
		var n int
		var sum int64
		if err := rows.Scan(&id, &status, &n, &sum); err != nil {
			return nil, err
		}
		posted := isPostedStatus(status)
		switch {
		case posted && (n != 2 || sum != 0):
			out = append(out, fmt.Sprintf("transaction %s (%s) has %d entries summing to %d", id, status, n, sum))
		case !posted && n != 0:
			out = append(out, fmt.Sprintf("transaction %s (%s) must have no entries but has %d", id, status, n))
		}
	}
	return out, rows.Err()
}

func (r *connLedgerReader) Totals(netID string) (int64, int64, error) {
	b, err := r.sumSaturating("accounts", "balance", netID)
	if err != nil {
		return 0, 0, err
	}
	e, err := r.sumSaturating("entries", "amount", netID)
	return b, e, err
}

func (r *connLedgerReader) sumSaturating(table, col, netID string) (int64, error) {
	var s int64
	err := r.conn.QueryRowContext(r.ctx, `SELECT COALESCE(SUM(`+col+`),0) FROM `+table+` WHERE network_id = ?`, netID).Scan(&s) //nolint:gosec // G202: table and col are package constants
	if err == nil {
		return s, nil
	}
	if !strings.Contains(err.Error(), "integer overflow") {
		return 0, err
	}
	rows, err := r.conn.QueryContext(r.ctx, `SELECT `+col+` FROM `+table+` WHERE network_id = ?`, netID) //nolint:gosec // G202: table and col are package constants
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var total, val big.Int
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
		total.Add(&total, val.SetInt64(v))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if total.IsInt64() {
		return total.Int64(), nil
	}
	if total.Sign() > 0 {
		return math.MaxInt64, nil
	}
	return math.MinInt64, nil
}

func (r *connLedgerReader) ReversalMismatches(netID string) ([]string, error) {
	rows, err := r.conn.QueryContext(r.ctx, `SELECT o.id, o.reversed_total,
		COALESCE((SELECT SUM(r.amount) FROM transactions r WHERE r.original_tx_id = o.id
		          AND r.kind = 'reversal' AND r.status = 'completed'), 0)
		FROM transactions o WHERE o.network_id = ? AND o.kind <> 'reversal'
		AND o.reversed_total <> COALESCE((SELECT SUM(r.amount) FROM transactions r WHERE r.original_tx_id = o.id
		          AND r.kind = 'reversal' AND r.status = 'completed'), 0)`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		var rt, sum int64
		if err := rows.Scan(&id, &rt, &sum); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("transaction %s reversed_total %d but reversals sum to %d", id, rt, sum))
	}
	return out, rows.Err()
}

func (r *connLedgerReader) CreditLimitHistory(netID string, visit func(repository.CreditLimitHistoryRow) error) error {
	rows, err := r.conn.QueryContext(r.ctx, `SELECT e.id,e.network_id,e.tx_id,e.account_id,e.amount,e.ledger_seq,e.posted_at,
		a.is_system,w.entry_id,w.network_id,w.legacy_unverified,w.checked_at,w.policy_version,
		w.balance_before,w.is_system,w.limit_override,w.limit_override_until,w.effective_limit,p.policy_json
		FROM entries e LEFT JOIN accounts a ON a.id=e.account_id AND a.network_id=e.network_id
		LEFT JOIN posting_credit_checks w ON w.entry_id=e.id
		LEFT JOIN network_policies p ON p.network_id=w.network_id AND p.version=w.policy_version
		WHERE e.network_id=? ORDER BY e.account_id,e.ledger_seq,e.id`, netID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		row, err := scanCreditLimitRow(rows)
		if err != nil {
			return err
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func scanCreditLimitRow(rows *sql.Rows) (repository.CreditLimitHistoryRow, error) {
	var row repository.CreditLimitHistoryRow
	var posted int64
	var accountSystem, legacy, checked, version, before, system, override, until, effective sql.NullInt64
	var entryID, networkID, policyJSON sql.NullString
	if err := rows.Scan(&row.Entry.ID, &row.Entry.NetworkID, &row.Entry.TxID, &row.Entry.AccountID,
		&row.Entry.Amount, &row.Entry.LedgerSeq, &posted, &accountSystem, &entryID, &networkID,
		&legacy, &checked, &version, &before, &system, &override, &until, &effective, &policyJSON); err != nil {
		return row, err
	}
	row.Entry.PostedAt = time.UnixMilli(posted).UTC()
	if !accountSystem.Valid || (accountSystem.Int64 != 0 && accountSystem.Int64 != 1) {
		row.Problem = "entry account has a missing or invalid system marker"
	} else {
		row.AccountIsSystem = accountSystem.Int64 == 1
	}
	if entryID.Valid {
		if !networkID.Valid || networkID.String != row.Entry.NetworkID {
			row.Problem = "credit evidence belongs to a different network"
		}
		if legacy.Valid && legacy.Int64 == 1 {
			row.LegacyUnverified = true
			if checked.Valid || version.Valid || before.Valid || system.Valid || override.Valid || until.Valid || effective.Valid {
				row.Problem = "legacy credit marker contains invented decision inputs"
			}
		} else if !legacy.Valid || legacy.Int64 != 0 || !checked.Valid || !version.Valid || version.Int64 <= 0 ||
			int64(int(version.Int64)) != version.Int64 || !before.Valid || !system.Valid ||
			(system.Int64 != 0 && system.Int64 != 1) || !effective.Valid || effective.Int64 < 0 || effective.Int64 > domain.MaxPolicyAmount ||
			(override.Valid && (override.Int64 < 0 || override.Int64 > domain.MaxPolicyAmount)) || (until.Valid && !override.Valid) {
			row.Problem = "credit witness has missing or invalid decision inputs"
		} else {
			c := &repository.PostingCreditCheck{
				EntryID:        entryID.String,
				NetworkID:      networkID.String,
				CheckedAt:      time.UnixMilli(checked.Int64).UTC(),
				PolicyVersion:  int(version.Int64),
				BalanceBefore:  before.Int64,
				IsSystem:       system.Int64 == 1,
				EffectiveLimit: effective.Int64,
			}
			if override.Valid {
				v := override.Int64
				c.LimitOverride = &v
			}
			if until.Valid {
				t := time.UnixMilli(until.Int64).UTC()
				c.LimitOverrideUntil = &t
			}
			row.Check = c
			if policyJSON.Valid {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal([]byte(policyJSON.String), &fields); err != nil {
					return row, fmt.Errorf("credit witness policy for entry %s: %w", row.Entry.ID, err)
				}
				invalid := fields == nil
				for k, v := range fields {
					if strings.EqualFold(k, "default_credit_limit") && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
						invalid = true
						break
					}
				}
				if invalid {
					row.Problem = "credit witness policy has a missing object or invalid default limit"
					return row, nil
				}
				pol := domain.DefaultPolicy()
				if err := json.Unmarshal([]byte(policyJSON.String), &pol); err != nil {
					return row, fmt.Errorf("credit witness policy for entry %s: %w", row.Entry.ID, err)
				}
				if pol.DefaultCreditLimit < 0 || pol.DefaultCreditLimit > domain.MaxPolicyAmount {
					row.Problem = "credit witness policy has an invalid default limit"
					return row, nil
				}
				row.Policy = &pol
			}
		}
	}
	return row, nil
}

func (r *connLedgerReader) ListAudit(netID string, f repository.AuditFilter) ([]*domain.AuditEvent, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := r.conn.QueryContext(r.ctx, `SELECT id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,
		target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash
		FROM audit_events WHERE network_id = ? AND seq > ? ORDER BY seq LIMIT ?`, netID, f.AfterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.AuditEvent
	idx := map[string]*domain.AuditEvent{}
	var ids []string
	for rows.Next() {
		var e domain.AuditEvent
		var at int64
		var actorType string
		if err := rows.Scan(&e.ID, &e.NetworkID, &e.Seq, &at, &actorType, &e.ActorID, &e.Action,
			&e.TargetType, &e.TargetID, &e.RequestID, &e.IdemRef, &e.SummaryBefore, &e.SummaryAfter,
			&e.Reason, &e.PrevHash, &e.Hash); err != nil {
			return nil, err
		}
		e.OccurredAt = time.UnixMilli(at).UTC()
		e.ActorType = domain.ActorType(actorType)
		out = append(out, &e)
		idx[e.ID] = &e
		ids = append(ids, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	srows, err := r.conn.QueryContext(r.ctx,
		`SELECT audit_id, member_id FROM audit_subjects WHERE audit_id IN (`+strings.Join(ph, ",")+`) ORDER BY member_id`, args...) //nolint:gosec // G202: placeholder list contains only "?" markers
	if err != nil {
		return nil, err
	}
	defer func() { _ = srows.Close() }()
	for srows.Next() {
		var aid, mid string
		if err := srows.Scan(&aid, &mid); err != nil {
			return nil, err
		}
		idx[aid].SubjectIDs = append(idx[aid].SubjectIDs, mid)
	}
	return out, srows.Err()
}

func (r *connLedgerReader) AuditHead(netID string) (int64, string, bool, error) {
	var seq int64
	var hash string
	err := r.conn.QueryRowContext(r.ctx, `SELECT seq, hash FROM audit_heads WHERE network_id = ?`, netID).Scan(&seq, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return seq, hash, true, nil
}

func (r *connLedgerReader) LedgerSeq(netID string) (int64, error) {
	var seq int64
	err := r.conn.QueryRowContext(r.ctx, `SELECT ledger_seq FROM networks WHERE id = ?`, netID).Scan(&seq)
	return seq, err
}
