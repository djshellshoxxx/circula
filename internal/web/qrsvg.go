package web

import (
	"fmt"
	"html/template"
	"strings"

	"rsc.io/qr"
)

// qrQuiet is the quiet zone in modules (ISO/IEC 18004 asks for four).
const qrQuiet = 4

// qrSVG draws text as an inline SVG QR code (UX-053), error correction level M,
// with no external service. Dark modules are merged into one rect per
// horizontal run. Only integers are written into attributes; label is escaped.
// The CSP forbids inline style and data: URIs, so sizing is by viewBox and the
// stylesheet's .qr class, and colours are presentation attributes.
func qrSVG(text, label string) (template.HTML, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", fmt.Errorf("qr encode: %w", err)
	}
	n := c.Size
	dim := n + 2*qrQuiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="qr" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="%s" shape-rendering="crispEdges">`,
		dim, dim, template.HTMLEscapeString(label))
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><g fill="#000">`, dim, dim)
	for y := 0; y < n; y++ {
		for x := 0; x < n; {
			if !c.Black(x, y) {
				x++
				continue
			}
			start := x
			for x < n && c.Black(x, y) {
				x++
			}
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="1"/>`, start+qrQuiet, y+qrQuiet, x-start)
		}
	}
	b.WriteString(`</g></svg>`)
	return template.HTML(b.String()), nil //nolint:gosec // numbers and an escaped catalogue label only
}
