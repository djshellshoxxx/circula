package probe

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractedFormParser(t *testing.T) {
	makeMultipart := func(padding string) (string, string) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for _, pair := range [][2]string{{"csrf", "retained"}, {"amount", "12.34"}, {"padding", padding}} {
			if err := w.WriteField(pair[0], pair[1]); err != nil { t.Fatal(err) }
		}
		if err := w.Close(); err != nil { t.Fatal(err) }
		return w.FormDataContentType(), b.String()
	}
	mt, mp := makeMultipart("")
	truncatedMP := mp[:strings.LastIndex(mp, "\r\n--")]
	largeMT, largeMP := makeMultipart(strings.Repeat("x", maxFormBodyBytes))
	const ct = "application/x-www-form-urlencoded"
	for _, tc := range []struct {
		name, target, body, contentType, amount string
		bad, tooLarge bool
	}{
		{name:"percent body", body:"csrf=retained&amount=%zz", contentType:ct, bad:true},
		{name:"semicolon body", body:"csrf=retained&amount=4;5", contentType:ct, bad:true},
		{name:"percent query", target:"/form?bad=%zz", body:"csrf=retained&amount=12.34", contentType:ct, bad:true},
		{name:"multipart query", target:"/form?bad=%zz", body:mp, contentType:mt, bad:true},
		{name:"content type", body:"csrf=retained", contentType:ct+"; broken", bad:true},
		{name:"missing boundary", body:mp, contentType:"multipart/form-data", bad:true},
		{name:"truncated multipart", body:truncatedMP, contentType:mt, bad:true},
		{name:"oversize form", body:"padding="+strings.Repeat("x",maxFormBodyBytes), contentType:ct, bad:true, tooLarge:true},
		{name:"oversize multipart", body:largeMP, contentType:largeMT, bad:true, tooLarge:true},
		{name:"valid form", body:"csrf=retained&amount=12.34", contentType:ct, amount:"12.34"},
		{name:"valid multipart", body:mp, contentType:mt, amount:"12.34"},
		{name:"bodyless"},
	} {
		t.Run(tc.name,func(t *testing.T) {
			target:=tc.target
			if target=="" { target="/form" }
			r:=httptest.NewRequest(http.MethodPost,target,strings.NewReader(tc.body))
			r.Header.Set("Content-Type",tc.contentType)
			r.Body=http.MaxBytesReader(httptest.NewRecorder(),r.Body,maxFormBodyBytes)
			err:=parsePostForm(r)
			if r.MultipartForm!=nil { defer r.MultipartForm.RemoveAll() }
			if (err!=nil)!=tc.bad { t.Fatalf("err=%v bad=%v",err,tc.bad) }
			var max *http.MaxBytesError
			tooLarge:=errors.As(err,&max)||errors.Is(err,multipart.ErrMessageTooLarge)
			if tooLarge!=tc.tooLarge { t.Fatalf("err=%T %v tooLarge=%v",err,err,tc.tooLarge) }
			if !tc.bad && r.PostFormValue("amount")!=tc.amount { t.Fatalf("wrong amount: %q",r.PostFormValue("amount")) }
		})
	}
}
