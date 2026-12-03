package service

import (
	"context"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// RecordRestore appends a database.restored event to the network's audit chain
// after a restore (OPS-020). System or administrator actors only. The summary
// carries the backup's creation time only (no file names or secrets). CLI restores
// use a System actor for authorization but are attributed to the operator (ARC-008).
func (s *Service) RecordRestore(ctx context.Context, actor domain.Actor, netID string, backupCreated time.Time) error {
	return s.update(ctx, func(tx store.Tx) error {
		p, err := s.openAny(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		typ := domain.ActorAdmin
		if actor.System {
			typ = domain.ActorOperator
		}
		return s.audit(tx, p, auditEntry{Type: typ, Action: domain.ActRestore, TargetType: "network", TargetID: netID,
			After: map[string]any{"status": "restored", "backup_created_at": backupCreated.UTC().Format(time.RFC3339)}})
	})
}

// ActDatabaseMigrated records a schema migration run by `circula migrate`.
const ActDatabaseMigrated = "database.migrated"

// RecordMigration writes a platform-scope database.migrated event (actor type
// platform_operator) after `circula migrate` applied migrations. The command
// is not gated by break-glass (DEC-014, accepted 2026-12-03) but must leave
// this record. System actor only.
func (s *Service) RecordMigration(ctx context.Context, actor domain.Actor, from, to int) error {
	if err := requireSystem(actor); err != nil {
		return err
	}
	return s.update(ctx, func(tx store.Tx) error {
		return s.auditPlatform(tx, actor, auditEntry{Type: domain.ActorOperator, Action: ActDatabaseMigrated,
			TargetType: "database", Reason: "circula migrate",
			Before: map[string]any{"schema_version": from}, After: map[string]any{"schema_version": to}})
	})
}
