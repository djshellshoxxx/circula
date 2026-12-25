package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// ---- Policy objections (GOV-006, GOV-016) ----

const poCols = `id,network_id,policy_version,member_id,reason,status,admin_response,
	COALESCE(responded_by,''),responded_at,created_at,withdrawn_at`

func scanPolicyObjection(r rowScanner) (*domain.PolicyObjection, error) {
	var o domain.PolicyObjection
	var status string
	var responded, withdrawn sql.NullInt64
	var created int64
	if err := r.Scan(&o.ID, &o.NetworkID, &o.PolicyVersion, &o.MemberID, &o.Reason,
		&status, &o.AdminResponse, &o.RespondedBy, &responded, &created, &withdrawn); err != nil {
		return nil, err
	}
	o.Status = domain.PolicyObjectionStatus(status)
	o.RespondedAt = ptrTime(responded)
	o.CreatedAt = fromMS(created)
	o.WithdrawnAt = ptrTime(withdrawn)
	return &o, nil
}

func (t *txImpl) InsertPolicyObjection(o *domain.PolicyObjection) error {
	_, err := t.exec(`INSERT INTO policy_objections(id,network_id,policy_version,member_id,reason,status,created_at)
		VALUES (?,?,?,?,?,?,?)`, o.ID, o.NetworkID, o.PolicyVersion, o.MemberID, o.Reason, string(o.Status), ms(o.CreatedAt))
	return err
}

func (t *txImpl) GetPolicyObjection(netID, id string) (*domain.PolicyObjection, error) {
	o, err := scanPolicyObjection(t.row(`SELECT `+poCols+` FROM policy_objections WHERE network_id = ? AND id = ?`, netID, id))
	return o, notFound(err, "policy objection")
}

func (t *txImpl) GetActivePolicyObjection(netID string, policyVersion int, memberID string) (*domain.PolicyObjection, error) {
	o, err := scanPolicyObjection(t.row(`SELECT `+poCols+` FROM policy_objections
		WHERE network_id = ? AND policy_version = ? AND member_id = ? AND status = 'recorded'`, netID, policyVersion, memberID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return o, mapErr(err)
}

func (t *txImpl) listPolicyObjections(q string, args ...any) ([]*domain.PolicyObjection, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.PolicyObjection
	for rows.Next() {
		o, err := scanPolicyObjection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) ListPolicyObjections(netID string, policyVersion int) ([]*domain.PolicyObjection, error) {
	return t.listPolicyObjections(`SELECT `+poCols+` FROM policy_objections
		WHERE network_id = ? AND policy_version = ? ORDER BY created_at ASC, id ASC`, netID, policyVersion)
}

func (t *txImpl) ListAllPolicyObjections(netID string, limit int) ([]*domain.PolicyObjection, error) {
	return t.listPolicyObjections(`SELECT `+poCols+` FROM policy_objections
		WHERE network_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, netID, limitOf(limit))
}

func (t *txImpl) WithdrawPolicyObjection(netID, id string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE policy_objections SET status = 'withdrawn', withdrawn_at = ?
		WHERE network_id = ? AND id = ? AND status = 'recorded'`, ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) RespondPolicyObjection(netID, id, respondedBy, response string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE policy_objections SET admin_response = ?, responded_by = ?, responded_at = ?
		WHERE network_id = ? AND id = ? AND status = 'recorded' AND responded_at IS NULL`,
		response, respondedBy, ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ---- Community governance proposals ----

const gpCols = `id,network_id,author_member_id,category,title,body,rationale,status,
	review_notes,decision_rationale,adopted_policy_version,objection_ends_at,
	expires_at,created_at,updated_at,closed_at`

func scanGovernanceProposal(r rowScanner) (*domain.GovernanceProposal, error) {
	var p domain.GovernanceProposal
	var cat, status string
	var adopted sql.NullInt64
	var objEnds, closed sql.NullInt64
	var expires, created, updated int64
	if err := r.Scan(&p.ID, &p.NetworkID, &p.AuthorMemberID, &cat, &p.Title, &p.Body, &p.Rationale, &status,
		&p.ReviewNotes, &p.DecisionRationale, &adopted, &objEnds, &expires, &created, &updated, &closed); err != nil {
		return nil, err
	}
	p.Category = domain.GovernanceProposalCategory(cat)
	p.Status = domain.GovernanceProposalStatus(status)
	if adopted.Valid {
		v := int(adopted.Int64)
		p.AdoptedPolicyVersion = &v
	}
	p.ObjectionEndsAt = ptrTime(objEnds)
	p.ExpiresAt = fromMS(expires)
	p.CreatedAt = fromMS(created)
	p.UpdatedAt = fromMS(updated)
	p.ClosedAt = ptrTime(closed)
	return &p, nil
}

func (t *txImpl) InsertGovernanceProposal(p *domain.GovernanceProposal) error {
	_, err := t.exec(`INSERT INTO governance_proposals(id,network_id,author_member_id,category,title,body,rationale,status,expires_at,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.NetworkID, p.AuthorMemberID, string(p.Category), p.Title, p.Body, p.Rationale,
		string(p.Status), ms(p.ExpiresAt), ms(p.CreatedAt), ms(p.UpdatedAt))
	return err
}

func (t *txImpl) GetGovernanceProposal(netID, id string) (*domain.GovernanceProposal, error) {
	p, err := scanGovernanceProposal(t.row(`SELECT `+gpCols+` FROM governance_proposals WHERE network_id = ? AND id = ?`, netID, id))
	return p, notFound(err, "governance proposal")
}

func (t *txImpl) listGovernanceProposals(q string, args ...any) ([]*domain.GovernanceProposal, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.GovernanceProposal
	for rows.Next() {
		p, err := scanGovernanceProposal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) ListGovernanceProposals(netID string, status domain.GovernanceProposalStatus, afterID string, limit int) ([]*domain.GovernanceProposal, error) {
	q, args := `SELECT `+gpCols+` FROM governance_proposals WHERE network_id = ?`, []any{netID}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, string(status))
	}
	if afterID != "" {
		q += ` AND id < ?`
		args = append(args, afterID)
	}
	return t.listGovernanceProposals(q+` ORDER BY id DESC LIMIT ?`, append(args, limitOf(limit))...)
}

func (t *txImpl) MarkProposalUnderReview(netID, id, reviewNotes string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE governance_proposals SET status = 'under_review', review_notes = ?, updated_at = ?
		WHERE network_id = ? AND id = ? AND status IN ('submitted','under_review')`,
		reviewNotes, ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) OpenProposalObjectionPeriod(netID, id string, endsAt, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE governance_proposals SET status = 'objection_period', objection_ends_at = ?, updated_at = ?
		WHERE network_id = ? AND id = ? AND status = 'under_review'`,
		ms(endsAt), ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) FinalizeGovernanceProposal(netID, id string, status domain.GovernanceProposalStatus, rationale string, closedAt *time.Time, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE governance_proposals SET status = ?, decision_rationale = ?, closed_at = ?, updated_at = ?
		WHERE network_id = ? AND id = ? AND status = 'objection_period'`,
		string(status), rationale, msPtr(closedAt), ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) AdoptGovernanceProposal(netID, id string, policyVersion *int, at time.Time) (bool, error) {
	var pv any
	if policyVersion != nil {
		pv = *policyVersion
	}
	res, err := t.exec(`UPDATE governance_proposals SET status = 'adopted', adopted_policy_version = ?, closed_at = ?, updated_at = ?
		WHERE network_id = ? AND id = ? AND status = 'approved_for_adoption'`,
		pv, ms(at), ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) WithdrawGovernanceProposal(netID, id string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE governance_proposals SET status = 'withdrawn', closed_at = ?, updated_at = ?
		WHERE network_id = ? AND id = ? AND status IN ('submitted','under_review','objection_period')`,
		ms(at), ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) ExpireGovernanceProposal(netID, id string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE governance_proposals SET status = 'expired', closed_at = ?, updated_at = ?
		WHERE network_id = ? AND id = ? AND status IN ('submitted','under_review','objection_period')`,
		ms(at), ms(at), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) ExpiredOpenGovernanceProposals(now time.Time, afterID string, limit int) ([]*domain.GovernanceProposal, error) {
	// Objection period extends due time to at least objection_ends_at + 7 days (domain.GovernanceFinalizeWindow).
	return t.listGovernanceProposals(`SELECT `+gpCols+` FROM governance_proposals
		WHERE id > ? AND (
			(status IN ('submitted','under_review') AND expires_at <= ?)
			OR (status = 'objection_period' AND MAX(expires_at, objection_ends_at + 604800000) <= ?)
		)
		ORDER BY id ASC LIMIT ?`, afterID, ms(now), ms(now), limitOf(limit))
}

func (t *txImpl) InsertProposalReview(r *domain.GovernanceProposalReview) error {
	_, err := t.exec(`INSERT INTO governance_proposal_reviews(id,proposal_id,network_id,reviewer_member_id,recommendation,rationale,conflict_attested,created_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		r.ID, r.ProposalID, r.NetworkID, r.ReviewerMemberID, string(r.Recommendation), r.Rationale, b2i(r.ConflictAttested), ms(r.CreatedAt))
	return err
}

func (t *txImpl) ListProposalReviews(netID, proposalID string) ([]*domain.GovernanceProposalReview, error) {
	rows, err := t.query(`SELECT id,proposal_id,network_id,reviewer_member_id,recommendation,rationale,conflict_attested,created_at
		FROM governance_proposal_reviews WHERE network_id = ? AND proposal_id = ? ORDER BY created_at ASC, id ASC`, netID, proposalID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.GovernanceProposalReview
	for rows.Next() {
		var r domain.GovernanceProposalReview
		var rec string
		var attested int
		var created int64
		if err := rows.Scan(&r.ID, &r.ProposalID, &r.NetworkID, &r.ReviewerMemberID, &rec, &r.Rationale, &attested, &created); err != nil {
			return nil, err
		}
		r.Recommendation = domain.ProposalRecommendation(rec)
		r.ConflictAttested = attested != 0
		r.CreatedAt = fromMS(created)
		out = append(out, &r)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) InsertProposalObjection(o *domain.GovernanceProposalObjection) error {
	_, err := t.exec(`INSERT INTO governance_proposal_objections(id,proposal_id,network_id,member_id,reason,created_at)
		VALUES (?,?,?,?,?,?)`, o.ID, o.ProposalID, o.NetworkID, o.MemberID, o.Reason, ms(o.CreatedAt))
	return err
}

func (t *txImpl) ListProposalObjections(netID, proposalID string) ([]*domain.GovernanceProposalObjection, error) {
	rows, err := t.query(`SELECT id,proposal_id,network_id,member_id,reason,created_at
		FROM governance_proposal_objections WHERE network_id = ? AND proposal_id = ? ORDER BY created_at ASC, id ASC`, netID, proposalID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.GovernanceProposalObjection
	for rows.Next() {
		var o domain.GovernanceProposalObjection
		var created int64
		if err := rows.Scan(&o.ID, &o.ProposalID, &o.NetworkID, &o.MemberID, &o.Reason, &created); err != nil {
			return nil, err
		}
		o.CreatedAt = fromMS(created)
		out = append(out, &o)
	}
	return out, mapErr(rows.Err())
}

// ---- Reviewer conflict-of-interest self-recusal ----

func (t *txImpl) InsertReviewerRecusal(r *domain.ReviewerRecusal) error {
	_, err := t.exec(`INSERT INTO reviewer_recusals(id,network_id,member_id,target_type,target_id,reason,created_at)
		VALUES (?,?,?,?,?,?,?)`, r.ID, r.NetworkID, r.MemberID, string(r.TargetType), r.TargetID, r.Reason, ms(r.CreatedAt))
	return err
}

func (t *txImpl) IsReviewerRecused(netID, memberID string, targetType domain.RecusalTargetType, targetID string) (bool, error) {
	var one int
	err := t.row(`SELECT 1 FROM reviewer_recusals WHERE network_id = ? AND member_id = ? AND target_type = ? AND target_id = ? LIMIT 1`,
		netID, memberID, string(targetType), targetID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapErr(err)
	}
	return true, nil
}

func (t *txImpl) ListReviewerRecusals(netID string, targetType domain.RecusalTargetType, targetID string) ([]*domain.ReviewerRecusal, error) {
	q, args := `SELECT id,network_id,member_id,target_type,target_id,reason,created_at FROM reviewer_recusals WHERE network_id = ?`, []any{netID}
	if targetType != "" {
		q += ` AND target_type = ?`
		args = append(args, string(targetType))
	}
	if targetID != "" {
		q += ` AND target_id = ?`
		args = append(args, targetID)
	}
	rows, err := t.query(q+` ORDER BY created_at ASC, id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.ReviewerRecusal
	for rows.Next() {
		var r domain.ReviewerRecusal
		var tt string
		var created int64
		if err := rows.Scan(&r.ID, &r.NetworkID, &r.MemberID, &tt, &r.TargetID, &r.Reason, &created); err != nil {
			return nil, err
		}
		r.TargetType = domain.RecusalTargetType(tt)
		r.CreatedAt = fromMS(created)
		out = append(out, &r)
	}
	return out, mapErr(rows.Err())
}

// ---- Community-nominated reviewers ----

const rnCols = `id,network_id,nominee_member_id,nominator_member_id,rationale,status,
	objection_ends_at,responded_at,COALESCE(confirmed_by,''),confirmed_at,COALESCE(role_assignment_id,''),created_at`

func scanReviewerNomination(r rowScanner) (*domain.ReviewerNomination, error) {
	var n domain.ReviewerNomination
	var status string
	var objEnds, responded, confirmed sql.NullInt64
	var created int64
	if err := r.Scan(&n.ID, &n.NetworkID, &n.NomineeMemberID, &n.NominatorMemberID, &n.Rationale, &status,
		&objEnds, &responded, &n.ConfirmedBy, &confirmed, &n.RoleAssignmentID, &created); err != nil {
		return nil, err
	}
	n.Status = domain.ReviewerNominationStatus(status)
	n.ObjectionEndsAt = ptrTime(objEnds)
	n.RespondedAt = ptrTime(responded)
	n.ConfirmedAt = ptrTime(confirmed)
	n.CreatedAt = fromMS(created)
	return &n, nil
}

func (t *txImpl) InsertReviewerNomination(n *domain.ReviewerNomination) error {
	_, err := t.exec(`INSERT INTO reviewer_nominations(id,network_id,nominee_member_id,nominator_member_id,rationale,status,created_at)
		VALUES (?,?,?,?,?,?,?)`, n.ID, n.NetworkID, n.NomineeMemberID, n.NominatorMemberID, n.Rationale, string(n.Status), ms(n.CreatedAt))
	return err
}

func (t *txImpl) GetReviewerNomination(netID, id string) (*domain.ReviewerNomination, error) {
	n, err := scanReviewerNomination(t.row(`SELECT `+rnCols+` FROM reviewer_nominations WHERE network_id = ? AND id = ?`, netID, id))
	return n, notFound(err, "reviewer nomination")
}

func (t *txImpl) ListReviewerNominations(netID, afterID string, limit int) ([]*domain.ReviewerNomination, error) {
	q, args := `SELECT `+rnCols+` FROM reviewer_nominations WHERE network_id = ?`, []any{netID}
	if afterID != "" {
		q += ` AND id < ?`
		args = append(args, afterID)
	}
	rows, err := t.query(q+` ORDER BY id DESC LIMIT ?`, append(args, limitOf(limit))...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.ReviewerNomination
	for rows.Next() {
		n, err := scanReviewerNomination(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) AcceptReviewerNomination(netID, id string, respondedAt, objectionEndsAt time.Time) (bool, error) {
	res, err := t.exec(`UPDATE reviewer_nominations SET status = 'objection_period', responded_at = ?, objection_ends_at = ?
		WHERE network_id = ? AND id = ? AND status = 'pending'`,
		ms(respondedAt), ms(objectionEndsAt), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) DeclineReviewerNomination(netID, id string, respondedAt time.Time) (bool, error) {
	res, err := t.exec(`UPDATE reviewer_nominations SET status = 'declined', responded_at = ?
		WHERE network_id = ? AND id = ? AND status = 'pending'`,
		ms(respondedAt), netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) MarkReviewerNominationObjected(netID, id string) (bool, error) {
	res, err := t.exec(`UPDATE reviewer_nominations SET status = 'objected'
		WHERE network_id = ? AND id = ? AND status = 'objection_period'`, netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) ConfirmReviewerNomination(netID, id, confirmedBy, roleAssignmentID string, confirmedAt time.Time) (bool, error) {
	res, err := t.exec(`UPDATE reviewer_nominations SET status = 'confirmed', confirmed_by = ?, confirmed_at = ?, role_assignment_id = ?
		WHERE network_id = ? AND id = ? AND status = 'objection_period'`,
		confirmedBy, ms(confirmedAt), roleAssignmentID, netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) InsertReviewerNominationObjection(o *domain.ReviewerNominationObjection) error {
	_, err := t.exec(`INSERT INTO reviewer_nomination_objections(id,nomination_id,network_id,member_id,reason,created_at)
		VALUES (?,?,?,?,?,?)`, o.ID, o.NominationID, o.NetworkID, o.MemberID, o.Reason, ms(o.CreatedAt))
	return err
}

func (t *txImpl) ListReviewerNominationObjections(netID, nominationID string) ([]*domain.ReviewerNominationObjection, error) {
	rows, err := t.query(`SELECT id,nomination_id,network_id,member_id,reason,created_at
		FROM reviewer_nomination_objections WHERE network_id = ? AND nomination_id = ? ORDER BY created_at ASC, id ASC`, netID, nominationID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.ReviewerNominationObjection
	for rows.Next() {
		var o domain.ReviewerNominationObjection
		var created int64
		if err := rows.Scan(&o.ID, &o.NominationID, &o.NetworkID, &o.MemberID, &o.Reason, &created); err != nil {
			return nil, err
		}
		o.CreatedAt = fromMS(created)
		out = append(out, &o)
	}
	return out, mapErr(rows.Err())
}
