package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

// L12 / DAT-014: equal or decreasing clocks and non-sortable event IDs must
// not reorder transaction or dispute histories. The insertion sequence also
// survives VACUUM and cannot be edited through normal SQL writes.
func TestEventOrderIgnoresClockAndIDs(t *testing.T) {
	s := openStore(t)
	net, trade, _, _ := seed(t, s)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	ids := []string{"z-first", "a-second", "m-third"}
	err := s.Update(context.Background(), func(tx store.Tx) error {
		if err := tx.InsertDispute(&domain.Dispute{ID: "d", NetworkID: net, TxID: trade,
			OpenedBy: "mp1", Category: "other", Status: domain.DisputeOpen, OpenedAt: now, PolicyVersion: 1}); err != nil {
			return err
		}
		for i, id := range ids {
			at := now.Add(-time.Duration(i/2) * time.Hour)
			if err := tx.InsertStatusEvent(&domain.StatusEvent{ID: id, NetworkID: net, TxID: trade,
				From: domain.TxProposed, To: domain.TxCompleted, OccurredAt: at}); err != nil {
				return err
			}
			if err := tx.InsertDisputeEvent(store.DisputeEvent{ID: id, NetworkID: net, DisputeID: "d", Action: "opened", OccurredAt: at}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		err = s.View(context.Background(), func(tx store.Tx) error {
			statuses, err := tx.ListStatusEvents(net, trade)
			if err != nil {
				return err
			}
			var got []string
			for _, e := range statuses {
				got = append(got, e.ID)
			}
			if !reflect.DeepEqual(got, ids) {
				t.Errorf("status order: %v, want %v", got, ids)
			}
			disputes, err := tx.ListDisputeEvents(net, "d")
			if err != nil {
				return err
			}
			got = nil
			for _, e := range disputes {
				got = append(got, e.ID)
			}
			if !reflect.DeepEqual(got, ids) {
				t.Errorf("dispute order: %v, want %v", got, ids)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec("VACUUM"); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"transaction_status_event_order", "dispute_event_order"} {
		for _, q := range []string{"UPDATE " + table + " SET seq = seq + 100", "DELETE FROM " + table,
			"INSERT OR REPLACE INTO " + table + "(seq,event_id) VALUES (99,'z-first')",
			"INSERT OR REPLACE INTO " + table + "(seq,event_id) VALUES (1,'a-second')"} {
			if _, err := s.DB().Exec(q); err == nil {
				t.Errorf("event order mutation allowed: %s", q)
			}
		}
	}
}

type eventOrderClock struct{ at time.Time }

func (c eventOrderClock) Now() time.Time { return c.at }

// GOV-025: closure verification binds export bytes. Changing display history
// ordering must not change the canonical ledger export of a pre-upgrade DB.
func TestEventOrderMigrationPreservesExportChecksum(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "closure-v16.db")
	legacy, err := store.OpenAtVersion(ctx, path, 16)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = legacy.Close() })
	addTermTableForFixture(t, legacy)
	seedV1Ledger(t, legacy.DB())
	for _, id := range []string{"z-first", "a-last"} {
		if _, err := legacy.DB().Exec(`INSERT INTO transaction_status_events(id,network_id,tx_id,from_status,to_status,occurred_at)
			VALUES (?,'n1','t1','proposed','completed',1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	// Freeze the actual v16 network projection as well as its transaction
	// rows. The current network reader includes newer closure columns and
	// must not be used to read a genuinely unupgraded fixture.
	legacyNetwork := eventOrderReadLegacyNetwork(t, legacy.DB())
	export := func(st store.Store, format service.ExportFormat) (*service.Manifest, *service.MemSink) {
		t.Helper()
		// This SystemActor export fixture does not exercise password hashing.
		// Match the bounded Argon setup used by neighboring store fixtures.
		svc, err := service.New(st, service.Config{
			Clock: eventOrderClock{time.Unix(1700000000, 0)},
			Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
		})
		if err != nil {
			t.Fatal(err)
		}
		sink := &service.MemSink{}
		man, err := svc.Export(ctx, domain.SystemActor("export-compatibility"), "n1", service.ExportLedger, format, sink)
		if err != nil {
			t.Fatal(err)
		}
		return man, sink
	}
	formats := []service.ExportFormat{service.FormatJSON, service.FormatCSV}
	manifests := map[service.ExportFormat]*service.Manifest{}
	sinks := map[service.ExportFormat]*service.MemSink{}
	for _, format := range formats {
		manifests[format], sinks[format] = export(eventOrderLegacyExportStore{Store: legacy, db: legacy.DB(), network: legacyNetwork}, format)
	}
	dropTermTableBeforeUpgrade(t, legacy)
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upgraded.Close() }()
	for _, format := range formats {
		man, sink := export(upgraded, format)
		if got, want := service.ManifestChecksum(man), service.ManifestChecksum(manifests[format]); got != want {
			t.Errorf("%s checksum changed after migration: %s != %s", format, got, want)
		}
		for _, file := range manifests[format].Files {
			if !bytes.Equal(sink.Bytes(file.Name), sinks[format].Bytes(file.Name)) {
				t.Errorf("%s bytes changed after migration", file.Name)
			}
		}
	}
}

// Freeze the v16 transaction projection against the actual unupgraded database.
// Current production queries require the latest schema; using them for the
// before-upgrade snapshot would no longer test genuine legacy export bytes.
// The fixture is static during View, so this test-only second read connection
// sees the same rows. All other ledger tables retain their legacy projections.
type eventOrderLegacyExportStore struct {
	store.Store
	db      *sql.DB
	network *domain.Network
}

func (s eventOrderLegacyExportStore) View(ctx context.Context, fn func(store.Tx) error) error {
	return s.Store.View(ctx, func(tx store.Tx) error { return fn(eventOrderLegacyExportTx{Tx: tx, db: s.db, network: s.network}) })
}

func (s eventOrderLegacyExportStore) Update(ctx context.Context, fn func(store.Tx) error) error {
	return s.Store.Update(ctx, func(tx store.Tx) error { return fn(eventOrderLegacyExportTx{Tx: tx, db: s.db, network: s.network}) })
}

type eventOrderLegacyExportTx struct {
	store.Tx
	db      *sql.DB
	network *domain.Network
}

func eventOrderReadLegacyNetwork(t *testing.T, db *sql.DB) *domain.Network {
	t.Helper()
	var n domain.Network
	var policy string
	var created int64
	err := db.QueryRow(`SELECT n.id,n.name,n.slug,n.status,n.ledger_seq,n.created_at,p.version,p.policy_json,
		COALESCE((SELECT id FROM accounts WHERE network_id=n.id AND is_system=1),'')
		FROM networks n JOIN network_policies p ON p.network_id=n.id
		WHERE n.id='n1' AND p.version=(SELECT MAX(version) FROM network_policies WHERE network_id=n.id)`).
		Scan(&n.ID, &n.Name, &n.Slug, &n.Status, &n.LedgerSeq, &created, &n.PolicyVersion, &policy, &n.SystemAccountID)
	if err != nil {
		t.Fatal(err)
	}
	n.CreatedAt, n.Policy = time.UnixMilli(created).UTC(), domain.DefaultPolicy()
	if err := json.Unmarshal([]byte(policy), &n.Policy); err != nil {
		t.Fatal(err)
	}
	var lifecycleRows int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM network_closures WHERE network_id='n1')+
		(SELECT COUNT(*) FROM network_suspensions WHERE network_id='n1')`).Scan(&lifecycleRows); err != nil {
		t.Fatal(err)
	}
	if lifecycleRows != 0 {
		t.Fatal("legacy network fixture requires its lifecycle projection to be extended")
	}
	return &n
}

func (t eventOrderLegacyExportTx) GetNetwork(id string) (*domain.Network, error) {
	if id != t.network.ID {
		return nil, domain.NotFound("network")
	}
	n := *t.network // this static fixture never changes network policy or lifecycle
	return &n, nil
}

func (t eventOrderLegacyExportTx) StreamTable(table store.ExportTable, netID, memberID string, fn func([]string, []any) error) error {
	if table != store.TblTransactions {
		return t.Tx.StreamTable(table, netID, memberID, fn)
	}
	if memberID != "" {
		return domain.Invalid("scope", "legacy fixture exports the network ledger only")
	}
	rows, err := t.db.Query(`SELECT id, kind, status, payer_account_id, payee_account_id, amount, COALESCE(listing_id,'') AS listing_id,
		note, reason, COALESCE(original_tx_id,'') AS original_tx_id, COALESCE(created_by,'') AS created_by,
		COALESCE(accepted_by,'') AS accepted_by, reversed_total, proposed_at, expires_at, completed_at,
		COALESCE(ledger_seq,0) AS ledger_seq FROM transactions WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	if err := fn(cols, nil); err != nil {
		return err
	}
	vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if err := fn(cols, vals); err != nil {
			return err
		}
	}
	return rows.Err()
}

func TestEventOrderMigrationPreservesLegacyInsertionOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v16.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, f := range files[:16] {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatal(err)
		}
		name := strings.SplitN(strings.TrimSuffix(filepath.Base(f), ".sql"), "_", 2)[1]
		if _, err := db.Exec("INSERT INTO schema_migrations VALUES (?,?,0)", i+1, name); err != nil {
			t.Fatal(err)
		}
	}
	seedV1Ledger(t, db)
	for _, id := range []string{"z-old", "a-old"} {
		if _, err := db.Exec(`INSERT INTO transaction_status_events(id,network_id,tx_id,from_status,to_status,occurred_at)
			VALUES (?,'n1','t1','proposed','completed',1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	var ordered string
	if err := s.DB().QueryRow(`SELECT group_concat(event_id, ',') FROM
		(SELECT event_id FROM transaction_status_event_order WHERE event_id IN ('z-old','a-old') ORDER BY seq)`).Scan(&ordered); err != nil {
		t.Fatal(err)
	}
	if ordered != "z-old,a-old" {
		t.Fatalf("legacy order changed: %s", ordered)
	}
}
