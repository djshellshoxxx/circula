package main

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
)

type probe struct {
	name, target, contentType, body string
	limit int64
}

func request(p probe) *http.Request {
	r := httptest.NewRequest(http.MethodPost, p.target, strings.NewReader(p.body))
	r.Header.Set("Content-Type", p.contentType)
	if p.limit > 0 {
		r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, p.limit)
	}
	return r
}

func main() {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, field := range [][2]string{{"csrf", "valid-csrf"}, {"amount", "12.34"}, {"reason", "adjust requested"}} {
		if err := mw.WriteField(field[0], field[1]); err != nil { panic(err) }
	}
	if err := mw.Close(); err != nil { panic(err) }
	urlencoded := "application/x-www-form-urlencoded"
	probes := []probe{
		{"bad percent amount", "/limit", urlencoded, "csrf=valid-csrf&amount=%zz&reason=adjust+requested", 0},
		{"bad semicolon amount", "/limit", urlencoded, "csrf=valid-csrf&amount=10;0&reason=adjust+requested", 0},
		{"bad closure notice", "/close", urlencoded, "csrf=valid-csrf&confirm=town&reason=close+requested&notice_days=%zz", 0},
		{"bad query valid body", "/limit?unused=%zz", urlencoded, "csrf=valid-csrf&amount=12.34&reason=adjust+requested", 0},
		{"oversized urlencoded body", "/limit", urlencoded, "csrf=valid-csrf&amount=12.34&reason="+strings.Repeat("x", 256), 80},
		{"valid multipart", "/limit", mw.FormDataContentType(), body.String(), 0},
		{"multipart bad query", "/limit?unused=%zz", mw.FormDataContentType(), body.String(), 0},
		{"truncated multipart", "/limit", mw.FormDataContentType(), strings.TrimSuffix(body.String(), "\r\n--"+mw.Boundary()+"--\r\n"), 0},
		{"oversized multipart", "/limit", mw.FormDataContentType(), body.String(), 80},
	}
	for _, p := range probes {
		r := request(p)
		err := r.ParseForm()
		fmt.Printf("%s | ParseForm err=%v fields=%v repeat=%v\n", p.name, err, r.PostForm, r.ParseForm())
		r = request(p)
		err = r.ParseMultipartForm(1 << 20)
		fmt.Printf("%s | ParseMultipartForm err=%v fields=%v\n", p.name, err, r.PostForm)
		if r.MultipartForm != nil { _ = r.MultipartForm.RemoveAll() }
		r = request(p)
		csrf := r.PostFormValue("csrf")
		fmt.Printf("%s | implicit csrf=%q amount=%q notice=%q reason=%q laterParseForm=%v\n", p.name, csrf, r.PostFormValue("amount"), r.PostFormValue("notice_days"), r.PostFormValue("reason"), r.ParseForm())
		if r.MultipartForm != nil { _ = r.MultipartForm.RemoveAll() }
	}
}
