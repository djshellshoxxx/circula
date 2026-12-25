package service

import (
	"context"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// NotifOperatorExport is the inbox notification kind sent to active network
// administrators when a platform operator performs a break-glass CLI export.
const NotifOperatorExport = "operator.export"

// OperatorExportInput configures an explicitly authorized, single-network,
// narrowly scoped CLI export (`circula export`).
type OperatorExportInput struct {
	Network             string       // required: single network id or slug
	Scope               ExportScope  // required: ledger, members, audit, or full
	Format              ExportFormat // required: csv or json
	Reason              string       // required: documented reason
	BreakGlassSessionID string       // optional unless >1 live session exists for Network
}

func validOperatorExportScope(scope ExportScope) bool {
	switch scope {
	case ExportLedger, ExportMembers, ExportAudit, ExportFull:
		return true
	default:
		return false
	}
}

// OperatorExport streams a single-network, narrowly scoped export archive for
// the operator CLI (`circula export`).
//
// Security guarantees:
//   - Requires SystemActor, validated non-empty OperatorLabel, and validated Reason.
//   - Restricts scope to ledger|members|audit|full (never wildcard, empty, or mine).
//   - Requires a live break-glass session for the exact single target network
//     (lazily expires stale sessions; fails closed if none live, if >1 live
//     without BreakGlassSessionID, or if session belongs to another network).
//   - Atomically records dual-scope audit evidence (platform + target network)
//     and sends an inbox notice to active network administrators.
//   - Re-verifies break-glass liveness inside the consistent read snapshot
//     before streaming any rows (SA2-17).
//   - Enforces ExportMaxBytes and ExportMaxDuration bounds (FR-095) and uses
//     the canonical export writers (excluding credentials/secrets/tokens by
//     construction and neutralizing CSV formulas).
func (s *Service) OperatorExport(ctx context.Context, actor domain.Actor, in OperatorExportInput, sink ExportSink) (_ *Manifest, retErr error) {
	start := time.Now()
	var bs *boundedExportSink
	defer func() {
		var written int64
		if bs != nil {
			written = bs.written
		}
		s.observeExport(in.Scope, written, time.Since(start), retErr)
	}()

	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	opLabel, err := cleanLabel("operator", actor.OperatorLabel, 80)
	if err != nil {
		return nil, err
	}
	reason, err := checkResetReason(in.Reason)
	if err != nil {
		return nil, err
	}
	netRef := strings.TrimSpace(in.Network)
	if netRef == "" {
		return nil, domain.Invalid("network", "required")
	}
	if !validOperatorExportScope(in.Scope) {
		return nil, domain.Invalid("scope", "must be ledger, members, audit or full")
	}
	tables, ok := scopeTables[in.Scope]
	if !ok {
		return nil, domain.Invalid("scope", "unknown export scope")
	}
	if in.Format != FormatCSV && in.Format != FormatJSON {
		return nil, domain.Invalid("format", "must be csv or json")
	}
	if sink == nil {
		return nil, domain.Invalid("sink", "required")
	}

	var netID, bgSessionID string
	err = s.update(ctx, func(tx store.Tx) error {
		net, bg, err := s.operatorNetwork(tx, actor, netRef, in.BreakGlassSessionID)
		if err != nil {
			return err
		}
		netID = net.ID
		bgSessionID = bg.ID
		after, err := attachBreakGlassAttribution(tx, bg, opLabel, true, map[string]any{
			"scope":  string(in.Scope),
			"format": string(in.Format),
		})
		if err != nil {
			return err
		}
		if err := s.auditBreakGlass(tx, actor, net.ID, auditEntry{
			Action:     domain.ActExport,
			TargetType: "export",
			TargetID:   net.ID,
			Reason:     reason,
			After:      after,
		}); err != nil {
			return err
		}
		second, err := secondOperatorOf(tx, bg)
		if err != nil {
			return err
		}
		return s.noticeOperatorExport(tx, net.ID, bg, opLabel, second, in.Scope, in.Format, reason, s.now())
	})
	if err != nil {
		return nil, mapExportErr(err, nil, ctx)
	}

	streamCtx := ctx
	if s.cfg.ExportMaxDuration > 0 {
		var cancel context.CancelFunc
		streamCtx, cancel = context.WithTimeout(ctx, s.cfg.ExportMaxDuration)
		defer cancel()
	}
	var maxBytes int64
	if s.cfg.ExportMaxBytes > 0 {
		maxBytes = s.cfg.ExportMaxBytes
	}
	bs = &boundedExportSink{inner: sink, ctx: streamCtx, maxBytes: maxBytes}

	var man *Manifest
	err = s.view(streamCtx, func(tx store.Tx) error {
		// Re-verify break-glass session liveness inside the read snapshot before
		// streaming any rows (SA2-17, SEC-013).
		if _, err := s.resolveBreakGlassSession(tx, netID, bgSessionID); err != nil {
			return err
		}
		net, err := tx.GetNetwork(netID)
		if err != nil {
			return err
		}
		seq, err := tx.LedgerSeq(netID)
		if err != nil {
			return err
		}
		man = &Manifest{
			SchemaVersion: ExportSchemaVersion,
			NetworkID:     netID,
			Scope:         in.Scope,
			Format:        in.Format,
			Decimals:      net.Policy.Decimals,
			LedgerSeq:     seq,
			GeneratedAt:   s.now(),
		}
		rc := newReconciler(tables, true)
		if in.Format == FormatCSV {
			err = writeCSV(tx, bs, man, tables, "", "", rc)
		} else {
			err = writeJSON(tx, bs, man, tables, "", "", rc)
		}
		if err != nil || rc == nil {
			return err
		}
		man.Reconciliation = rc.summary()
		return nil
	})
	if err != nil {
		return nil, mapExportErr(err, bs, streamCtx)
	}
	if err := writeManifest(bs, man); err != nil {
		return nil, mapExportErr(err, bs, streamCtx)
	}
	return man, nil
}

func (s *Service) noticeOperatorExport(tx store.Tx, netID string, bg *domain.BreakGlassSession, actedBy, second string, scope ExportScope, format ExportFormat, reason string, at time.Time) error {
	if second == "" {
		second = "not recorded"
	}
	body := "Operator: " + bg.OperatorLabel
	if actedBy != "" && !strings.EqualFold(actedBy, bg.OperatorLabel) {
		body += " (acted by " + actedBy + ")"
	}
	body += ". Second operator: " + second +
		". Scope: " + string(scope) + " (" + string(format) + "). Reason: " + reason +
		". Exported " + noticeTime(at) + " under break-glass session " + bg.ID + "."
	return s.notifyMembers(tx, netID, true, inboxNotice(NotifOperatorExport,
		"Platform operator exported network data", body, breakGlassNoticeLink))
}
