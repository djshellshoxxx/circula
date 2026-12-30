package sdkbridge

import (
	"errors"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// ProblemTypePrefix is the canonical RFC 9457 problem type URI prefix (CPS-017 §3).
const ProblemTypePrefix = "urn:circula:problem:"

// FieldProblem describes one invalid input field using an RFC 6901 JSON Pointer.
type FieldProblem struct {
	Pointer string `json:"pointer"`
	Code    string `json:"code"`
	Detail  string `json:"detail"`
}

// ProtocolError is the canonical RFC 9457 application/problem+json envelope
// specified by CPS-017 §3 and emitted by internal/api/respond.go.
type ProtocolError struct {
	Type          string         `json:"type"`
	Title         string         `json:"title"`
	Status        int            `json:"status"`
	Detail        string         `json:"detail"`
	Instance      string         `json:"instance"`
	Code          string         `json:"code"`
	RequestID     string         `json:"request_id"`
	Errors        []FieldProblem `json:"errors,omitempty"`
	Blockers      []string       `json:"blockers,omitempty"`
	CurrentStatus string         `json:"current_status,omitempty"`
}

// Error implements the error interface using the canonical wire code and detail.
func (e *ProtocolError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// ErrorCodeSpec documents one entry in the CPS-017 §3.1 error catalog.
type ErrorCodeSpec struct {
	// DomainCode is empty for HTTP-adapter-only or reserved-only wire codes.
	DomainCode domain.Code
	// WireCode is the canonical kebab-case CPS-017 / RFC 9457 error code.
	WireCode string
	// HTTPStatus is the HTTP status code, or 0 for domain-only codes not mapped in /api/v1.
	HTTPStatus int
	// Title is the stable English RFC 9457 title matching internal/api/respond.go.
	Title string
	// Retryable reports whether the request may be retried unchanged (after Retry-After if set).
	Retryable bool
	// RetryAfterSeconds is the recommended Retry-After delay when non-zero.
	RetryAfterSeconds int
	// DomainOnly is true for codes defined in internal/domain without an HTTP mapping.
	DomainOnly bool
	// ReservedOnly is true for spec-reserved codes not emitted by the server as built.
	ReservedOnly bool
	// Notes captures Go-vs-spec parity nuances (e.g., DISC-06, DISC-19 / D-06).
	Notes string
}

// domainErrorSpecs maps all 20 Go domain.Code constants defined across:
//   - internal/domain/errors.go (16 constants)
//   - internal/domain/terms.go (CodeTermsRequired)
//   - internal/domain/audit_dualcontrol.go (CodeApprovalRequired)
//   - internal/domain/audit_recovery.go (CodePasswordChangeRequired)
//   - internal/domain/audit_mfa.go (CodeMFARequired — domain-only, no /api/v1 mapping)
//
// DISC-06 parity note: docs/protocols/INTERFACE-CONTRACT.md §3.1 refers to "19"
// domain.Code values, reflecting the 19 HTTP-mapped codes in
// internal/api/respond.go (codeStatus + internal-error). The 20th constant,
// domain.CodeMFARequired, exists in internal/domain/audit_mfa.go and is listed
// as domain-only in CPS-017 §3.1 until /api/v1 MFA sign-in routes are added.
var domainErrorSpecs = []ErrorCodeSpec{
	{
		DomainCode: domain.CodeKeyRequired,
		WireCode:   "idempotency-key-required",
		HTTPStatus: 400,
		Title:      "Idempotency-Key required",
	},
	{
		DomainCode: domain.CodeUnauthenticated,
		WireCode:   "unauthenticated",
		HTTPStatus: 401,
		Title:      "Authentication required",
	},
	{
		DomainCode: domain.CodeForbidden,
		WireCode:   "forbidden",
		HTTPStatus: 403,
		Title:      "Forbidden",
	},
	{
		DomainCode: domain.CodeApprovalRequired,
		WireCode:   "approval-required",
		HTTPStatus: 403,
		Title:      "Approval required",
		Notes:      "Absent from internal/api/respond.go titles map; falls back to http.StatusText(403) in live HTTP responses.",
	},
	{
		DomainCode: domain.CodePasswordChangeRequired,
		WireCode:   "password-change-required",
		HTTPStatus: 403,
		Title:      "Password change required",
		Notes:      "Absent from internal/api/respond.go titles map; falls back to http.StatusText(403) in live HTTP responses.",
	},
	{
		DomainCode: domain.CodeNotFound,
		WireCode:   "not-found",
		HTTPStatus: 404,
		Title:      "Not found",
		Notes:      "API-017: missing, hidden, cross-network, and malformed IDs collapse to identical opaque 404 responses.",
	},
	{
		DomainCode: domain.CodeInvalidState,
		WireCode:   "invalid-transaction-state",
		HTTPStatus: 409,
		Title:      "Invalid state for this action",
	},
	{
		DomainCode: domain.CodeConflict,
		WireCode:   "conflict",
		HTTPStatus: 409,
		Title:      "Conflict",
	},
	{
		DomainCode: domain.CodeBlocked,
		WireCode:   "blocked",
		HTTPStatus: 409,
		Title:      "Action blocked",
		Notes:      "D-06 / DISC-19: emitted with blockers[] for departure/removal/closure instead of reserved member-has-open-balance.",
	},
	{
		DomainCode: domain.CodeTermsRequired,
		WireCode:   "terms-acceptance-required",
		HTTPStatus: 409,
		Title:      "Terms acceptance required",
		Notes:      "Absent from internal/api/respond.go titles map; falls back to http.StatusText(409) in live HTTP responses.",
	},
	{
		DomainCode: domain.CodeValidation,
		WireCode:   "validation-failed",
		HTTPStatus: 422,
		Title:      "Validation failed",
	},
	{
		DomainCode: domain.CodeInsufficientCredit,
		WireCode:   "insufficient-available-credit",
		HTTPStatus: 422,
		Title:      "Insufficient available credit",
	},
	{
		DomainCode: domain.CodeAmountExceeds,
		WireCode:   "amount-exceeds-policy",
		HTTPStatus: 422,
		Title:      "Amount exceeds policy",
	},
	{
		DomainCode: domain.CodeCounterpartyInact,
		WireCode:   "counterparty-not-active",
		HTTPStatus: 422,
		Title:      "Counterparty not active",
	},
	{
		DomainCode: domain.CodeKeyReused,
		WireCode:   "idempotency-key-reused",
		HTTPStatus: 422,
		Title:      "Idempotency key reused",
	},
	{
		DomainCode: domain.CodeNetworkFrozen,
		WireCode:   "network-frozen",
		HTTPStatus: 423,
		Title:      "Network frozen",
	},
	{
		DomainCode:        domain.CodeRateLimited,
		WireCode:          "rate-limited",
		HTTPStatus:        429,
		Title:             "Rate limit exceeded",
		Retryable:         true,
		RetryAfterSeconds: 60,
		Notes:             "CPS-017 §3.1 marks rate-limited retryable only after Retry-After; domain.IsRetryable returns false for immediate retry.",
	},
	{
		DomainCode: domain.CodeInternal,
		WireCode:   "internal-error",
		HTTPStatus: 500,
		Title:      "Internal error",
		Notes:      "Retryable only when paired with an Idempotency-Key.",
	},
	{
		DomainCode:        domain.CodeUnavailable,
		WireCode:          "unavailable",
		HTTPStatus:        503,
		Title:             "Service unavailable",
		Retryable:         true,
		RetryAfterSeconds: 5,
		Notes:             "Matches domain.IsRetryable(err) == true; no partial state was written.",
	},
	{
		DomainCode: domain.CodeMFARequired,
		WireCode:   "mfa-required",
		HTTPStatus: 0,
		Title:      "MFA required",
		DomainOnly: true,
		Notes:      "DISC-06: 20th domain.Code constant (internal/domain/audit_mfa.go); unmapped in internal/api/respond.go codeStatus because /api/v1 lacks MFA sign-in routes.",
	},
}

// adapterAndReservedSpecs lists the 14 HTTP-adapter error codes plus the 1
// reserved-only code ("member-has-open-balance"), bringing the complete CPS-017
// §3.1 catalog to 35 codes (matching circula-client/src/error.rs).
var adapterAndReservedSpecs = []ErrorCodeSpec{
	{WireCode: "invalid-body", HTTPStatus: 400, Title: "Invalid request body"},
	{WireCode: "invalid-query", HTTPStatus: 400, Title: "Invalid query parameter"},
	{WireCode: "invalid-cursor", HTTPStatus: 400, Title: "Invalid cursor"},
	{WireCode: "credentials-in-query", HTTPStatus: 400, Title: "Credentials in URL"},
	{WireCode: "invalid-header", HTTPStatus: 400, Title: "Invalid request header"},
	{WireCode: "network-required", HTTPStatus: 400, Title: "Network required"},
	{WireCode: "csrf-invalid", HTTPStatus: 403, Title: "CSRF token invalid"},
	{WireCode: "method-not-allowed", HTTPStatus: 405, Title: "Method not allowed"},
	{
		WireCode:          "idempotency-request-in-progress",
		HTTPStatus:        409,
		Title:             "Request in progress",
		Retryable:         true,
		RetryAfterSeconds: 1,
	},
	{WireCode: "precondition-failed", HTTPStatus: 412, Title: "Precondition failed"},
	{WireCode: "payload-too-large", HTTPStatus: 413, Title: "Payload too large"},
	{WireCode: "unsupported-media-type", HTTPStatus: 415, Title: "Unsupported media type"},
	{WireCode: "precondition-required", HTTPStatus: 428, Title: "Precondition required"},
	{WireCode: "not-implemented", HTTPStatus: 501, Title: "Not implemented"},
	{
		WireCode:     "member-has-open-balance",
		HTTPStatus:   409,
		Title:        "Member has open balance",
		ReservedOnly: true,
		Notes:        "DISC-19 / D-06: reserved in CPS-017 §3.1 and internal/api/respond.go titles, not emitted as built (409 blocked is emitted instead).",
	},
}

// fieldPointerRenames matches internal/api/respond.go fieldNames and CPS-017 §3.2 exactly.
var fieldPointerRenames = map[string]string{
	"amount":                 "amount_minor",
	"counterparty_id":        "counterparty_member_id",
	"note":                   "description",
	"price":                  "price_minor",
	"type":                   "kind",
	"rationale":              "reason",
	"default_credit_limit":   "default_credit_limit_minor",
	"max_tx_amount":          "max_tx_amount_minor",
	"signup_grant":           "signup_grant_minor",
	"dual_control_threshold": "dual_control_threshold_minor",
	"limit":                  "credit_limit_minor",
	"tx_id":                  "transaction_id",
}

var (
	byDomainCode = buildDomainIndex()
	byWireCode   = buildWireIndex()
)

func buildDomainIndex() map[domain.Code]ErrorCodeSpec {
	m := make(map[domain.Code]ErrorCodeSpec, len(domainErrorSpecs))
	for _, spec := range domainErrorSpecs {
		m[spec.DomainCode] = spec
	}
	return m
}

func buildWireIndex() map[string]ErrorCodeSpec {
	m := make(map[string]ErrorCodeSpec, len(domainErrorSpecs)+len(adapterAndReservedSpecs))
	for _, spec := range domainErrorSpecs {
		m[spec.WireCode] = spec
	}
	for _, spec := range adapterAndReservedSpecs {
		m[spec.WireCode] = spec
	}
	return m
}

// AllDomainErrorSpecs returns a copy of all 20 Go domain.Code mappings.
func AllDomainErrorSpecs() []ErrorCodeSpec {
	out := make([]ErrorCodeSpec, len(domainErrorSpecs))
	copy(out, domainErrorSpecs)
	return out
}

// AllCanonicalErrorSpecs returns a copy of all 35 CPS-017 §3.1 canonical error codes.
func AllCanonicalErrorSpecs() []ErrorCodeSpec {
	out := make([]ErrorCodeSpec, 0, len(domainErrorSpecs)+len(adapterAndReservedSpecs))
	out = append(out, domainErrorSpecs...)
	out = append(out, adapterAndReservedSpecs...)
	return out
}

// LookupDomainCode looks up the CPS-017 specification for a Go domain.Code.
func LookupDomainCode(code domain.Code) (ErrorCodeSpec, bool) {
	spec, ok := byDomainCode[code]
	return spec, ok
}

// LookupWireCode looks up the CPS-017 specification for a wire kebab-case code.
func LookupWireCode(wire string) (ErrorCodeSpec, bool) {
	spec, ok := byWireCode[wire]
	return spec, ok
}

// PointerForField converts a Go service FieldError.Field name to its canonical
// RFC 6901 JSON Pointer per CPS-017 §3.2.
func PointerForField(field string) string {
	trimmed := strings.TrimPrefix(field, "/")
	if renamed, ok := fieldPointerRenames[trimmed]; ok {
		return "/" + renamed
	}
	return "/" + trimmed
}

// FromDomainError maps a Go error into an RFC 9457 ProtocolError for HTTP
// transport, matching internal/api/respond.go semantics:
//   - nil returns (nil, true).
//   - domain.CodeNotFound collapses to an opaque "resource not found" (API-017).
//   - domain.CodeMFARequired (domain-only, no HTTP mapping) and unknown foreign
//     errors return an opaque 500 internal-error with ok=false.
func FromDomainError(err error, requestID, instance string) (*ProtocolError, bool) {
	if err == nil {
		return nil, true
	}
	var pe *ProtocolError
	if errors.As(err, &pe) {
		return pe, true
	}
	var de *domain.Error
	if !errors.As(err, &de) {
		return opaqueInternalError(requestID, instance), false
	}
	spec, ok := byDomainCode[de.Code]
	if !ok || spec.DomainOnly {
		return opaqueInternalError(requestID, instance), false
	}
	if de.Code == domain.CodeNotFound {
		return &ProtocolError{
			Type:      ProblemTypePrefix + spec.WireCode,
			Title:     spec.Title,
			Status:    spec.HTTPStatus,
			Detail:    "resource not found",
			Instance:  instance,
			Code:      spec.WireCode,
			RequestID: requestID,
		}, true
	}
	detail := de.Msg
	if detail == "" {
		detail = spec.Title
	}
	var fieldErrors []FieldProblem
	if len(de.Fields) > 0 {
		fieldErrors = make([]FieldProblem, len(de.Fields))
		for i, f := range de.Fields {
			fieldErrors[i] = FieldProblem{
				Pointer: PointerForField(f.Field),
				Code:    "invalid",
				Detail:  f.Detail,
			}
		}
	}
	var blockers []string
	if len(de.Blockers) > 0 {
		blockers = append([]string(nil), de.Blockers...)
	}
	return &ProtocolError{
		Type:      ProblemTypePrefix + spec.WireCode,
		Title:     spec.Title,
		Status:    spec.HTTPStatus,
		Detail:    detail,
		Instance:  instance,
		Code:      spec.WireCode,
		RequestID: requestID,
		Errors:    fieldErrors,
		Blockers:  blockers,
	}, true
}

// ToDomainError maps a ProtocolError back to a *domain.Error. Adapter-only,
// reserved, and unrecognized wire codes map to domain.CodeInternal (preserving
// the message) so callers fail closed on unknown future codes.
func ToDomainError(pe *ProtocolError) *domain.Error {
	if pe == nil {
		return nil
	}
	spec, ok := byWireCode[pe.Code]
	if !ok || spec.DomainCode == "" {
		return &domain.Error{
			Code: domain.CodeInternal,
			Msg:  pe.Detail,
		}
	}
	var fields []domain.FieldError
	if len(pe.Errors) > 0 {
		fields = make([]domain.FieldError, len(pe.Errors))
		for i, fp := range pe.Errors {
			fields[i] = domain.FieldError{
				Field:  strings.TrimPrefix(fp.Pointer, "/"),
				Detail: fp.Detail,
			}
		}
	}
	var blockers []string
	if len(pe.Blockers) > 0 {
		blockers = append([]string(nil), pe.Blockers...)
	}
	return &domain.Error{
		Code:     spec.DomainCode,
		Msg:      pe.Detail,
		Fields:   fields,
		Blockers: blockers,
	}
}

func opaqueInternalError(requestID, instance string) *ProtocolError {
	return &ProtocolError{
		Type:      ProblemTypePrefix + "internal-error",
		Title:     "Internal error",
		Status:    500,
		Detail:    "an unexpected error occurred",
		Instance:  instance,
		Code:      "internal-error",
		RequestID: requestID,
	}
}
