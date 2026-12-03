// This is a standard-library-only render probe of the actual base/leave
// templates. It does not execute Circula HTTP handlers, services or SQLite.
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
)

type fieldError struct{ Field, Text string }
type preview struct { Blockers []string; Rule string; Balance int64; Decimals, OpenProposals int }
type page struct {
	Title, NetName, Slug, CSRF, Summary, ReqID, Flash, Notice, Warn, FrozenSince, SnapshotAt string
	Authed bool
	Errors []fieldError
	V map[string]string
	D preview
}
func (p *page) Err(k string) string { for _, e:=range p.Errors { if e.Field==k { return e.Text } }; return "" }
func (p *page) Val(k string) string { return p.V[k] }

func main() {
	if len(os.Args)!=3 { panic("usage: probe REPOSITORY OUTPUT_DIRECTORY") }
	repo,outDir:=os.Args[1],os.Args[2]
	if err:=os.MkdirAll(outDir,0755);err!=nil { panic(err) }
	raw,err:=os.ReadFile(filepath.Join(repo,"internal/web/messages/en.json"));if err!=nil { panic(err) }
	var catalogue map[string]struct{ Other string `json:"other"` }
	if err:=json.Unmarshal(raw,&catalogue);err!=nil { panic(err) }
	msg:=func(k string,args ...any) string { v,ok:=catalogue[k];if !ok { panic(k) };if len(args)==0 { return v.Other };return fmt.Sprintf(v.Other,args...) }
	funcs:=template.FuncMap{
		"msg":msg,
		"msgAround":func(k string,args ...any) any { args=append(args,"PROBE-SLOT");s:=msg(k,args...);a,b,_:=strings.Cut(s,"PROBE-SLOT");return struct{Before,After string}{a,b} },
		"amt":func(n int64,dec int) string { return fmt.Sprintf("%d",n) },
		"dict":func(kv ...any) map[string]any { m:=map[string]any{};for i:=0;i<len(kv);i+=2 {m[kv[i].(string)]=kv[i+1]};return m },
		"eq2":func(a,b any) bool{return a==b}, "time":func(v any)any{return v},
	}
	tmpl:=template.New("leave-probe").Funcs(funcs)
	for _,name:=range []string{"base.html","leave.html"} { data,e:=os.ReadFile(filepath.Join(repo,"internal/web/templates",name));if e!=nil { panic(e) };if _,e=tmpl.Parse(string(data));e!=nil { panic(e) } }
	controlRE:=regexp.MustCompile(`<input\b[^>]*name="confirm"[^>]*>`)
	failed:=false
	for _,state:=range []string{"fresh","refused","blocked"} {
		p:=&page{Title:msg("leave.title"),NetName:"Probe network",Slug:"probe",CSRF:"probe-csrf",D:preview{Rule:"retain",Decimals:2},V:map[string]string{"reason":"Moving <em> & 100%"}}
		if state=="refused" {p.Summary=msg("leave.confirm_required");p.Errors=[]fieldError{{"confirm",msg("leave.confirm_error")}}}
		if state=="blocked" {p.D.Blockers=[]string{"last active administrator"}}
		var b bytes.Buffer
		if err:=tmpl.ExecuteTemplate(&b,"base",p);err!=nil {panic(err)}
		body:=b.String();if err:=os.WriteFile(filepath.Join(outDir,state+".html"),[]byte(body),0644);err!=nil {panic(err)}
		controls:=controlRE.FindAllString(body,-1)
		ok:=strings.Contains(body,`action="/n/probe/export"`)
		if state=="blocked" {ok=ok&&len(controls)==0&&!strings.Contains(body,`action="/n/probe/leave"`)} else {
			ok=ok&&len(controls)==1&&strings.Count(body,`id="f-confirm"`)==1
			if len(controls)==1 {
				c:=controls[0];ok=ok&&strings.Contains(c,`id="f-confirm"`)&&strings.Contains(c,`type="checkbox"`)&&!strings.Contains(c," checked")
				if state=="refused" {ok=ok&&strings.Contains(c,`aria-invalid="true"`)&&strings.Contains(c,`aria-describedby="e-confirm"`)&&strings.Contains(body,`href="#f-confirm"`)} else {ok=ok&&!strings.Contains(c,"aria-invalid")&&!strings.Contains(c,"aria-describedby")}
				fmt.Printf("%s control: %s\n",state,c)
			}
		}
		fmt.Printf("%s geometry: %v\n",state,ok);if !ok {failed=true}
	}
	if failed {os.Exit(1)}
}
