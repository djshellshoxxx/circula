package api

import (
	"bytes"
	"encoding/json"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// changePassword changes the caller's password (AUTH-03, SEC-003, API-067a). It
// needs a browser session (route flag cookieOnly): a stolen API token must not
// be able to take the account over. Every session of the person is revoked,
// including the caller's. API tokens are revoked too unless the body carries
// "revoke_tokens": false.
func (s *server) changePassword(c *reqCtx) error {
	var in struct {
		CurrentPassword string          `json:"current_password"`
		NewPassword     string          `json:"new_password"`
		RevokeTokens    json.RawMessage `json:"revoke_tokens"`
	}
	if err := c.decode(&in); err != nil {
		return err
	}
	// The field is optional (default true) but, when present, strictly a JSON
	// boolean: null, strings and numbers are validation errors, not truthy.
	revoke := true
	if in.RevokeTokens != nil {
		switch string(bytes.TrimSpace(in.RevokeTokens)) {
		case "true":
		case "false":
			revoke = false
		default:
			return validation("revoke_tokens", "invalid-type", "must be true or false")
		}
	}
	if ok, retry := s.pwFail.allow("pw:"+c.actor.PersonID, 5); !ok {
		return rateLimited(retry)
	}
	_, err := s.svc.ChangePasswordWith(c.r.Context(), c.actor, service.PasswordChange{
		Current: in.CurrentPassword, New: in.NewPassword, KeepTokens: !revoke})
	switch domain.CodeOf(err) {
	case "":
		c.w.WriteHeader(204)
		return nil
	case domain.CodeUnauthenticated:
		// A wrong current password is a field error, not a lost session.
		return validation("current_password", "incorrect", "the current password is not correct")
	}
	if de, isDomain := err.(*domain.Error); isDomain && de.Code == domain.CodeValidation {
		for i := range de.Fields {
			if de.Fields[i].Field == "password" {
				de.Fields[i].Field = "new_password"
			}
		}
	}
	return err
}
