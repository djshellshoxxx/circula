package store

import (
	"fmt"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// IsDatabaseEmpty reports whether the target database has zero rows across
// networks, persons, members, accounts, transactions, and audit_events.
func (t *txImpl) IsDatabaseEmpty() (bool, error) {
	var nonEmpty int
	err := t.row(`SELECT
		EXISTS(SELECT 1 FROM networks)
		OR EXISTS(SELECT 1 FROM persons)
		OR EXISTS(SELECT 1 FROM members)
		OR EXISTS(SELECT 1 FROM accounts)
		OR EXISTS(SELECT 1 FROM transactions)
		OR EXISTS(SELECT 1 FROM audit_events WHERE NOT (network_id = '' AND action = 'database.migrated'))`).Scan(&nonEmpty)
	if err != nil {
		return false, err
	}
	return nonEmpty == 0, nil
}

// ImportNetwork writes a validated single-network export bundle into an empty
// database inside the caller's transaction (GOV-022, Option A).
func (t *txImpl) ImportNetwork(b ImportBundle) error {
	empty, err := t.IsDatabaseEmpty()
	if err != nil {
		return err
	}
	if !empty {
		return domain.InvalidState("target database is not empty")
	}
	if b.Network == nil {
		return domain.Invalid("network", "missing network record")
	}
	netID := b.Network.ID

	if _, err := t.exec(`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES (?,?,?,?,?,?)`,
		netID, b.Network.Name, b.Network.Slug, string(b.Network.Status), b.Network.LedgerSeq, ms(b.Network.CreatedAt)); err != nil {
		return fmt.Errorf("import network: %w", mapErr(err))
	}

	for _, p := range b.Policies {
		if _, err := t.exec(`INSERT INTO network_policies(network_id,version,policy_json,changed_by,reason,effective_at)
			VALUES (?,?,?,?,?,?)`, netID, p.Version, p.PolicyJSON, p.ChangedBy, p.Reason, ms(p.EffectiveAt)); err != nil {
			return fmt.Errorf("import policy v%d: %w", p.Version, mapErr(err))
		}
	}

	for _, p := range b.Persons {
		if _, err := t.exec(`INSERT INTO persons(id,login,password_hash,created_at,must_change_password)
			VALUES (?,?,?,?,?)`, p.ID, p.Login, p.PasswordHash, ms(p.CreatedAt), b2i(p.MustChangePassword)); err != nil {
			return fmt.Errorf("import person %s: %w", p.ID, mapErr(err))
		}
	}

	for _, m := range b.Members {
		if _, err := t.exec(`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,default_flag,joined_at,departed_at)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			m.ID, netID, m.PersonID, m.DisplayName, string(m.Status), m.JoinMethod, b2i(m.DefaultFlag), ms(m.JoinedAt), msPtr(m.DepartedAt)); err != nil {
			return fmt.Errorf("import member %s: %w", m.ID, mapErr(err))
		}
	}

	for _, er := range b.Erasures {
		if _, err := t.exec(`INSERT INTO member_erasures(member_id,network_id,person_id,erased_at,person_erased)
			VALUES (?,?,?,?,?)`, er.MemberID, netID, er.PersonID, ms(er.ErasedAt), b2i(er.PersonErased)); err != nil {
			return fmt.Errorf("import erasure %s: %w", er.MemberID, mapErr(err))
		}
	}

	for _, r := range b.Roles {
		if _, err := t.exec(`INSERT INTO role_assignments(id,network_id,member_id,role,granted_at,granted_by,revoked_at)
			VALUES (?,?,?,?,?,?,?)`,
			r.ID, netID, r.MemberID, string(r.Role), ms(r.GrantedAt), r.GrantedBy, msPtr(r.RevokedAt)); err != nil {
			return fmt.Errorf("import role %s: %w", r.ID, mapErr(err))
		}
	}

	for _, a := range b.Accounts {
		if _, err := t.exec(`INSERT INTO accounts(id,network_id,member_id,is_system,balance,limit_override,limit_override_until)
			VALUES (?,?,?,?,?,?,?)`,
			a.ID, netID, nullStr(a.MemberID), b2i(a.IsSystem), a.Balance, a.LimitOverride, msPtr(a.LimitOverrideUntil)); err != nil {
			return fmt.Errorf("import account %s: %w", a.ID, mapErr(err))
		}
	}

	for _, l := range b.Listings {
		if _, err := t.exec(`INSERT INTO listings(id,network_id,member_id,type,title,description,price,status,created_at,updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?)`,
			l.ID, netID, l.MemberID, string(l.Type), l.Title, l.Description, l.Price, string(l.Status), ms(l.CreatedAt), ms(l.UpdatedAt)); err != nil {
			return fmt.Errorf("import listing %s: %w", l.ID, mapErr(err))
		}
	}

	// Transactions must be supplied in topological order so referenced parents
	// (original_tx_id and related_tx_id) are already posted before dependents.
	for _, tx := range b.Transactions {
		if _, err := t.exec(`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,
			amount,listing_id,note,reason,original_tx_id,created_by,accepted_by,reversed_total,
			proposed_at,expires_at,completed_at,ledger_seq,dispute_deadline_at,dispute_policy_version,related_tx_id)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,?,NULL,NULL,NULL,NULL,?)`,
			tx.ID, netID, string(tx.Kind), string(domain.TxProposed), tx.PayerAccountID, tx.PayeeAccountID,
			tx.Amount, nullStr(tx.ListingID), tx.Note, tx.Reason, nullStr(tx.OriginalTxID),
			nullStr(tx.CreatedBy), nil, ms(tx.ProposedAt), msPtr(tx.ExpiresAt), nullStr(tx.RelatedTxID)); err != nil {
			return fmt.Errorf("import transaction %s: %w", tx.ID, mapErr(err))
		}

		for _, e := range tx.Entries {
			if _, err := t.exec(`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at)
				VALUES (?,?,?,?,?,?,?)`,
				e.ID, netID, tx.ID, e.AccountID, e.Amount, e.LedgerSeq, ms(e.PostedAt)); err != nil {
				return fmt.Errorf("import entry %s: %w", e.ID, mapErr(err))
			}
			if e.CreditCheck != nil {
				c := e.CreditCheck
				if _, err := t.exec(`INSERT INTO posting_credit_checks(entry_id,network_id,legacy_unverified,
					checked_at,policy_version,balance_before,is_system,limit_override,limit_override_until,effective_limit)
					VALUES (?,?,0,?,?,?,?,?,?,?)`,
					c.EntryID, netID, ms(c.CheckedAt), c.PolicyVersion, c.BalanceBefore, b2i(c.IsSystem),
					c.LimitOverride, msPtr(c.LimitOverrideUntil), c.EffectiveLimit); err != nil {
					return fmt.Errorf("import credit check %s: %w", c.EntryID, mapErr(err))
				}
			}
		}

		switch tx.Status {
		case domain.TxProposed:
		case domain.TxDeclined, domain.TxCancelled, domain.TxExpired:
			if _, err := t.exec(`UPDATE transactions SET status = ? WHERE network_id = ? AND id = ?`,
				string(tx.Status), netID, tx.ID); err != nil {
				return fmt.Errorf("import transaction status %s: %w", tx.ID, mapErr(err))
			}
		case domain.TxCompleted, domain.TxDisputed, domain.TxReversed:
			dlPtr := msPtr(tx.DisputeDeadlineAt)
			var dlVer any
			if tx.DisputePolicyVersion != nil {
				dlVer = *tx.DisputePolicyVersion
			}
			if _, err := t.exec(`UPDATE transactions
				SET status = ?, accepted_by = ?, reversed_total = ?, completed_at = ?, ledger_seq = ?,
				    dispute_deadline_at = ?, dispute_policy_version = ?
				WHERE network_id = ? AND id = ?`,
				string(domain.TxCompleted), nullStr(tx.AcceptedBy), tx.ReversedTotal, msPtr(tx.CompletedAt),
				tx.LedgerSeq, dlPtr, dlVer, netID, tx.ID); err != nil {
				return fmt.Errorf("import complete transaction %s: %w", tx.ID, mapErr(err))
			}
			if tx.Status == domain.TxDisputed || tx.Status == domain.TxReversed {
				if _, err := t.exec(`UPDATE transactions SET status = ? WHERE network_id = ? AND id = ?`,
					string(tx.Status), netID, tx.ID); err != nil {
					return fmt.Errorf("import finalize transaction %s: %w", tx.ID, mapErr(err))
				}
			}
		default:
			return domain.Invalid("transaction.status", fmt.Sprintf("unsupported status %q", tx.Status))
		}
	}

	for _, se := range b.StatusEvents {
		if _, err := t.exec(`INSERT INTO transaction_status_events(id,network_id,tx_id,from_status,to_status,actor_id,request_id,occurred_at)
			VALUES (?,?,?,?,?,?,?,?)`,
			se.ID, netID, se.TxID, se.FromStatus, se.ToStatus, se.ActorID, se.RequestID, ms(se.OccurredAt)); err != nil {
			return fmt.Errorf("import status event %s: %w", se.ID, mapErr(err))
		}
	}

	for _, d := range b.Disputes {
		var outcome any
		if d.Outcome != nil {
			outcome = string(*d.Outcome)
		}
		if _, err := t.exec(`INSERT INTO disputes(id,network_id,tx_id,opened_by,category,statement,status,outcome,
			reversal_amount,reviewer_id,rationale,opened_at,decided_at,policy_version)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			d.ID, netID, d.TxID, d.OpenedBy, d.Category, d.Statement, string(d.Status), outcome,
			d.ReversalAmount, nullStr(d.ReviewerID), d.Rationale, ms(d.OpenedAt), msPtr(d.DecidedAt), d.PolicyVersion); err != nil {
			return fmt.Errorf("import dispute %s: %w", d.ID, mapErr(err))
		}
	}

	for _, s := range b.Signals {
		if _, err := t.exec(`INSERT INTO activity_signals(id,network_id,kind,member_id,other_member_id,period_start,
			window_ms,observed,threshold,raised_at,resolved_at,resolved_by,outcome,resolution_reason)
			VALUES (?,?,?,?,?,?,?,?,?,?,NULL,NULL,NULL,NULL)`,
			s.ID, netID, s.Kind, s.MemberID, nullStr(s.OtherMemberID), ms(s.PeriodStart),
			s.WindowMS, s.Observed, s.Threshold, ms(s.RaisedAt)); err != nil {
			return fmt.Errorf("import signal %s: %w", s.ID, mapErr(err))
		}
		if s.ResolvedAt != nil {
			if _, err := t.exec(`UPDATE activity_signals SET resolved_at = ?, resolved_by = ?, outcome = ?, resolution_reason = ?
				WHERE network_id = ? AND id = ?`,
				msPtr(s.ResolvedAt), nullStr(s.ResolvedBy), nullStr(s.Outcome), s.ResolutionReason, netID, s.ID); err != nil {
				return fmt.Errorf("import resolve signal %s: %w", s.ID, mapErr(err))
			}
		}
	}

	for _, o := range b.Objections {
		if _, err := t.exec(`INSERT INTO policy_objections(id,network_id,policy_version,member_id,reason,created_at)
			VALUES (?,?,?,?,?,?)`,
			o.ID, netID, o.PolicyVersion, o.MemberID, o.Reason, ms(o.CreatedAt)); err != nil {
			return fmt.Errorf("import objection %s: %w", o.ID, mapErr(err))
		}
	}

	var headSeq int64
	var headHash string
	for _, ev := range b.AuditEvents {
		if _, err := t.exec(`INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,
			target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			ev.ID, netID, ev.Seq, ms(ev.OccurredAt), string(ev.ActorType), ev.ActorID, ev.Action,
			ev.TargetType, ev.TargetID, ev.RequestID, ev.IdemRef, ev.SummaryBefore, ev.SummaryAfter,
			ev.Reason, ev.PrevHash, ev.Hash); err != nil {
			return fmt.Errorf("import audit %s: %w", ev.ID, mapErr(err))
		}
		for _, m := range ev.SubjectIDs {
			if _, err := t.exec(`INSERT OR IGNORE INTO audit_subjects(audit_id,network_id,member_id) VALUES (?,?,?)`,
				ev.ID, netID, m); err != nil {
				return fmt.Errorf("import audit subject %s: %w", ev.ID, mapErr(err))
			}
		}
		headSeq, headHash = ev.Seq, ev.Hash
	}
	if headSeq > 0 {
		if _, err := t.exec(`INSERT INTO audit_heads(network_id,seq,hash) VALUES (?,?,?)`, netID, headSeq, headHash); err != nil {
			return fmt.Errorf("import audit head: %w", mapErr(err))
		}
	}

	return nil
}
