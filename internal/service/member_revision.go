package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// MemberRevision identifies the administrator-visible membership snapshot.
// It is shared by HTTP ETags and conditional commands inside the write unit.
func MemberRevision(m *domain.Member) string {
	roles := slices.Clone(m.Roles)
	slices.Sort(roles)
	parts := []string{"member-v1", m.NetworkID, m.ID, m.DisplayName, string(m.Status),
		m.JoinMethod, strconv.FormatBool(m.DefaultFlag), m.JoinedAt.UTC().Format(time.RFC3339Nano), ""}
	if m.DepartedAt != nil {
		parts[len(parts)-1] = m.DepartedAt.UTC().Format(time.RFC3339Nano)
	}
	for _, role := range roles {
		parts = append(parts, string(role))
	}
	// A string slice always has a JSON representation; encoding preserves
	// field boundaries even when a display name contains punctuation.
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// MembershipUpdate carries an optional optimistic concurrency precondition.
// Empty ExpectedRevision preserves existing unconditional web/service commands.
type MembershipUpdate struct {
	MemberID         string
	Reason           string
	ExpectedRevision string `json:"-"`
}

// ErrMemberChanged means the membership changed before the write unit began.
var ErrMemberChanged = errors.New("membership changed since it was read")

func checkMemberRevision(m *domain.Member, expected string) error {
	if expected != "" && expected != MemberRevision(m) {
		return ErrMemberChanged
	}
	return nil
}
