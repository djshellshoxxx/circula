package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"strings"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Technical two-person rule for break-glass (DEC-014, addenda/SEC-013
// decisions 17 to 20). Operator A opens a pending session and receives a
// single-use confirmation code, which A hands to the named operator B out of
// band. B confirms with B's own password and the code. Until then the session
// grants nothing: LiveBreakGlass, and so every operator gate, ignores it.

// ConfirmBreakGlassInput confirms a pending session as its named second operator.
type ConfirmBreakGlassInput struct {
	SessionID string
	Operator  string // registered name of the confirming operator
	Password  string // that operator's own password
	Code      string // the single-use code printed to the opener
}

// breakGlassCodeBytes gives 120 random bits: 24 base32 characters.
const breakGlassCodeBytes = 15

// maxBreakGlassCode bounds the typed code before it is normalised and hashed.
const maxBreakGlassCode = 128

var breakGlassCodeEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newBreakGlassCode returns a fresh code in groups of four (ABCD-EFGH-...).
func newBreakGlassCode() (string, error) {
	b := make([]byte, breakGlassCodeBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	raw := breakGlassCodeEncoding.EncodeToString(b)
	groups := make([]string, 0, len(raw)/4)
	for i := 0; i < len(raw); i += 4 {
		groups = append(groups, raw[i:min(i+4, len(raw))])
	}
	return strings.Join(groups, "-"), nil
}

// normalizeBreakGlassCode drops separators and case, so a code read aloud and
// typed as "abcd efgh ..." still matches.
func normalizeBreakGlassCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\t", "").Replace(strings.TrimSpace(code)))
}

// breakGlassCodeHash binds the code to its session: the same code presented
// for another session never matches. Only this hash is stored.
func breakGlassCodeHash(sessionID, code string) string {
	sum := sha256.Sum256([]byte("circula/break-glass-confirm/v1\x00" + sessionID + "\x00" + normalizeBreakGlassCode(code)))
	return hex.EncodeToString(sum[:])
}

// breakGlassCodeMatches compares in constant time.
func breakGlassCodeMatches(stored, sessionID, code string) bool {
	got := breakGlassCodeHash(sessionID, code)
	return subtle.ConstantTimeCompare([]byte(got), []byte(stored)) == 1
}

// refuseConfirm builds the confirm_refused audit entry: a reason code and
// registered operator ids, never a password, a code or an unmatched name.
func refuseConfirmEntry(sessionID, why string, operatorIDs []string) auditEntry {
	return auditEntry{Action: domain.ActBreakGlassConfirmRefused, TargetType: "break_glass", TargetID: sessionID,
		After: map[string]any{"reason": why, "operators": operatorIDs}}
}

// ConfirmBreakGlass makes a pending session live (decision 18). The caller
// must be the second operator named when the session was opened, not its
// opener, both still active, within the confirmation window, with the
// session's code. Every refusal is audited and changes nothing else. Of
// concurrent confirmations exactly one succeeds. Operator CLI only.
func (s *Service) ConfirmBreakGlass(ctx context.Context, actor domain.Actor, in ConfirmBreakGlassInput) (*domain.BreakGlassSession, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(in.SessionID)
	if err := boundedText("session", sessionID, 64); err != nil || sessionID == "" {
		return nil, domain.Invalid("session", "required, at most 64 characters")
	}
	if c := utf8.RuneCountInString(in.Code); c == 0 || c > maxBreakGlassCode {
		return nil, domain.Invalid("code", "the confirmation code from the operator who opened the session is required")
	}
	res, err := s.authenticateOperators(ctx, OperatorCredential{Name: in.Operator, Password: in.Password})
	if err != nil {
		return nil, err
	}
	// The audit record names the session only once it is known to exist.
	knownSession := func(tx store.Tx) (string, string) {
		b, err := tx.GetBreakGlass(sessionID)
		if err != nil {
			return "", ""
		}
		return b.NetworkID, b.ID
	}
	if !res[0].ok {
		var netID, target string
		_ = s.view(ctx, func(tx store.Tx) error { netID, target = knownSession(tx); return nil })
		return nil, s.recordRefusal(ctx, actor, netID, refuseConfirmEntry(target, "authentication_failed", knownOperatorIDs(res)), errOperatorAuth)
	}
	op := res[0].op
	var out *domain.BreakGlassSession
	var refused error
	err = s.update(ctx, func(tx store.Tx) error {
		refused = nil
		if _, err := s.closeExpired(tx, actor, 100); err != nil {
			return err
		}
		refuse := func(netID, target, why string, e error) error {
			refused = e
			entry := refuseConfirmEntry(target, why, []string{op.ID})
			if netID == "" {
				return s.auditOperatorPlatform(tx, actor, entry)
			}
			return s.auditBreakGlass(tx, actor, netID, entry)
		}
		b, err := tx.GetBreakGlass(sessionID)
		if err != nil {
			return refuse("", "", "unknown_session", domain.NotFound("break-glass session"))
		}
		req, err := tx.GetBreakGlassRequest(b.ID)
		if err != nil {
			return refuse(b.NetworkID, b.ID, "no_request",
				domain.InvalidState("this session was opened before the two-person rule and cannot be confirmed"))
		}
		now := s.now()
		switch {
		case b.ClosedAt != nil:
			return refuse(b.NetworkID, b.ID, "closed", domain.InvalidState("break-glass session is already %s", b.Status(now)))
		case b.ConfirmedAt != nil:
			return refuse(b.NetworkID, b.ID, "already_confirmed", domain.InvalidState("break-glass session is already confirmed"))
		case !now.Before(req.ConfirmBy) || !now.Before(b.ExpiresAt):
			return refuse(b.NetworkID, b.ID, "window_passed", domain.InvalidState("the confirmation window of this session has passed"))
		case op.ID == req.OperatorID:
			return refuse(b.NetworkID, b.ID, "self_confirm", domain.Forbidden("the operator who opened a break-glass session cannot confirm it"))
		case op.ID != req.SecondOperatorID:
			return refuse(b.NetworkID, b.ID, "not_named_operator", domain.Forbidden("only the second operator named when the session was opened can confirm it"))
		}
		for _, id := range []string{req.SecondOperatorID, req.OperatorID} {
			o, err := tx.GetPlatformOperator(id)
			if err != nil {
				return err
			}
			if !o.Active() {
				why := "operator_disabled"
				if id == req.OperatorID {
					why = "opener_disabled"
				}
				return refuse(b.NetworkID, b.ID, why, domain.Forbidden("platform operator %q is disabled", o.Name))
			}
		}
		if !breakGlassCodeMatches(req.CodeHash, b.ID, in.Code) {
			return refuse(b.NetworkID, b.ID, "wrong_code", domain.Forbidden("the confirmation code does not match this session"))
		}
		ok, err := tx.InsertBreakGlassConfirmation(b.ID, op.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return refuse(b.NetworkID, b.ID, "already_confirmed", domain.InvalidState("break-glass session is already confirmed"))
		}
		if err := s.auditBreakGlass(tx, actor, b.NetworkID, auditEntry{Action: domain.ActBreakGlassConfirmed, TargetType: "break_glass",
			TargetID: b.ID, Before: map[string]any{"status": "pending"},
			After: map[string]any{"status": "open", "second_operator": op.Name, "second_operator_id": op.ID,
				"confirmed_at": now.UnixMilli(), "expires_at": b.ExpiresAt.UnixMilli()}}); err != nil {
			return err
		}
		if out, err = tx.GetBreakGlass(b.ID); err != nil {
			return err
		}
		out.SecondOperator = op.Name
		return s.noticeBreakGlassConfirmed(tx, out)
	})
	if err != nil {
		return nil, err
	}
	if refused != nil {
		return nil, refused
	}
	return out, nil
}
