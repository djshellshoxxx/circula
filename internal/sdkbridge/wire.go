package sdkbridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// CPS-017 minor-unit bounds matching internal/domain and circula-core.
const (
	// MaxWireDecimals matches domain.MaxDecimals (4).
	MaxWireDecimals = domain.MaxDecimals
	// MaxWireBalance matches domain.MaxBalance (+2^62).
	MaxWireBalance = domain.MaxBalance
	// MinWireBalance matches -domain.MaxBalance (-2^62).
	MinWireBalance = -domain.MaxBalance
	// MaxUnsignedWireDigits is the maximum length of a non-negative int64 decimal string.
	MaxUnsignedWireDigits = 19
	// MaxSignedWireDigits is the maximum length of a signed int64 decimal string ("-9223372036854775808").
	MaxSignedWireDigits = 20
)

// MinorProfile selects the exact CPS-017 §2.1 scalar acceptance grammar from
// docs/protocols/minor-unit-vectors.json.
type MinorProfile string

const (
	// ProfileSigned accepts canonical base-10 signed integers in [math.MinInt64, math.MaxInt64].
	ProfileSigned MinorProfile = "signed"
	// ProfileNonNegative accepts canonical base-10 integers in [0, math.MaxInt64].
	ProfileNonNegative MinorProfile = "nonnegative"
	// ProfilePositive accepts canonical base-10 integers in [1, math.MaxInt64].
	ProfilePositive MinorProfile = "positive"
)

// Canonical wire codec sentinel errors.
var (
	ErrDecimalsOutOfRange = errors.New("sdkbridge: decimals must be between 0 and 4")
	ErrBalanceOutOfBounds = errors.New("sdkbridge: minor-unit value exceeds ±MaxBalance")
	ErrInvalidWireMinor   = errors.New("sdkbridge: invalid canonical minor-unit wire string")
	ErrInvalidWireJSON    = errors.New("sdkbridge: minor-unit JSON value must be a single string")
)

// FormatCanonicalMinor encodes v as a canonical CPS-017 base-10 signed integer string.
func FormatCanonicalMinor(v int64) string {
	return strconv.FormatInt(v, 10)
}

// ParseCanonicalMinorString validates s against the requested CPS-017 §2.1
// profile (signed, nonnegative, or positive) using exact integer checks with
// zero whitespace trimming and exact round-trip verification.
//
// Rejects empty strings, leading '+', leading zeros (except "0"), "-0",
// whitespace, decimal points, scientific notation, grouping commas, NaN/Inf,
// non-ASCII digits, Unicode minus, embedded NUL, and int64 overflow/underflow.
func ParseCanonicalMinorString(s string, profile MinorProfile) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("%w: empty string", ErrInvalidWireMinor)
	}

	neg := false
	digits := s
	switch profile {
	case ProfileSigned:
		if s[0] == '-' {
			neg = true
			digits = s[1:]
			if digits == "" {
				return 0, fmt.Errorf("%w: sign only", ErrInvalidWireMinor)
			}
			if len(s) > MaxSignedWireDigits {
				return 0, fmt.Errorf("%w: exceeds maximum signed length", ErrInvalidWireMinor)
			}
		} else if len(s) > MaxUnsignedWireDigits {
			return 0, fmt.Errorf("%w: exceeds maximum length", ErrInvalidWireMinor)
		}
	case ProfileNonNegative, ProfilePositive:
		if len(s) > MaxUnsignedWireDigits {
			return 0, fmt.Errorf("%w: exceeds maximum length", ErrInvalidWireMinor)
		}
	default:
		return 0, fmt.Errorf("%w: unknown profile %q", ErrInvalidWireMinor, profile)
	}

	for i := 0; i < len(digits); i++ {
		c := digits[i]
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%w: non-digit character at byte %d", ErrInvalidWireMinor, i)
		}
	}
	if len(digits) > 1 && digits[0] == '0' {
		return 0, fmt.Errorf("%w: leading zeros are not allowed", ErrInvalidWireMinor)
	}
	if neg && digits == "0" {
		return 0, fmt.Errorf("%w: negative zero is not allowed", ErrInvalidWireMinor)
	}

	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: does not fit signed int64", ErrInvalidWireMinor)
	}
	if strconv.FormatInt(v, 10) != s {
		return 0, fmt.Errorf("%w: non-canonical representation", ErrInvalidWireMinor)
	}
	if profile == ProfileNonNegative && v < 0 {
		return 0, fmt.Errorf("%w: negative value not permitted", ErrInvalidWireMinor)
	}
	if profile == ProfilePositive && v <= 0 {
		return 0, fmt.Errorf("%w: value must be greater than zero", ErrInvalidWireMinor)
	}
	return v, nil
}

// ParseCanonicalMinorJSON decodes raw as exactly one JSON string value (so
// escaped ASCII digits such as "\u0031" normalize to "1", while numbers, null,
// booleans, arrays, objects, and trailing tokens are rejected) and validates
// the decoded string with ParseCanonicalMinorString.
func ParseCanonicalMinorJSON(raw []byte, profile MinorProfile) (int64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return 0, ErrInvalidWireJSON
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	var s string
	if err := dec.Decode(&s); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidWireJSON, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return 0, fmt.Errorf("%w: trailing tokens", ErrInvalidWireJSON)
	}
	return ParseCanonicalMinorString(s, profile)
}

// FormatWireMinor validates decimals (0..=4) and the ±MaxBalance bound, then
// encodes minor as a canonical CPS-017 base-10 signed integer wire string.
//
// Per CPS-017 §2.1, wire `_minor` fields never use decimal points or floats.
// Use FormatDecimalAmount when rendering human-readable decimal text.
func FormatWireMinor(minor int64, decimals int) (string, error) {
	if decimals < 0 || decimals > MaxWireDecimals {
		return "", ErrDecimalsOutOfRange
	}
	if minor < MinWireBalance || minor > MaxWireBalance {
		return "", fmt.Errorf("%w: %d", ErrBalanceOutOfBounds, minor)
	}
	return strconv.FormatInt(minor, 10), nil
}

// ParseWireMinor validates decimals (0..=4) and strictly parses a canonical
// CPS-017 signed integer minor-unit wire string within ±MaxBalance.
//
// Rejects leading '+', whitespace, scientific notation, NaN/Inf, grouping
// separators, leading zeros, "-0", decimal points (fractional precision is
// invalid on integer wire fields), non-ASCII characters, and overflow past
// ±domain.MaxBalance.
func ParseWireMinor(s string, decimals int) (int64, error) {
	if decimals < 0 || decimals > MaxWireDecimals {
		return 0, ErrDecimalsOutOfRange
	}
	v, err := ParseCanonicalMinorString(s, ProfileSigned)
	if err != nil {
		return 0, err
	}
	if v < MinWireBalance || v > MaxWireBalance {
		return 0, fmt.Errorf("%w: %d", ErrBalanceOutOfBounds, v)
	}
	return v, nil
}

// FormatDecimalAmount validates decimals (0..=4) and ±MaxBalance and renders
// minor using domain.FormatAmount with exactly `decimals` fractional digits.
func FormatDecimalAmount(minor int64, decimals int) (string, error) {
	if decimals < 0 || decimals > MaxWireDecimals {
		return "", ErrDecimalsOutOfRange
	}
	if minor < MinWireBalance || minor > MaxWireBalance {
		return "", fmt.Errorf("%w: %d", ErrBalanceOutOfBounds, minor)
	}
	return domain.FormatAmount(minor, decimals), nil
}

// ParseDecimalAmount strictly parses a human-readable decimal string (without
// trimming whitespace) into signed minor units bounded by ±MaxBalance.
//
// Rejects leading '+', whitespace, scientific notation, NaN/Inf, grouping
// commas, empty strings, bare signs or dots, over-precision beyond decimals,
// and values outside ±domain.MaxBalance. Negative zero ("-0", "-0.00") is
// rejected.
func ParseDecimalAmount(s string, decimals int) (int64, error) {
	if decimals < 0 || decimals > MaxWireDecimals {
		return 0, ErrDecimalsOutOfRange
	}
	if s == "" {
		return 0, fmt.Errorf("%w: empty decimal string", ErrInvalidWireMinor)
	}
	neg := false
	body := s
	if s[0] == '-' {
		neg = true
		body = s[1:]
		if body == "" {
			return 0, fmt.Errorf("%w: sign only", ErrInvalidWireMinor)
		}
	}
	whole, frac, hasDot := strings.Cut(body, ".")
	if whole == "" || (hasDot && frac == "") || strings.ContainsRune(frac, '.') {
		return 0, fmt.Errorf("%w: malformed decimal", ErrInvalidWireMinor)
	}
	if !allASCIIDigits(whole) || !allASCIIDigits(frac) {
		return 0, fmt.Errorf("%w: non-digit in decimal", ErrInvalidWireMinor)
	}
	if len(frac) > decimals {
		return 0, fmt.Errorf("%w: over-precision (%d > %d)", ErrInvalidWireMinor, len(frac), decimals)
	}
	scaledFrac := frac + strings.Repeat("0", decimals-len(frac))
	magStr := strings.TrimLeft(whole+scaledFrac, "0")
	if magStr == "" {
		if neg {
			return 0, fmt.Errorf("%w: negative zero is not allowed", ErrInvalidWireMinor)
		}
		return 0, nil
	}
	if len(magStr) > MaxUnsignedWireDigits {
		return 0, fmt.Errorf("%w: %s", ErrBalanceOutOfBounds, s)
	}
	mag, err := strconv.ParseInt(magStr, 10, 64)
	if err != nil {
		if mag == math.MaxInt64 {
			return 0, fmt.Errorf("%w: %s", ErrBalanceOutOfBounds, s)
		}
		return 0, fmt.Errorf("%w: %s", ErrInvalidWireMinor, s)
	}
	if mag > MaxWireBalance {
		return 0, fmt.Errorf("%w: %d", ErrBalanceOutOfBounds, mag)
	}
	if neg {
		return -mag, nil
	}
	return mag, nil
}

// BalanceDirection returns the CPS-017 §2.1 / API-007 balance direction string.
func BalanceDirection(minor int64) string {
	switch {
	case minor > 0:
		return "in_credit"
	case minor < 0:
		return "in_debt"
	default:
		return "zero"
	}
}

func allASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
