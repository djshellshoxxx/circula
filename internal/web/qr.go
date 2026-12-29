package web

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
)

// Pure-Go ISO/IEC 18004 QR Code encoder (Model 2, Byte mode, Error Correction
// Level M, Versions 1..10) outputting a deterministic inline SVG (UX-053, SEC-007).

const qrQuietZone = 4

type qrVersionSpec struct {
	maxBytes int // Byte-mode capacity at EC Level M
	totalCW  int // total codewords (data + EC)
	ecPerB   int // EC codewords per block
	g1Count  int // blocks in group 1
	g1Data   int // data codewords per block in group 1
	g2Count  int // blocks in group 2
	g2Data   int // data codewords per block in group 2
	align    []int
}

// ISO/IEC 18004 Table 7, Table 9, and Annex E (Table E.1) for EC Level M.
var qrVersions = [11]qrVersionSpec{
	{},
	{maxBytes: 14, totalCW: 26, ecPerB: 10, g1Count: 1, g1Data: 16},
	{maxBytes: 26, totalCW: 44, ecPerB: 16, g1Count: 1, g1Data: 28, align: []int{6, 18}},
	{maxBytes: 42, totalCW: 70, ecPerB: 26, g1Count: 1, g1Data: 44, align: []int{6, 22}},
	{maxBytes: 62, totalCW: 100, ecPerB: 18, g1Count: 2, g1Data: 32, align: []int{6, 26}},
	{maxBytes: 84, totalCW: 134, ecPerB: 24, g1Count: 2, g1Data: 43, align: []int{6, 30}},
	{maxBytes: 106, totalCW: 172, ecPerB: 16, g1Count: 4, g1Data: 27, align: []int{6, 34}},
	{maxBytes: 122, totalCW: 196, ecPerB: 18, g1Count: 4, g1Data: 31, align: []int{6, 22, 38}},
	{maxBytes: 152, totalCW: 242, ecPerB: 22, g1Count: 2, g1Data: 38, g2Count: 2, g2Data: 39, align: []int{6, 24, 42}},
	{maxBytes: 180, totalCW: 292, ecPerB: 22, g1Count: 3, g1Data: 36, g2Count: 2, g2Data: 37, align: []int{6, 26, 46}},
	{maxBytes: 213, totalCW: 346, ecPerB: 26, g1Count: 4, g1Data: 43, g2Count: 1, g2Data: 44, align: []int{6, 28, 50}},
}

// qrSVG encodes data as a deterministic inline SVG QR code with a 4-module
// white quiet zone and pure black foreground modules (guaranteed contrast in
// both light and dark themes). Returns ("", false) if data is empty or exceeds
// Version 10-M capacity (213 bytes).
func qrSVG(data, ariaLabel string) (template.HTML, bool) {
	raw := []byte(data)
	ver := qrSelectVersion(len(raw))
	if ver == 0 {
		return "", false
	}
	grid, n := qrEncode(ver, raw)
	vb := n + 2*qrQuietZone

	var path strings.Builder
	for y := range n {
		for x := 0; x < n; {
			if !grid[y*n+x] {
				x++
				continue
			}
			x0 := x
			for x < n && grid[y*n+x] {
				x++
			}
			w := x - x0
			path.WriteByte('M')
			path.WriteString(strconv.Itoa(x0 + qrQuietZone))
			path.WriteByte(' ')
			path.WriteString(strconv.Itoa(y + qrQuietZone))
			path.WriteByte('h')
			path.WriteString(strconv.Itoa(w))
			path.WriteString("v1h-")
			path.WriteString(strconv.Itoa(w))
			path.WriteByte('z')
		}
	}

	escLabel := template.HTMLEscapeString(ariaLabel)
	svg := fmt.Sprintf(
		`<svg class="qr-code" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="%s" shape-rendering="crispEdges"><title>%s</title><rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="%s"/></svg>`,
		vb, vb, escLabel, escLabel, vb, vb, path.String(),
	)
	//nolint:gosec // G203: coordinates are pure integers from the QR matrix and escLabel is HTML-escaped.
	return template.HTML(svg), true
}

func qrSelectVersion(n int) int {
	if n <= 0 {
		return 0
	}
	for v := 1; v < len(qrVersions); v++ {
		if n <= qrVersions[v].maxBytes {
			return v
		}
	}
	return 0
}

func qrEncode(ver int, payload []byte) ([]bool, int) {
	spec := qrVersions[ver]
	n := 21 + 4*(ver-1)

	// 1. Build Byte-mode data codewords with terminator and 0xEC/0x11 padding.
	dataCW := qrBuildDataCodewords(ver, spec, payload)

	// 2. Split into RS blocks, compute EC codewords, and interleave.
	stream := qrInterleave(spec, dataCW)

	// 3. Place fixed function patterns and reserve format/version areas.
	base := make([]bool, n*n)
	isFunc := make([]bool, n*n)
	qrDrawFunctionPatterns(base, isFunc, n, ver, spec.align)

	// 4. Write data+EC bit stream into non-function modules in zig-zag order.
	qrPlaceDataBits(base, isFunc, n, stream)

	// 5. Evaluate all 8 ISO/IEC 18004 data masks and pick the lowest penalty.
	bestMask := 0
	bestPenalty := -1
	var bestGrid []bool
	cand := make([]bool, n*n)
	for mask := range 8 {
		copy(cand, base)
		qrApplyMask(cand, isFunc, n, mask)
		qrDrawFormatInfo(cand, n, mask)
		p := qrPenalty(cand, n)
		if bestPenalty < 0 || p < bestPenalty {
			bestPenalty = p
			bestMask = mask
			if bestGrid == nil {
				bestGrid = make([]bool, n*n)
			}
			copy(bestGrid, cand)
		}
	}
	_ = bestMask
	return bestGrid, n
}

func qrBuildDataCodewords(ver int, spec qrVersionSpec, payload []byte) []byte {
	totalDataCW := spec.g1Count*spec.g1Data + spec.g2Count*spec.g2Data
	totalDataBits := totalDataCW * 8

	bits := make([]byte, 0, totalDataBits)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}

	// Byte mode indicator (0100) + 8-bit (v1..9) or 16-bit (v10) character count.
	appendBits(0x4, 4)
	countBits := 8
	if ver >= 10 {
		countBits = 16
	}
	appendBits(len(payload), countBits)
	for _, b := range payload {
		appendBits(int(b), 8)
	}
	// Up to 4 zero terminator bits.
	term := min(4, totalDataBits-len(bits))
	appendBits(0, term)
	// Pad to next byte boundary.
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}

	out := make([]byte, 0, totalDataCW)
	for i := 0; i < len(bits); i += 8 {
		var b byte
		for j := range 8 {
			b = (b << 1) | bits[i+j]
		}
		out = append(out, b)
	}
	pad := [2]byte{0xEC, 0x11}
	for i := 0; len(out) < totalDataCW; i++ {
		out = append(out, pad[i&1])
	}
	return out
}

func qrInterleave(spec qrVersionSpec, dataCW []byte) []byte {
	numBlocks := spec.g1Count + spec.g2Count
	dataBlocks := make([][]byte, numBlocks)
	ecBlocks := make([][]byte, numBlocks)
	gen := qrRSGenerator(spec.ecPerB)

	off := 0
	maxDataLen := spec.g1Data
	for b := range numBlocks {
		dLen := spec.g1Data
		if b >= spec.g1Count {
			dLen = spec.g2Data
			if dLen > maxDataLen {
				maxDataLen = dLen
			}
		}
		blk := dataCW[off : off+dLen]
		off += dLen
		dataBlocks[b] = blk
		ecBlocks[b] = qrRSRemainder(blk, gen)
	}

	out := make([]byte, 0, spec.totalCW)
	for i := range maxDataLen {
		for b := range numBlocks {
			if i < len(dataBlocks[b]) {
				out = append(out, dataBlocks[b][i])
			}
		}
	}
	for i := range spec.ecPerB {
		for b := range numBlocks {
			out = append(out, ecBlocks[b][i])
		}
	}
	return out
}

// GF(256) multiplication modulo x^8 + x^4 + x^3 + x^2 + 1 (0x11d).
func qrGFMul(a, b byte) byte {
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

// qrRSGenerator returns the coefficients [c_{d-1}, ..., c_0] of the monic
// Reed-Solomon generator polynomial prod_{i=0}^{d-1} (x - alpha^i) in GF(256),
// omitting the leading x^d term (which is always 1).
func qrRSGenerator(deg int) []byte {
	gen := make([]byte, deg)
	gen[deg-1] = 1
	root := byte(1)
	for range deg {
		for j := range deg {
			gen[j] = qrGFMul(gen[j], root)
			if j+1 < deg {
				gen[j] ^= gen[j+1]
			}
		}
		root = qrGFMul(root, 2)
	}
	return gen
}

func qrRSRemainder(data, gen []byte) []byte {
	deg := len(gen)
	rem := make([]byte, deg)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[deg-1] = 0
		for j := range deg {
			rem[j] ^= qrGFMul(gen[j], factor)
		}
	}
	return rem
}

func qrDrawFunctionPatterns(grid, isFunc []bool, n, ver int, align []int) {
	setFn := func(y, x int, dark bool) {
		grid[y*n+x] = dark
		isFunc[y*n+x] = true
	}

	// 1. Three 7x7 finder patterns + 1-module white separators.
	for _, corner := range [3][2]int{{0, 0}, {0, n - 7}, {n - 7, 0}} {
		fy, fx := corner[0], corner[1]
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				y, x := fy+dy, fx+dx
				if y < 0 || y >= n || x < 0 || x >= n {
					continue
				}
				dark := false
				if dy >= 0 && dy <= 6 && dx >= 0 && dx <= 6 {
					dist := max(qrAbs(dy-3), qrAbs(dx-3))
					dark = dist != 2
				}
				setFn(y, x, dark)
			}
		}
	}

	// 2. Timing patterns on row 6 and column 6.
	for i := 8; i < n-8; i++ {
		dark := i%2 == 0
		setFn(6, i, dark)
		setFn(i, 6, dark)
	}

	// 3. 5x5 alignment patterns (skipping finder corners).
	for ri, cy := range align {
		for ci, cx := range align {
			if (ri == 0 && ci == 0) || (ri == 0 && ci == len(align)-1) || (ri == len(align)-1 && ci == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					setFn(cy+dy, cx+dx, max(qrAbs(dy), qrAbs(dx)) != 1)
				}
			}
		}
	}

	// 4. Reserve format information modules + always-dark module at (4*v+9, 8).
	for i := range 9 {
		if i != 6 {
			setFn(8, i, false)
			setFn(i, 8, false)
		}
	}
	for i := range 8 {
		setFn(8, n-1-i, false)
		setFn(n-1-i, 8, false)
	}
	setFn(4*ver+9, 8, true)

	// 5. Version information (18-bit Golay(18, 6)) for Versions 7..10.
	if ver >= 7 {
		bits := qrVersionInfo(ver)
		for i := range 18 {
			dark := (bits>>i)&1 != 0
			a := i / 3
			b := n - 11 + (i % 3)
			setFn(b, a, dark)
			setFn(a, b, dark)
		}
	}
}

func qrVersionInfo(ver int) int {
	rem := ver
	for range 12 {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1f25)
	}
	return (ver << 12) | rem
}

func qrDrawFormatInfo(grid []bool, n, mask int) {
	// EC Level M indicator is 00 (0), so 5-bit format data is mask (0..7).
	rem := mask
	for range 10 {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := ((mask << 10) | rem) ^ 0x5412

	// Copy 1: around top-left finder.
	for i := range 6 {
		grid[i*n+8] = (bits>>i)&1 != 0
	}
	grid[7*n+8] = (bits>>6)&1 != 0
	grid[8*n+8] = (bits>>7)&1 != 0
	grid[8*n+7] = (bits>>8)&1 != 0
	for i := 9; i < 15; i++ {
		grid[8*n+(14-i)] = (bits>>i)&1 != 0
	}

	// Copy 2: top-right row 8 (bits 0..7) and bottom-left col 8 (bits 8..14).
	for i := range 8 {
		grid[8*n+(n-1-i)] = (bits>>i)&1 != 0
	}
	for i := 8; i < 15; i++ {
		grid[(n-15+i)*n+8] = (bits>>i)&1 != 0
	}
	grid[(n-8)*n+8] = true // dark module
}

func qrPlaceDataBits(grid, isFunc []bool, n int, stream []byte) {
	bitIdx := 0
	totalBits := len(stream) * 8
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
			for _, col := range [2]int{x, x - 1} {
				if isFunc[y*n+col] {
					continue
				}
				if bitIdx < totalBits {
					grid[y*n+col] = (stream[bitIdx>>3]>>(7-(bitIdx&7)))&1 != 0
					bitIdx++
				} else {
					grid[y*n+col] = false
				}
			}
		}
		upward = !upward
	}
}

func qrApplyMask(grid, isFunc []bool, n, mask int) {
	for y := range n {
		for x := range n {
			if isFunc[y*n+x] {
				continue
			}
			var invert bool
			switch mask {
			case 0:
				invert = (y+x)%2 == 0
			case 1:
				invert = y%2 == 0
			case 2:
				invert = x%3 == 0
			case 3:
				invert = (y+x)%3 == 0
			case 4:
				invert = (y/2+x/3)%2 == 0
			case 5:
				invert = (y*x)%2+(y*x)%3 == 0
			case 6:
				invert = ((y*x)%2+(y*x)%3)%2 == 0
			case 7:
				invert = ((y+x)%2+(y*x)%3)%2 == 0
			}
			if invert {
				grid[y*n+x] = !grid[y*n+x]
			}
		}
	}
}

// qrPenalty computes the ISO/IEC 18004 Section 7.8.3.1 mask evaluation score.
func qrPenalty(grid []bool, n int) int {
	score := 0

	// Rules 1 & 3 across rows and columns.
	scoreLine := func(get func(i int) bool) {
		runColor := get(0)
		runLen := 1
		window := 0
		if runColor {
			window = 1
		}
		for i := 1; i < n; i++ {
			c := get(i)
			if c == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runColor = c
				runLen = 1
			}
			window = ((window << 1) & 0x7ff)
			if c {
				window |= 1
			}
			if i >= 10 && (window == 0x5d0 || window == 0x05d) {
				score += 40
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}
	for r := range n {
		scoreLine(func(c int) bool { return grid[r*n+c] })
	}
	for c := range n {
		scoreLine(func(r int) bool { return grid[r*n+c] })
	}

	// Rule 2: 2x2 same-color blocks.
	for y := range n - 1 {
		for x := range n - 1 {
			c := grid[y*n+x]
			if c == grid[y*n+x+1] && c == grid[(y+1)*n+x] && c == grid[(y+1)*n+x+1] {
				score += 3
			}
		}
	}

	// Rule 4: balance of dark and light modules.
	dark := 0
	for _, m := range grid {
		if m {
			dark++
		}
	}
	total := n * n
	diff := qrAbs(dark*20 - total*10)
	if k := (diff+total-1)/total - 1; k > 0 {
		score += k * 10
	}
	return score
}

func qrAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
