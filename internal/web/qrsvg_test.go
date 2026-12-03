package web

import (
	"encoding/xml"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"rsc.io/qr"
)

const qrCanary = "otpauth://totp/Circula:alice?secret=Zq81canaryZQ81CANARY&issuer=Circula&algorithm=SHA1&digits=6&period=30"

var qrRectRe = regexp.MustCompile(`<rect x="(\d+)" y="(\d+)" width="(\d+)" height="1"/>`)

// UX-053: the SVG is a faithful, CSP-clean drawing of the URI at level M with a four-module quiet zone.
func TestQRSVGMatchesEncoder(t *testing.T) {
	out, err := qrSVG(qrCanary, "QR code for your authenticator app")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	code, err := qr.Encode(qrCanary, qr.M)
	if err != nil {
		t.Fatal(err)
	}
	n, dim := code.Size, code.Size+2*qrQuiet
	if !strings.Contains(s, `viewBox="0 0 `+strconv.Itoa(dim)+` `+strconv.Itoa(dim)+`"`) || !strings.Contains(s, `role="img"`) ||
		!strings.Contains(s, `aria-label="QR code for your authenticator app"`) {
		t.Fatalf("svg frame: %.200s", s)
	}
	grid := make([][]bool, dim)
	for i := range grid {
		grid[i] = make([]bool, dim)
	}
	dark := 0
	for _, m := range qrRectRe.FindAllStringSubmatch(s, -1) {
		x, y, w := atoi(m[1]), atoi(m[2]), atoi(m[3])
		for i := x; i < x+w; i++ {
			grid[y][i] = true
			dark++
		}
	}
	want := 0
	for y := 0; y < dim; y++ {
		for x := 0; x < dim; x++ {
			inside := x >= qrQuiet && x < qrQuiet+n && y >= qrQuiet && y < qrQuiet+n
			if inside && code.Black(x-qrQuiet, y-qrQuiet) {
				want++
				if !grid[y][x] {
					t.Fatalf("module %d,%d should be dark", x, y)
				}
			} else if grid[y][x] {
				t.Fatalf("module %d,%d should be light (quiet zone or light module)", x, y)
			}
		}
	}
	if dark != want || want == 0 {
		t.Errorf("dark modules %d, want %d", dark, want)
	}
	// The data are the URI, and level M: a different level draws a different matrix.
	if h, _ := qr.Encode(qrCanary, qr.H); h.Size == n && sameMatrix(h, code) {
		t.Error("level M not distinguishable from H")
	}
	for _, bad := range []string{"style=", "data:", "<script", "href", "<image", "Zq81canary"} {
		if strings.Contains(s, bad) {
			t.Errorf("svg contains %q", bad)
		}
	}
	var v struct{ XMLName xml.Name }
	if err := xml.Unmarshal([]byte(s), &v); err != nil {
		t.Errorf("not well-formed: %v", err)
	}
}

func TestQRSVGEscapesLabelAndRejectsOversize(t *testing.T) {
	out, err := qrSVG("x", `a"><script>`)
	if err != nil || strings.Contains(string(out), "<script>") || strings.Contains(string(out), `a">`) {
		t.Errorf("label not escaped: %v %.150s", err, out)
	}
	in := "Zq81canary" + strings.Repeat("a", 5000)
	o, err := qrSVG(in, "l")
	if err == nil || o != "" {
		t.Fatal("oversize input must error with no output")
	}
	if strings.Contains(err.Error(), "Zq81canary") {
		t.Error("error leaks the encoded text")
	}
}

func sameMatrix(a, b *qr.Code) bool {
	for y := 0; y < a.Size; y++ {
		for x := 0; x < a.Size; x++ {
			if a.Black(x, y) != b.Black(x, y) {
				return false
			}
		}
	}
	return true
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// UX-053: the pending-enrolment page carries the QR, no-store, a typed key, and the secret only in text.
func TestMFAEnrolQRPage(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	pg1 := b.get("/account/security/mfa/enrol")
	if strings.Contains(pg1.Body, "<svg") {
		t.Error("QR shown before enrolment begins")
	}
	pg2 := b.post("/account/security/mfa/enrol", pg1, url.Values{"password": {testPW}})
	m := secretRe.FindStringSubmatch(pg2.Body)
	if m == nil {
		t.Fatalf("no secret: %s", snippet(pg2.Body))
	}
	secret := m[1]
	if !regexp.MustCompile(`<svg [^>]*role="img"[^>]*aria-label="QR code for your authenticator app"`).MatchString(pg2.Body) {
		t.Errorf("no accessible svg: %s", snippet(pg2.Body))
	}
	if got := pg2.Header.Get("Content-Security-Policy"); got != csp {
		t.Errorf("CSP changed on enrolment page: %q", got)
	}
	if got := pg2.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	if !strings.Contains(pg2.Body, "setup key") && !strings.Contains(pg2.Body, secret) {
		t.Error("typed key missing")
	}
	for _, attr := range regexp.MustCompile(`(?:href|src|action)="[^"]*"`).FindAllString(pg2.Body, -1) {
		if strings.Contains(attr, secret) {
			t.Errorf("secret in %s", attr)
		}
	}
	if strings.Contains(pg2.Body, "style=") || strings.Contains(pg2.Body, "data:") {
		t.Error("inline style or data: URI on enrolment page")
	}
	// after confirmation no QR comes back
	ok := b.post("/account/security/mfa/enrol/confirm", pg2, url.Values{"password": {testPW}, "code": {webTOTP(t, secret, w.env.Clock.Now())}})
	if strings.Contains(ok.Body, "<svg") {
		t.Error("QR on recovery page")
	}
	if p := b.get("/account/security/mfa/enrol"); strings.Contains(p.Body, "<svg") {
		t.Error("QR after enrolment")
	}
}
