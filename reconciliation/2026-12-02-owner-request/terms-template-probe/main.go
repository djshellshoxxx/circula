// Standard-library rendering of the actual base/terms templates only.
// No Circula HTTP, service, database or browser execution occurs here.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type fieldError struct{ Field, Text string }
type terms struct { Version int; PublishedAt time.Time }
type termsData struct { Terms *terms; Paras []string; Accepted int; NeedsAcceptance bool; Next string }
type page struct {
	Title, NetName, Slug, CSRF, Summary, ReqID, Flash, Notice, Warn, FrozenSince, SnapshotAt string
	Authed bool
	Errors []fieldError
	V map[string]string
	D termsData
}
func (p *page) Err(k string) string { for _, e:=range p.Errors { if e.Field==k { return e.Text } }; return "" }
func (p *page) Val(k string) string { return p.V[k] }
func (p *page) Time(t time.Time) string { return t.Format(time.RFC3339) }

func main() {
	if len(os.Args)!=3 { panic("usage: probe REPOSITORY OUTPUT_DIRECTORY") }
	repo,outDir:=os.Args[1],os.Args[2]
	if err:=os.MkdirAll(outDir,0755);err!=nil {panic(err)}
	raw,err:=os.ReadFile(filepath.Join(repo,"internal/web/messages/en.json"));if err!=nil {panic(err)}
	var catalogue map[string]struct{ Other string `json:"other"` }
	if err:=json.Unmarshal(raw,&catalogue);err!=nil {panic(err)}
	msg:=func(k string,args ...any) string {v,ok:=catalogue[k];if !ok {panic(k)};if len(args)==0 {return v.Other};return fmt.Sprintf(v.Other,args...)}
	funcs:=template.FuncMap{
		"msg":msg,
		"msgAround":func(k string,args ...any) any {args=append(args,"PROBE-SLOT");s:=msg(k,args...);a,b,_:=strings.Cut(s,"PROBE-SLOT");return struct{Before,After string}{a,b}},
		"dict":func(kv ...any) map[string]any {m:=map[string]any{};for i:=0;i<len(kv);i+=2 {m[kv[i].(string)]=kv[i+1]};return m},
		"eq2":func(a,b any) bool{return a==b},"time":func(v any)any{return v},
	}
	tmpl:=template.New("terms-probe").Funcs(funcs)
	for _,name:=range []string{"base.html","terms.html"} {data,e:=os.ReadFile(filepath.Join(repo,"internal/web/templates",name));if e!=nil {panic(e)};if _,e=tmpl.Parse(string(data));e!=nil {panic(e)}}
	controlRE:=regexp.MustCompile(`<input\b[^>]*name="accept"[^>]*>`)
	failed:=false
	for _,state:=range []string{"fresh","refused","accepted","no-terms"} {
		p:=&page{Title:msg("terms.title"),NetName:"Probe network",Slug:"probe",CSRF:"probe-csrf",D:termsData{
			Terms:&terms{Version:1,PublishedAt:time.Date(2026,3,1,12,0,0,0,time.UTC)},Paras:[]string{"Terms <em> & 100%"},NeedsAcceptance:true,Next:"/n/probe/trades/new"}}
		if state=="refused" {p.Summary=msg("terms.accept_required");p.Errors=[]fieldError{{"accept",msg("terms.accept_field")}}}
		if state=="accepted" {p.D.NeedsAcceptance=false;p.D.Accepted=1}
		if state=="no-terms" {p.D=termsData{}}
		var b bytes.Buffer;if err:=tmpl.ExecuteTemplate(&b,"base",p);err!=nil {panic(err)}
		body:=b.String();if err:=os.WriteFile(filepath.Join(outDir,state+".html"),[]byte(body),0644);err!=nil {panic(err)}
		controls:=controlRE.FindAllString(body,-1)
		ok:=true
		if state=="accepted"||state=="no-terms" {ok=len(controls)==0} else {
			ok=len(controls)==1&&strings.Count(body,`id="f-accept"`)==1&&strings.Contains(body,`name="version" value="1"`)&&strings.Contains(body,`name="next" value="/n/probe/trades/new"`)
			if len(controls)==1 {c:=controls[0];ok=ok&&strings.Contains(c,`id="f-accept"`)&&strings.Contains(c,`type="checkbox"`)&&!strings.Contains(c," checked")
				if state=="refused" {ok=ok&&strings.Contains(c,`aria-invalid="true"`)&&strings.Contains(c,`aria-describedby="e-accept"`)&&strings.Contains(body,`href="#f-accept"`)} else {ok=ok&&!strings.Contains(c,"aria-invalid")&&!strings.Contains(c,"aria-describedby")}
				fmt.Printf("%s control: %s\n",state,c)
			}
		}
		fmt.Printf("%s geometry: %v\n",state,ok);if !ok {failed=true}
	}
	if failed {os.Exit(1)}
}
