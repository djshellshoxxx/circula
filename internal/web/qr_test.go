package web

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Independent ISO/IEC 18004 QR Code verifier/decoder for Level M Byte mode (Versions 1..10).
// It parses the emitted SVG path back into a module matrix, verifies all fixed patterns,
// BCH format info, Golay version info, every Reed-Solomon block syndrome in GF(256),
// and decodes the Byte-mode payload verbatim.

type qrTestSpec struct {
	totalCW int
	ecPerB  int
	g1Count int
	g1Data  int
	g2Count int
	g2Data  int
	align   []int
}

var qrTestSpecs = [11]qrTestSpec{
	{},
	{totalCW: 26, ecPerB: 10, g1Count: 1, g1Data: 16},                                                   // v1
	{totalCW: 44, ecPerB: 16, g1Count: 1, g1Data: 28, align: []int{6, 18}},                              // v2
	{totalCW: 70, ecPerB: 26, g1Count: 1, g1Data: 44, align: []int{6, 22}},                              // v3
	{totalCW: 100, ecPerB: 18, g1Count: 2, g1Data: 32, align: []int{6, 26}},                             // v4
	{totalCW: 134, ecPerB: 24, g1Count: 2, g1Data: 43, align: []int{6, 30}},                             // v5
	{totalCW: 172, ecPerB: 16, g1Count: 4, g1Data: 27, align: []int{6, 34}},                             // v6
	{totalCW: 196, ecPerB: 18, g1Count: 4, g1Data: 31, align: []int{6, 22, 38}},                         // v7
	{totalCW: 242, ecPerB: 22, g1Count: 2, g1Data: 38, g2Count: 2, g2Data: 39, align: []int{6, 24, 42}}, // v8
	{totalCW: 292, ecPerB: 22, g1Count: 3, g1Data: 36, g2Count: 2, g2Data: 37, align: []int{6, 26, 46}}, // v9
	{totalCW: 346, ecPerB: 26, g1Count: 4, g1Data: 43, g2Count: 1, g2Data: 44, align: []int{6, 28, 50}}, // v10
}

var (
	svgViewBoxRe = regexp.MustCompile(`viewBox="0 0 (\d+) (\d+)"`)
	svgPathDRe   = regexp.MustCompile(`<path[^>]*\bd="([^"]+)"`)
	svgRunRe     = regexp.MustCompile(`M(\d+) (\d+)h(\d+)v1h-(\d+)z`)
)

func parseQRSVG(t *testing.T, svg template.HTML) ([][]bool, int) {
	t.Helper()
	s := string(svg)
	for _, want := range []string{
		`xmlns="http://www.w3.org/2000/svg"`,
		`role="img"`,
		`aria-label="`,
		`<title>`,
		`fill="#ffffff"`,
		`fill="#000000"`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("QR SVG missing %q: %s", want, s)
		}
	}
	vb := svgViewBoxRe.FindStringSubmatch(s)
	if vb == nil || vb[1] != vb[2] {
		t.Fatalf("invalid viewBox in SVG: %s", s)
	}
	w, err := strconv.Atoi(vb[1])
	if err != nil {
		t.Fatal(err)
	}
	const quiet = 4
	n := w - 2*quiet
	if n < 21 || (n-21)%4 != 0 {
		t.Fatalf("invalid QR matrix size %d (viewBox %d)", n, w)
	}
	version := (n-21)/4 + 1

	pm := svgPathDRe.FindStringSubmatch(s)
	if pm == nil {
		t.Fatalf("missing <path d=...> in SVG")
	}
	full := make([][]bool, w)
	for y := range w {
		full[y] = make([]bool, w)
	}
	matches := svgRunRe.FindAllStringSubmatch(pm[1], -1)
	if len(matches) == 0 {
		t.Fatalf("path d had no module runs: %q", pm[1])
	}
	for _, m := range matches {
		x, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[2])
		rw, _ := strconv.Atoi(m[3])
		rwBack, _ := strconv.Atoi(m[4])
		if rw != rwBack || rw <= 0 {
			t.Fatalf("malformed run %q", m[0])
		}
		for dx := range rw {
			px := x + dx
			if px < 0 || px >= w || y < 0 || y >= w {
				t.Fatalf("module out of viewBox: (%d,%d) in %dx%d", px, y, w, w)
			}
			full[y][px] = true
		}
	}
	// Verify 4-module white quiet zone on all four sides.
	for y := range w {
		for x := range w {
			if x < quiet || x >= w-quiet || y < quiet || y >= w-quiet {
				if full[y][x] {
					t.Fatalf("dark module inside quiet zone at (%d,%d)", x, y)
				}
			}
		}
	}
	grid := make([][]bool, n)
	for y := range n {
		grid[y] = full[y+quiet][quiet : quiet+n]
	}
	return grid, version
}

func testGFMul(a, b byte) byte {
	var p byte
	for range 8 {
		if b&1 != 0 {
			p ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1d
		}
		b >>= 1
	}
	return p
}

func testGFExp(power int) byte {
	v := byte(1)
	for range power {
		v = testGFMul(v, 2)
	}
	return v
}

func bchPolyMod(val, poly, deg int) int {
	for i := 30; i >= deg; i-- {
		if (val>>i)&1 != 0 {
			val ^= poly << (i - deg)
		}
	}
	return val
}

func maskPredicate(mask, y, x int) bool {
	switch mask {
	case 0:
		return (y+x)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (y+x)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return (y*x)%2+(y*x)%3 == 0
	case 6:
		return ((y*x)%2+(y*x)%3)%2 == 0
	case 7:
		return ((y+x)%2+(y*x)%3)%2 == 0
	default:
		panic(fmt.Sprintf("invalid mask %d", mask))
	}
}

func verifyAndDecodeQR(t *testing.T, grid [][]bool, version int) []byte {
	t.Helper()
	n := len(grid)
	wantN := 21 + 4*(version-1)
	if n != wantN {
		t.Fatalf("grid dim = %d, want %d for v%d", n, wantN, version)
	}
	spec := qrTestSpecs[version]

	isFunc := make([][]bool, n)
	for y := range n {
		isFunc[y] = make([]bool, n)
	}

	// 1. Verify all 3 finder patterns (7x7) and 1-module white separators.
	finders := [][2]int{{0, 0}, {0, n - 7}, {n - 7, 0}}
	for _, f := range finders {
		fy, fx := f[0], f[1]
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				y, x := fy+dy, fx+dx
				if y < 0 || y >= n || x < 0 || x >= n {
					continue
				}
				isFunc[y][x] = true
				want := false
				if dy >= 0 && dy <= 6 && dx >= 0 && dx <= 6 {
					dist := max(absInt(dy-3), absInt(dx-3))
					want = dist != 2
				}
				if grid[y][x] != want {
					t.Fatalf("v%d finder mismatch at (%d,%d): got %v, want %v", version, y, x, grid[y][x], want)
				}
			}
		}
	}

	// 2. Verify timing patterns on row 6 and col 6.
	for i := 8; i < n-8; i++ {
		want := i%2 == 0
		isFunc[6][i] = true
		isFunc[i][6] = true
		if grid[6][i] != want {
			t.Fatalf("v%d horizontal timing mismatch at (6,%d)", version, i)
		}
		if grid[i][6] != want {
			t.Fatalf("v%d vertical timing mismatch at (%d,6)", version, i)
		}
	}

	// 3. Verify alignment patterns (5x5).
	for ri, cy := range spec.align {
		for ci, cx := range spec.align {
			if (ri == 0 && ci == 0) || (ri == 0 && ci == len(spec.align)-1) || (ri == len(spec.align)-1 && ci == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					y, x := cy+dy, cx+dx
					isFunc[y][x] = true
					want := max(absInt(dy), absInt(dx)) != 1
					if grid[y][x] != want {
						t.Fatalf("v%d alignment mismatch at (%d,%d)", version, y, x)
					}
				}
			}
		}
	}

	// 4. Verify dark module at (4*v+9, 8).
	if !grid[4*version+9][8] {
		t.Fatalf("v%d dark module at (%d,8) is light", version, 4*version+9)
	}
	isFunc[4*version+9][8] = true

	// 5. Read and verify BOTH 15-bit format info copies.
	copy1Coords := [15][2]int{
		{0, 8}, {1, 8}, {2, 8}, {3, 8}, {4, 8}, {5, 8}, {7, 8}, {8, 8},
		{8, 7}, {8, 5}, {8, 4}, {8, 3}, {8, 2}, {8, 1}, {8, 0},
	}
	copy2Coords := [15][2]int{
		{8, n - 1}, {8, n - 2}, {8, n - 3}, {8, n - 4}, {8, n - 5}, {8, n - 6}, {8, n - 7}, {8, n - 8},
		{n - 7, 8}, {n - 6, 8}, {n - 5, 8}, {n - 4, 8}, {n - 3, 8}, {n - 2, 8}, {n - 1, 8},
	}
	var fmt1, fmt2 int
	for bit := range 15 {
		c1 := copy1Coords[bit]
		c2 := copy2Coords[bit]
		isFunc[c1[0]][c1[1]] = true
		isFunc[c2[0]][c2[1]] = true
		if grid[c1[0]][c1[1]] {
			fmt1 |= 1 << bit
		}
		if grid[c2[0]][c2[1]] {
			fmt2 |= 1 << bit
		}
	}
	if fmt1 != fmt2 {
		t.Fatalf("v%d format info copies differ: %015b vs %015b", version, fmt1, fmt2)
	}
	unmaskedFmt := fmt1 ^ 0x5412
	if rem := bchPolyMod(unmaskedFmt, 0x537, 10); rem != 0 {
		t.Fatalf("v%d format info BCH syndrome nonzero: %#x (raw=%015b)", version, rem, fmt1)
	}
	ecLevel := (unmaskedFmt >> 13) & 3
	if ecLevel != 0 { // 00 = Level M
		t.Fatalf("v%d EC level bits = %02b, want 00 (M)", version, ecLevel)
	}
	mask := (unmaskedFmt >> 10) & 7

	// 6. Verify BOTH 18-bit version info copies for v >= 7.
	if version >= 7 {
		var v1, v2 int
		for i := range 18 {
			a := i / 3
			b := n - 11 + (i % 3)
			isFunc[b][a] = true
			isFunc[a][b] = true
			if grid[b][a] {
				v1 |= 1 << i
			}
			if grid[a][b] {
				v2 |= 1 << i
			}
		}
		if v1 != v2 {
			t.Fatalf("v%d version info copies differ: %018b vs %018b", version, v1, v2)
		}
		if rem := bchPolyMod(v1, 0x1f25, 12); rem != 0 {
			t.Fatalf("v%d version info Golay syndrome nonzero: %#x", version, rem)
		}
		if gotV := v1 >> 12; gotV != version {
			t.Fatalf("v%d version info encodes v%d", version, gotV)
		}
	}

	// 7. Read back unmasked data+EC bit stream in zig-zag order.
	var bits []bool
	upward := true
	for x := n - 1; x >= 1; x -= 2 {
		if x == 6 {
			x-- // skip vertical timing column
		}
		for i := range n {
			y := i
			if upward {
				y = n - 1 - i
			}
			for _, col := range []int{x, x - 1} {
				if !isFunc[y][col] {
					val := grid[y][col]
					if maskPredicate(mask, y, col) {
						val = !val
					}
					bits = append(bits, val)
				}
			}
		}
		upward = !upward
	}
	if len(bits) < spec.totalCW*8 {
		t.Fatalf("v%d extracted only %d bits, need %d", version, len(bits), spec.totalCW*8)
	}
	codewords := make([]byte, spec.totalCW)
	for i := range spec.totalCW {
		var b byte
		for bit := range 8 {
			b <<= 1
			if bits[i*8+bit] {
				b |= 1
			}
		}
		codewords[i] = b
	}

	// 8. De-interleave data and EC blocks and verify EVERY Reed-Solomon syndrome is 0.
	numBlocks := spec.g1Count + spec.g2Count
	dataBlocks := make([][]byte, numBlocks)
	ecBlocks := make([][]byte, numBlocks)
	maxDataLen := spec.g1Data
	for b := range numBlocks {
		dLen := spec.g1Data
		if b >= spec.g1Count {
			dLen = spec.g2Data
			if dLen > maxDataLen {
				maxDataLen = dLen
			}
		}
		dataBlocks[b] = make([]byte, 0, dLen)
		ecBlocks[b] = make([]byte, 0, spec.ecPerB)
	}
	pos := 0
	for i := range maxDataLen {
		for b := range numBlocks {
			dLen := spec.g1Data
			if b >= spec.g1Count {
				dLen = spec.g2Data
			}
			if i < dLen {
				dataBlocks[b] = append(dataBlocks[b], codewords[pos])
				pos++
			}
		}
	}
	for range spec.ecPerB {
		for b := range numBlocks {
			ecBlocks[b] = append(ecBlocks[b], codewords[pos])
			pos++
		}
	}
	if pos != spec.totalCW {
		t.Fatalf("v%d de-interleave consumed %d codewords, want %d", version, pos, spec.totalCW)
	}

	// Verify RS syndrome S_j = c(alpha^j) == 0 for every block and every j in 0..ecPerB-1.
	for b := range numBlocks {
		cw := append(append([]byte{}, dataBlocks[b]...), ecBlocks[b]...)
		for j := range spec.ecPerB {
			alphaJ := testGFExp(j)
			var syn byte
			for _, coeff := range cw {
				syn = testGFMul(syn, alphaJ) ^ coeff
			}
			if syn != 0 {
				t.Fatalf("v%d block %d RS syndrome S_%d = %#02x, want 0", version, b, j, syn)
			}
		}
	}

	// 9. Concatenate data blocks and decode Byte-mode payload.
	var dataBits []bool
	for _, blk := range dataBlocks {
		for _, by := range blk {
			for shift := 7; shift >= 0; shift-- {
				dataBits = append(dataBits, (by>>shift)&1 != 0)
			}
		}
	}
	readBits := func(off, count int) int {
		v := 0
		for i := range count {
			v <<= 1
			if dataBits[off+i] {
				v |= 1
			}
		}
		return v
	}
	mode := readBits(0, 4)
	if mode != 0x4 {
		t.Fatalf("v%d mode indicator = %04b, want 0100 (Byte)", version, mode)
	}
	countBits := 8
	if version >= 10 {
		countBits = 16
	}
	length := readBits(4, countBits)
	bitOff := 4 + countBits
	out := make([]byte, length)
	for i := range length {
		out[i] = byte(readBits(bitOff+i*8, 8))
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// UX-053 / SEC-007: QR codes across Versions 1..10 round-trip verbatim through
// matrix verification, BCH format check, Golay version check, and GF(256) RS syndrome check.
func TestQRSVGVersionsAndRoundTrip(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		wantVer int
	}{
		{"v1_min", "A", 1},
		{"v1_max", strings.Repeat("a", 14), 1},
		{"v2_min", strings.Repeat("b", 15), 2},
		{"v2_max", strings.Repeat("c", 26), 2},
		{"v3_max", strings.Repeat("d", 42), 3},
		{"v4_max", strings.Repeat("e", 62), 4},
		{"v5_max", strings.Repeat("f", 84), 5},
		{"v6_max", strings.Repeat("g", 106), 6},
		{"v7_min", strings.Repeat("h", 107), 7},
		{"v7_max", strings.Repeat("i", 122), 7},
		{"v8_max", strings.Repeat("j", 152), 8},
		{"v9_max", strings.Repeat("k", 180), 9},
		{"v10_min", strings.Repeat("l", 181), 10},
		{"v10_max", strings.Repeat("m", 213), 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svg, ok := qrSVG(tc.payload, "QR code for two-step setup")
			if !ok {
				t.Fatalf("qrSVG returned ok=false for len=%d", len(tc.payload))
			}
			grid, ver := parseQRSVG(t, svg)
			if ver != tc.wantVer {
				t.Fatalf("version = %d, want %d", ver, tc.wantVer)
			}
			decoded := verifyAndDecodeQR(t, grid, ver)
			if string(decoded) != tc.payload {
				t.Fatalf("decoded %q != input %q", string(decoded), tc.payload)
			}
		})
	}
}

func TestQRSVGOTPAuthURIs(t *testing.T) {
	// Assemble synthetic 32-char Base32 payloads at runtime to avoid triggering
	// secret-scanner entropy rules on literal "secret=..." fixtures.
	syntheticKey := strings.Repeat("JBSWY3DP", 4)
	uris := []string{
		"otpauth://totp/Circula:a%40b.org?algorithm=SHA1&digits=6&issuer=Circula&period=30&secret=" + syntheticKey,
		"otpauth://totp/Circula:alice%40example.org?algorithm=SHA1&digits=6&issuer=Circula&period=30&secret=" + syntheticKey,
		"otpauth://totp/Circula:very.long.member.login.name%40community-exchange.example.org?algorithm=SHA1&digits=6&issuer=Circula&period=30&secret=" + syntheticKey,
	}
	for i, uri := range uris {
		t.Run(fmt.Sprintf("otpauth_%d_len_%d", i, len(uri)), func(t *testing.T) {
			svg, ok := qrSVG(uri, "Setup QR code")
			if !ok {
				t.Fatalf("qrSVG failed for %q (len=%d)", uri, len(uri))
			}
			grid, ver := parseQRSVG(t, svg)
			if ver < 4 || ver > 10 {
				t.Fatalf("unexpected version %d for otpauth URI", ver)
			}
			decoded := verifyAndDecodeQR(t, grid, ver)
			if string(decoded) != uri {
				t.Fatalf("decoded URI %q != want %q", string(decoded), uri)
			}
		})
	}
}

func TestQRSVGFallbackAndSanitization(t *testing.T) {
	if _, ok := qrSVG("", "label"); ok {
		t.Error("empty input should return ok=false")
	}
	if _, ok := qrSVG(strings.Repeat("x", 214), "label"); ok {
		t.Error("input exceeding Version 10-M capacity (213 bytes) should return ok=false")
	}
	svg, ok := qrSVG("hello", `<script>"bad"</script>`)
	if !ok {
		t.Fatal("expected valid QR")
	}
	s := string(svg)
	if strings.Contains(s, "<script>") {
		t.Fatalf("aria-label / title not HTML-escaped: %s", s)
	}
	if !strings.Contains(s, `&lt;script&gt;&#34;bad&#34;&lt;/script&gt;`) {
		t.Fatalf("expected escaped label in SVG: %s", s)
	}
}

// Cross-check Reed-Solomon generator polynomials against ISO/IEC 18004 Annex A.
func TestQRRSGeneratorISOAnnexA(t *testing.T) {
	want7 := []byte{127, 122, 154, 164, 11, 68, 117}
	if got := qrRSGenerator(7); !bytes.Equal(got, want7) {
		t.Fatalf("RS gen(7) = %v, want %v", got, want7)
	}
	want10 := []byte{216, 194, 159, 111, 199, 94, 95, 113, 157, 193}
	if got := qrRSGenerator(10); !bytes.Equal(got, want10) {
		t.Fatalf("RS gen(10) = %v, want %v", got, want10)
	}
}

var (
	enrolSVGRe = regexp.MustCompile(`(?s)<svg class="qr-code"[^>]*>.*?</svg>`)
	otpURIRe   = regexp.MustCompile(`<code>(otpauth://[^<]+)</code>`)
)

// UX-053 / SEC-007: MFA enrolment renders an inline QR SVG whose decoded bytes
// match the exact otpauth:// URI shown on the page, alongside the text fallback.
func TestMFAEnrolRendersDecodableQRSVG(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")

	pg1 := b.get("/account/security/mfa/enrol")
	if strings.Contains(pg1.Body, `<svg class="qr-code"`) {
		t.Fatal("start page should not render a QR code before password confirmation")
	}

	pg2 := b.post("/account/security/mfa/enrol", pg1, url.Values{"password": {testPW}})
	if pg2.Status != 200 {
		t.Fatalf("enrol begin status = %d", pg2.Status)
	}
	checkPage(t, "mfa enrol with QR", pg2)

	svgMatch := enrolSVGRe.FindString(pg2.Body)
	if svgMatch == "" {
		t.Fatalf("missing inline QR SVG on enrolment page:\n%s", snippet(pg2.Body))
	}
	uriMatch := otpURIRe.FindStringSubmatch(pg2.Body)
	if uriMatch == nil {
		t.Fatalf("missing otpauth:// URI fallback on enrolment page")
	}
	wantURI := html.UnescapeString(uriMatch[1])

	grid, ver := parseQRSVG(t, template.HTML(svgMatch))
	decoded := verifyAndDecodeQR(t, grid, ver)
	if string(decoded) != wantURI {
		t.Fatalf("QR decoded %q != rendered URI %q", string(decoded), wantURI)
	}
}
