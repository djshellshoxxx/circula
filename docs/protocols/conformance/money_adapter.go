//go:build ignore

// Isolated CPS-001 adapter; build explicitly, never included in the application.
package main

import (
	"encoding/json"
	"os"
	"strconv"

	"github.com/djshellshoxxx/circula/internal/domain"
)

type vector struct {
	Op       string `json:"op"`
	Text     string `json:"text"`
	Decimals int    `json:"decimals"`
	A        string `json:"a"`
	B        string `json:"b"`
}
type result struct {
	Value  string `json:"value,omitempty"`
	Field  string `json:"field,omitempty"`
	Detail string `json:"detail,omitempty"`
	Code   string `json:"code,omitempty"`
	OK     *bool  `json:"ok,omitempty"`
}

func integer(s string) int64 {
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		panic(err)
	}
	return v
}
func eval(v vector) result {
	switch v.Op {
	case "parse":
		n, err := domain.ParseAmount(v.Text, v.Decimals)
		if err != nil {
			e := err.(*domain.Error)
			return result{Field: e.Fields[0].Field, Detail: e.Fields[0].Detail, Code: string(e.Code)}
		}
		return result{Value: strconv.FormatInt(n, 10)}
	case "format":
		if v.Decimals < 0 || v.Decimals > 4 {
			panic("outside fixture profile")
		}
		return result{Value: domain.FormatAmount(integer(v.A), v.Decimals)}
	case "checked", "bounded":
		a, b := integer(v.A), integer(v.B)
		var n int64
		var ok bool
		if v.Op == "checked" {
			n, ok = domain.AddChecked(a, b)
		} else {
			n, ok = domain.AddBounded(a, b)
		}
		return result{Value: strconv.FormatInt(n, 10), OK: &ok}
	default:
		panic("unknown operation")
	}
}
func main() {
	var vs []vector
	if err := json.NewDecoder(os.Stdin).Decode(&vs); err != nil {
		panic(err)
	}
	out := make([]result, 0, len(vs))
	for _, v := range vs {
		out = append(out, eval(v))
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
