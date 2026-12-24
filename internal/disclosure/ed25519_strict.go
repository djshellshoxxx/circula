package disclosure

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/big"
)

var (
	// ErrInvalidPublicKey indicates an Ed25519 public key that is malformed,
	// non-canonical (y >= 2^255 - 19 or x=0 with sign bit set), small-order
	// torsion, or not a point on Curve25519.
	ErrInvalidPublicKey = errors.New("disclosure: invalid Ed25519 public key")

	// ErrInvalidSignature indicates an Ed25519 signature that is malformed,
	// uses a non-canonical or small-order R component, has scalar S >= L, or
	// fails cryptographic verification.
	ErrInvalidSignature = errors.New("disclosure: invalid Ed25519 signature")

	// ErrInvalidSeed indicates an Ed25519 seed that is not 32 bytes.
	ErrInvalidSeed = errors.New("disclosure: Ed25519 seed must be 32 bytes")

	// ErrSignerClosed indicates an attempt to sign after Close() zeroized keys.
	ErrSignerClosed = errors.New("disclosure: signer has been closed")
)

// ed25519SmallOrderAndNonCanonicalZeroPoints enumerates all eight canonical
// Curve25519 small-order torsion points (orders 1, 2, 4, and 8) plus the two
// non-canonical x=0 encodings with the sign bit set (RFC 8032 §5.1.3).
var ed25519SmallOrderAndNonCanonicalZeroPoints = [10][32]byte{
	// Order 1: (0, 1), canonical and non-canonical sign=1.
	{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80},
	// Order 2: (0, p - 1), canonical and non-canonical sign=1.
	{0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f},
	{0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	// Order 4: (±sqrt(-1), 0).
	{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80},
	// Order 8: four canonical points of exact order 8.
	{0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0, 0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0, 0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39, 0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x05},
	{0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0, 0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0, 0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39, 0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x85},
	{0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f, 0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f, 0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6, 0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0x7a},
	{0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f, 0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f, 0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6, 0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0xfa},
}

// ed25519OrderL is the prime subgroup order L = 2^252 + 27742317777372353535851937790883648493
// in little-endian 32-byte representation (RFC 8032 §5.1).
var ed25519OrderL = [32]byte{
	0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58,
	0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
}

// Edwards25519 prime p = 2^255 - 19 and curve constant d = -121665 / 121666 mod p,
// used strictly for public-key curve-membership validation in ValidateEd25519PublicKey.
var (
	ed25519P *big.Int
	ed25519D *big.Int
)

func init() {
	ed25519P = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	inv121666 := new(big.Int).ModInverse(big.NewInt(121666), ed25519P)
	ed25519D = new(big.Int).Mul(big.NewInt(-121665), inv121666)
	ed25519D.Mod(ed25519D, ed25519P)
}

// isCanonicalEd25519FieldY reports whether the 255-bit little-endian y coordinate
// in a 32-byte compressed Edwards25519 point satisfies y < 2^255 - 19.
func isCanonicalEd25519FieldY(pt []byte) bool {
	if len(pt) != ed25519.PublicKeySize {
		return false
	}
	if (pt[31] & 0x7f) != 0x7f {
		return true
	}
	for i := 1; i <= 30; i++ {
		if pt[i] != 0xff {
			return true
		}
	}
	// p = 2^255 - 19 has least-significant byte 0xed.
	return pt[0] < 0xed
}

// isSmallOrderOrNonCanonicalZero reports whether pt matches any of the 8
// Curve25519 small-order torsion points or the 2 non-canonical x=0 sign=1 points.
func isSmallOrderOrNonCanonicalZero(pt []byte) bool {
	if len(pt) != ed25519.PublicKeySize {
		return true
	}
	matched := 0
	for i := range ed25519SmallOrderAndNonCanonicalZeroPoints {
		matched |= subtle.ConstantTimeCompare(pt, ed25519SmallOrderAndNonCanonicalZeroPoints[i][:])
	}
	return matched == 1
}

// isCanonicalEd25519Scalar reports whether the 32-byte little-endian unsigned
// scalar s strictly satisfies s < L (rejecting malleable signatures).
func isCanonicalEd25519Scalar(s []byte) bool {
	if len(s) != 32 {
		return false
	}
	if s[31]&0xe0 != 0 {
		return false
	}
	for i := 31; i >= 0; i-- {
		if s[i] < ed25519OrderL[i] {
			return true
		}
		if s[i] > ed25519OrderL[i] {
			return false
		}
	}
	// Equal to L: non-canonical.
	return false
}

// isOnEdwards25519Curve reports whether a canonically reduced 32-byte compressed
// encoding corresponds to a valid point on -x^2 + y^2 = 1 + d*x^2*y^2 (mod p).
// Invoked only on public points (never secret material).
func isOnEdwards25519Curve(pt []byte) bool {
	var yBE [32]byte
	for i := 0; i < 32; i++ {
		yBE[31-i] = pt[i]
	}
	yBE[0] &= 0x7f
	y := new(big.Int).SetBytes(yBE[:])

	y2 := new(big.Int).Mul(y, y)
	y2.Mod(y2, ed25519P)

	// u = (y^2 - 1) mod p
	u := new(big.Int).Sub(y2, big.NewInt(1))
	u.Mod(u, ed25519P)

	// v = (d*y^2 + 1) mod p
	v := new(big.Int).Mul(ed25519D, y2)
	v.Add(v, big.NewInt(1))
	v.Mod(v, ed25519P)

	vInv := new(big.Int).ModInverse(v, ed25519P)
	if vInv == nil {
		return false
	}
	x2 := new(big.Int).Mul(u, vInv)
	x2.Mod(x2, ed25519P)

	if x2.Sign() == 0 {
		// x == 0 requires sign bit == 0; also caught by small-order check.
		return (pt[31] & 0x80) == 0
	}
	return new(big.Int).ModSqrt(x2, ed25519P) != nil
}

// ValidateEd25519PublicKey strictly validates a 32-byte compressed Ed25519
// public key according to RFC 8032 + small-order hardening:
//   - exact length 32 bytes
//   - canonical field encoding (y < 2^255 - 19)
//   - not any of the 8 Curve25519 small-order torsion points or x=0 sign=1
//   - decompresses onto the Edwards25519 curve
func ValidateEd25519PublicKey(pub []byte) error {
	if len(pub) != ed25519.PublicKeySize {
		return ErrInvalidPublicKey
	}
	if !isCanonicalEd25519FieldY(pub) {
		return ErrInvalidPublicKey
	}
	if isSmallOrderOrNonCanonicalZero(pub) {
		return ErrInvalidPublicKey
	}
	if !isOnEdwards25519Curve(pub) {
		return ErrInvalidPublicKey
	}
	return nil
}

// VerifyEd25519Strict performs strict RFC 8032 Ed25519 signature verification
// backed by Go's standard library crypto/ed25519. It rejects non-canonical
// public keys (y >= 2^255 - 19), all eight small-order torsion public keys and
// R points, malleable scalars (S >= L), and invalid signatures.
func VerifyEd25519Strict(pub, msg, sig []byte) error {
	if err := ValidateEd25519PublicKey(pub); err != nil {
		return err
	}
	if len(sig) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	rBytes := sig[:32]
	sBytes := sig[32:]
	if !isCanonicalEd25519FieldY(rBytes) {
		return ErrInvalidSignature
	}
	if isSmallOrderOrNonCanonicalZero(rBytes) {
		return ErrInvalidSignature
	}
	if !isCanonicalEd25519Scalar(sBytes) {
		return ErrInvalidSignature
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), msg, sig) {
		return ErrInvalidSignature
	}
	return nil
}

// appendLenPrefixed appends U64_BE(len(b)) || b to dst.
func appendLenPrefixed(dst, b []byte) []byte {
	dst = binary.BigEndian.AppendUint64(dst, uint64(len(b)))
	return append(dst, b...)
}

// appendLenPrefixedString appends U64_BE(len(s)) || UTF-8(s) to dst.
func appendLenPrefixedString(dst []byte, s string) []byte {
	dst = binary.BigEndian.AppendUint64(dst, uint64(len(s)))
	return append(dst, s...)
}

// appendInt64BE appends two's-complement big-endian 8-byte representation of v.
func appendInt64BE(dst []byte, v int64) []byte {
	return binary.BigEndian.AppendUint64(dst, uint64(v)) //nolint:gosec // intentional canonical two's-complement big-endian encoding matching CPS-013.
}

// decodeStrictLowerHex decodes a lowercase-only hex string of exact expected
// decoded byte length. Uppercase hex characters are rejected for canonicality.
func decodeStrictLowerHex(s string, expectedBytes int) ([]byte, error) {
	if len(s) != expectedBytes*2 {
		return nil, errors.New("disclosure: invalid hex length")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return nil, errors.New("disclosure: non-canonical hex character")
		}
	}
	out := make([]byte, expectedBytes)
	if _, err := hex.Decode(out, []byte(s)); err != nil {
		return nil, err
	}
	return out, nil
}

// isAllZeroBytes reports in constant time whether every byte in b is 0x00.
func isAllZeroBytes(b []byte) bool {
	var acc byte
	for _, v := range b {
		acc |= v
	}
	return subtle.ConstantTimeByteEq(acc, 0) == 1
}

// hasControlChars reports whether s contains ASCII control characters (< 0x20 or 0x7f).
func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
