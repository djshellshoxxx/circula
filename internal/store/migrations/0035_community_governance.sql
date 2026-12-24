-- 0035_community_governance: GOV-006/GOV-016 policy objections, non-binding
-- community governance proposals, conflict-of-interest self-recusals, and
-- optional community-nominated reviewers. Forward-only, zero destructive SQL,
-- Unix millisecond INTEGER timestamps, and append-only/protected triggers.

CREATE TABLE policy_objections (
  id             TEXT PRIMARY KEY,
  network_id     TEXT NOT NULL REFERENCES networks(id),
  policy_version INTEGER NOT NULL,
  member_id      TEXT NOT NULL,
  reason         TEXT NOT NULL CHECK (length(trim(reason)) > 0 AND length(reason) <= 500),
  status         TEXT NOT NULL DEFAULT 'recorded' CHECK (status IN ('recorded','withdrawn')),
  admin_response TEXT NOT NULL DEFAULT '' CHECK (length(admin_response) <= 500),
  responded_by   TEXT,
  responded_at   INTEGER,
  created_at     INTEGER NOT NULL,
  withdrawn_at   INTEGER,
  FOREIGN KEY (network_id, policy_version) REFERENCES network_policies(network_id, version),
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, responded_by) REFERENCES members(network_id, id),
  CHECK ((status = 'recorded' AND withdrawn_at IS NULL) OR (status = 'withdrawn' AND withdrawn_at IS NOT NULL)),
  CHECK ((responded_at IS NULL AND responded_by IS NULL AND admin_response = '')
      OR (responded_at IS NOT NULL AND responded_by IS NOT NULL AND length(trim(admin_response)) > 0))
);
CREATE UNIQUE INDEX policy_objections_active_unique
  ON policy_objections(network_id, policy_version, member_id) WHERE status = 'recorded';
CREATE INDEX policy_objections_net_ver ON policy_objections(network_id, policy_version, id);

CREATE TRIGGER policy_objections_no_delete BEFORE DELETE ON policy_objections
BEGIN SELECT RAISE(ABORT, 'policy_objections are append-only'); END;

CREATE TRIGGER policy_objections_no_replace BEFORE INSERT ON policy_objections
WHEN EXISTS (SELECT 1 FROM policy_objections WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: policy_objections.id (immutable objection)'); END;

CREATE TRIGGER policy_objections_insert_recorded BEFORE INSERT ON policy_objections
WHEN NEW.status <> 'recorded' OR NEW.responded_at IS NOT NULL OR NEW.withdrawn_at IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'a policy objection starts as recorded without a response'); END;

CREATE TRIGGER policy_objections_protect BEFORE UPDATE ON policy_objections
WHEN NEW.id <> OLD.id OR NEW.network_id <> OLD.network_id OR NEW.policy_version <> OLD.policy_version
  OR NEW.member_id <> OLD.member_id OR NEW.reason <> OLD.reason OR NEW.created_at <> OLD.created_at
  OR (OLD.status = 'withdrawn' AND NEW.status <> 'withdrawn')
  OR (OLD.status = 'withdrawn' AND NEW.withdrawn_at IS NOT OLD.withdrawn_at)
  OR (OLD.responded_at IS NOT NULL AND (
        NEW.responded_at IS NOT OLD.responded_at
     OR NEW.responded_by IS NOT OLD.responded_by
     OR NEW.admin_response <> OLD.admin_response))
BEGIN SELECT RAISE(ABORT, 'policy_objections are immutable except withdrawal and one admin response'); END;

CREATE TABLE governance_proposals (
  id                     TEXT PRIMARY KEY,
  network_id             TEXT NOT NULL REFERENCES networks(id),
  author_member_id       TEXT NOT NULL,
  category               TEXT NOT NULL CHECK (category IN ('policy_change','community_rule','reviewer_nomination','operational_change')),
  title                  TEXT NOT NULL CHECK (length(trim(title)) > 0 AND length(title) <= 120),
  body                   TEXT NOT NULL CHECK (length(trim(body)) > 0 AND length(body) <= 2000),
  rationale              TEXT NOT NULL CHECK (length(trim(rationale)) > 0 AND length(rationale) <= 500),
  status                 TEXT NOT NULL DEFAULT 'submitted'
                         CHECK (status IN ('submitted','under_review','objection_period','approved_for_adoption','adopted','declined','withdrawn','expired')),
  review_notes           TEXT NOT NULL DEFAULT '' CHECK (length(review_notes) <= 2000),
  decision_rationale     TEXT NOT NULL DEFAULT '' CHECK (length(decision_rationale) <= 2000),
  adopted_policy_version INTEGER,
  objection_ends_at      INTEGER,
  expires_at             INTEGER NOT NULL,
  created_at             INTEGER NOT NULL,
  updated_at             INTEGER NOT NULL,
  closed_at              INTEGER,
  FOREIGN KEY (network_id, author_member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, adopted_policy_version) REFERENCES network_policies(network_id, version),
  CHECK (expires_at > created_at),
  CHECK (updated_at >= created_at),
  CHECK (status <> 'objection_period' OR objection_ends_at IS NOT NULL),
  CHECK (status NOT IN ('adopted','declined','withdrawn','expired') OR closed_at IS NOT NULL),
  CHECK (status NOT IN ('submitted','under_review','objection_period','approved_for_adoption') OR closed_at IS NULL)
);
CREATE INDEX governance_proposals_net ON governance_proposals(network_id, id);
CREATE INDEX governance_proposals_open_expiry ON governance_proposals(expires_at, id)
  WHERE status IN ('submitted','under_review','objection_period');

CREATE TRIGGER governance_proposals_no_delete BEFORE DELETE ON governance_proposals
BEGIN SELECT RAISE(ABORT, 'governance_proposals are append-only'); END;

CREATE TRIGGER governance_proposals_no_replace BEFORE INSERT ON governance_proposals
WHEN EXISTS (SELECT 1 FROM governance_proposals WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: governance_proposals.id (immutable proposal)'); END;

CREATE TRIGGER governance_proposals_insert_submitted BEFORE INSERT ON governance_proposals
WHEN NEW.status <> 'submitted' OR NEW.objection_ends_at IS NOT NULL
  OR NEW.adopted_policy_version IS NOT NULL OR NEW.closed_at IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'a governance proposal starts as submitted'); END;

CREATE TRIGGER governance_proposals_transition BEFORE UPDATE ON governance_proposals
WHEN NEW.id <> OLD.id OR NEW.network_id <> OLD.network_id OR NEW.author_member_id <> OLD.author_member_id
  OR NEW.category <> OLD.category OR NEW.title <> OLD.title OR NEW.body <> OLD.body
  OR NEW.rationale <> OLD.rationale OR NEW.created_at <> OLD.created_at OR NEW.expires_at <> OLD.expires_at
  OR NOT ((OLD.status = 'submitted' AND NEW.status IN ('under_review','withdrawn','expired'))
       OR (OLD.status = 'under_review' AND NEW.status IN ('under_review','objection_period','withdrawn','expired'))
       OR (OLD.status = 'objection_period' AND NEW.status IN ('approved_for_adoption','declined','withdrawn','expired'))
       OR (OLD.status = 'approved_for_adoption' AND NEW.status = 'adopted'))
  OR (OLD.objection_ends_at IS NOT NULL AND NEW.objection_ends_at IS NOT OLD.objection_ends_at)
  OR (OLD.adopted_policy_version IS NOT NULL AND NEW.adopted_policy_version IS NOT OLD.adopted_policy_version)
  OR (OLD.decision_rationale <> '' AND NEW.decision_rationale <> OLD.decision_rationale)
  OR (OLD.status = 'objection_period' AND NEW.status IN ('approved_for_adoption','declined')
      AND (NEW.updated_at < OLD.objection_ends_at OR length(trim(NEW.decision_rationale)) = 0))
BEGIN SELECT RAISE(ABORT, 'governance proposal transition is invalid or alters immutable fields'); END;

CREATE TABLE governance_proposal_reviews (
  id                 TEXT PRIMARY KEY,
  proposal_id        TEXT NOT NULL REFERENCES governance_proposals(id),
  network_id         TEXT NOT NULL REFERENCES networks(id),
  reviewer_member_id TEXT NOT NULL,
  recommendation     TEXT NOT NULL CHECK (recommendation IN ('support','concern','object')),
  rationale          TEXT NOT NULL CHECK (length(trim(rationale)) > 0 AND length(rationale) <= 2000),
  conflict_attested  INTEGER NOT NULL CHECK (conflict_attested = 1),
  created_at         INTEGER NOT NULL,
  UNIQUE (proposal_id, reviewer_member_id),
  FOREIGN KEY (network_id, reviewer_member_id) REFERENCES members(network_id, id)
);
CREATE INDEX governance_proposal_reviews_prop ON governance_proposal_reviews(network_id, proposal_id, id);

CREATE TRIGGER governance_proposal_reviews_no_replace BEFORE INSERT ON governance_proposal_reviews
WHEN EXISTS (SELECT 1 FROM governance_proposal_reviews WHERE id = NEW.id
  OR (proposal_id = NEW.proposal_id AND reviewer_member_id = NEW.reviewer_member_id))
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: governance_proposal_reviews (append-only)'); END;

CREATE TRIGGER governance_proposal_reviews_no_update BEFORE UPDATE ON governance_proposal_reviews
BEGIN SELECT RAISE(ABORT, 'governance_proposal_reviews are append-only'); END;

CREATE TRIGGER governance_proposal_reviews_no_delete BEFORE DELETE ON governance_proposal_reviews
BEGIN SELECT RAISE(ABORT, 'governance_proposal_reviews are append-only'); END;

CREATE TABLE governance_proposal_objections (
  id          TEXT PRIMARY KEY,
  proposal_id TEXT NOT NULL REFERENCES governance_proposals(id),
  network_id  TEXT NOT NULL REFERENCES networks(id),
  member_id   TEXT NOT NULL,
  reason      TEXT NOT NULL CHECK (length(trim(reason)) > 0 AND length(reason) <= 500),
  created_at  INTEGER NOT NULL,
  UNIQUE (proposal_id, member_id),
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id)
);
CREATE INDEX governance_proposal_objections_prop ON governance_proposal_objections(network_id, proposal_id, id);

CREATE TRIGGER governance_proposal_objections_no_replace BEFORE INSERT ON governance_proposal_objections
WHEN EXISTS (SELECT 1 FROM governance_proposal_objections WHERE id = NEW.id
  OR (proposal_id = NEW.proposal_id AND member_id = NEW.member_id))
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: governance_proposal_objections (append-only)'); END;

CREATE TRIGGER governance_proposal_objections_no_update BEFORE UPDATE ON governance_proposal_objections
BEGIN SELECT RAISE(ABORT, 'governance_proposal_objections are append-only'); END;

CREATE TRIGGER governance_proposal_objections_no_delete BEFORE DELETE ON governance_proposal_objections
BEGIN SELECT RAISE(ABORT, 'governance_proposal_objections are append-only'); END;

CREATE TABLE reviewer_recusals (
  id          TEXT PRIMARY KEY,
  network_id  TEXT NOT NULL REFERENCES networks(id),
  member_id   TEXT NOT NULL,
  target_type TEXT NOT NULL CHECK (target_type IN ('dispute','challenge','governance_proposal')),
  target_id   TEXT NOT NULL CHECK (length(trim(target_id)) > 0),
  reason      TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 500),
  created_at  INTEGER NOT NULL,
  UNIQUE (network_id, member_id, target_type, target_id),
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id)
);
CREATE INDEX reviewer_recusals_target ON reviewer_recusals(network_id, target_type, target_id);

CREATE TRIGGER reviewer_recusals_no_replace BEFORE INSERT ON reviewer_recusals
WHEN EXISTS (SELECT 1 FROM reviewer_recusals WHERE id = NEW.id
  OR (network_id = NEW.network_id AND member_id = NEW.member_id
      AND target_type = NEW.target_type AND target_id = NEW.target_id))
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: reviewer_recusals (append-only)'); END;

CREATE TRIGGER reviewer_recusals_no_update BEFORE UPDATE ON reviewer_recusals
BEGIN SELECT RAISE(ABORT, 'reviewer_recusals are append-only'); END;

CREATE TRIGGER reviewer_recusals_no_delete BEFORE DELETE ON reviewer_recusals
BEGIN SELECT RAISE(ABORT, 'reviewer_recusals are append-only'); END;

CREATE TABLE reviewer_nominations (
  id                  TEXT PRIMARY KEY,
  network_id          TEXT NOT NULL REFERENCES networks(id),
  nominee_member_id   TEXT NOT NULL,
  nominator_member_id TEXT NOT NULL,
  rationale           TEXT NOT NULL CHECK (length(trim(rationale)) > 0 AND length(rationale) <= 500),
  status              TEXT NOT NULL DEFAULT 'pending'
                      CHECK (status IN ('pending','objection_period','objected','confirmed','declined')),
  objection_ends_at   INTEGER,
  responded_at        INTEGER,
  confirmed_by        TEXT,
  confirmed_at        INTEGER,
  role_assignment_id  TEXT REFERENCES role_assignments(id),
  created_at          INTEGER NOT NULL,
  CHECK (nominee_member_id <> nominator_member_id),
  CHECK (status <> 'objection_period' OR (responded_at IS NOT NULL AND objection_ends_at = responded_at + 172800000)),
  CHECK (status <> 'declined' OR (responded_at IS NOT NULL AND objection_ends_at IS NULL AND role_assignment_id IS NULL)),
  CHECK (status <> 'objected' OR (responded_at IS NOT NULL AND objection_ends_at IS NOT NULL AND role_assignment_id IS NULL)),
  CHECK (status <> 'confirmed' OR (confirmed_by IS NOT NULL AND confirmed_at IS NOT NULL AND role_assignment_id IS NOT NULL
         AND objection_ends_at IS NOT NULL AND confirmed_at >= objection_ends_at)),
  FOREIGN KEY (network_id, nominee_member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, nominator_member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, confirmed_by) REFERENCES members(network_id, id)
);
CREATE UNIQUE INDEX reviewer_nominations_open_nominee
  ON reviewer_nominations(network_id, nominee_member_id) WHERE status IN ('pending','objection_period');
CREATE UNIQUE INDEX reviewer_nominations_role
  ON reviewer_nominations(role_assignment_id) WHERE role_assignment_id IS NOT NULL;
CREATE INDEX reviewer_nominations_net ON reviewer_nominations(network_id, id);

CREATE TRIGGER reviewer_nominations_no_delete BEFORE DELETE ON reviewer_nominations
BEGIN SELECT RAISE(ABORT, 'reviewer_nominations are append-only'); END;

CREATE TRIGGER reviewer_nominations_no_replace BEFORE INSERT ON reviewer_nominations
WHEN EXISTS (SELECT 1 FROM reviewer_nominations WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: reviewer_nominations.id (immutable nomination)'); END;

CREATE TRIGGER reviewer_nominations_insert_pending BEFORE INSERT ON reviewer_nominations
WHEN NEW.status <> 'pending' OR NEW.objection_ends_at IS NOT NULL OR NEW.responded_at IS NOT NULL
  OR NEW.confirmed_by IS NOT NULL OR NEW.confirmed_at IS NOT NULL OR NEW.role_assignment_id IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'a reviewer nomination starts as pending'); END;

CREATE TRIGGER reviewer_nominations_transition BEFORE UPDATE ON reviewer_nominations
WHEN NEW.id <> OLD.id OR NEW.network_id <> OLD.network_id OR NEW.nominee_member_id <> OLD.nominee_member_id
  OR NEW.nominator_member_id <> OLD.nominator_member_id OR NEW.rationale <> OLD.rationale
  OR NEW.created_at <> OLD.created_at
  OR NOT ((OLD.status = 'pending' AND NEW.status IN ('objection_period','declined'))
       OR (OLD.status = 'objection_period' AND NEW.status IN ('objected','confirmed')))
  OR (OLD.responded_at IS NOT NULL AND NEW.responded_at IS NOT OLD.responded_at)
  OR (OLD.objection_ends_at IS NOT NULL AND NEW.objection_ends_at IS NOT OLD.objection_ends_at)
BEGIN SELECT RAISE(ABORT, 'reviewer nomination transition is invalid or alters immutable fields'); END;

CREATE TRIGGER reviewer_nominations_confirmed_role BEFORE UPDATE ON reviewer_nominations
WHEN NEW.status = 'confirmed' AND NOT EXISTS (
  SELECT 1 FROM role_assignments r WHERE r.id = NEW.role_assignment_id AND r.network_id = NEW.network_id
    AND r.member_id = NEW.nominee_member_id AND r.role = 'reviewer' AND r.revoked_at IS NULL)
BEGIN SELECT RAISE(ABORT, 'a confirmed reviewer nomination must name the nominee''s live reviewer role assignment'); END;

CREATE TABLE reviewer_nomination_objections (
  id            TEXT PRIMARY KEY,
  nomination_id TEXT NOT NULL REFERENCES reviewer_nominations(id),
  network_id    TEXT NOT NULL REFERENCES networks(id),
  member_id     TEXT NOT NULL,
  reason        TEXT NOT NULL CHECK (length(trim(reason)) > 0 AND length(reason) <= 500),
  created_at    INTEGER NOT NULL,
  UNIQUE (nomination_id, member_id),
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id)
);
CREATE INDEX reviewer_nomination_objections_nom ON reviewer_nomination_objections(network_id, nomination_id, id);

CREATE TRIGGER reviewer_nomination_objections_no_replace BEFORE INSERT ON reviewer_nomination_objections
WHEN EXISTS (SELECT 1 FROM reviewer_nomination_objections WHERE id = NEW.id
  OR (nomination_id = NEW.nomination_id AND member_id = NEW.member_id))
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: reviewer_nomination_objections (append-only)'); END;

CREATE TRIGGER reviewer_nomination_objections_no_update BEFORE UPDATE ON reviewer_nomination_objections
BEGIN SELECT RAISE(ABORT, 'reviewer_nomination_objections are append-only'); END;

CREATE TRIGGER reviewer_nomination_objections_no_delete BEFORE DELETE ON reviewer_nomination_objections
BEGIN SELECT RAISE(ABORT, 'reviewer_nomination_objections are append-only'); END;
