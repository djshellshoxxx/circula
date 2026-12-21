package protocolcheck

import (
	"errors"
	"math"
	"strconv"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
)

type moneyModelDoc struct {
	Constants struct {
		MinInt64    string `json:"min_int64"`
		MaxInt64    string `json:"max_int64"`
		MaxBalance  string `json:"max_balance"`
		MaxDecimals int    `json:"max_decimals"`
	} `json:"constants"`
	Vectors []struct {
		Input struct {
			Op       string `json:"op"`
			Text     string `json:"text"`
			Decimals int    `json:"decimals"`
			A        string `json:"a"`
			B        string `json:"b"`
		} `json:"input"`
		Expected struct {
			Value  string `json:"value"`
			Code   string `json:"code"`
			Field  string `json:"field"`
			Detail string `json:"detail"`
			OK     *bool  `json:"ok"`
		} `json:"expected"`
	} `json:"vectors"`
}

func TestMoneyModelConformance(t *testing.T) {
	var doc moneyModelDoc
	loadProtocolJSON(t, "money-model.json", &doc)

	if domain.MaxDecimals != doc.Constants.MaxDecimals {
		t.Errorf("domain.MaxDecimals = %d, want %d", domain.MaxDecimals, doc.Constants.MaxDecimals)
	}
	if got := strconv.FormatInt(domain.MaxBalance, 10); got != doc.Constants.MaxBalance {
		t.Errorf("domain.MaxBalance = %s, want %s", got, doc.Constants.MaxBalance)
	}
	if got := strconv.FormatInt(math.MinInt64, 10); got != doc.Constants.MinInt64 {
		t.Errorf("math.MinInt64 = %s, want %s", got, doc.Constants.MinInt64)
	}
	if got := strconv.FormatInt(math.MaxInt64, 10); got != doc.Constants.MaxInt64 {
		t.Errorf("math.MaxInt64 = %s, want %s", got, doc.Constants.MaxInt64)
	}
	if len(doc.Vectors) == 0 {
		t.Fatal("money-model.json has no vectors")
	}

	parseI64 := func(s string) int64 {
		t.Helper()
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse int64 %q: %v", s, err)
		}
		return v
	}

	for i, vec := range doc.Vectors {
		switch vec.Input.Op {
		case "parse":
			got, err := domain.ParseAmount(vec.Input.Text, vec.Input.Decimals)
			if vec.Expected.Code != "" {
				if err == nil {
					t.Errorf("vector[%d] parse(%q, %d) = %d, want error code %s",
						i, vec.Input.Text, vec.Input.Decimals, got, vec.Expected.Code)
					continue
				}
				var de *domain.Error
				if !errors.As(err, &de) {
					t.Errorf("vector[%d] parse(%q, %d) error = %T (%v), want *domain.Error",
						i, vec.Input.Text, vec.Input.Decimals, err, err)
					continue
				}
				if string(de.Code) != vec.Expected.Code {
					t.Errorf("vector[%d] error code = %q, want %q", i, de.Code, vec.Expected.Code)
				}
				if len(de.Fields) != 1 || de.Fields[0].Field != vec.Expected.Field || de.Fields[0].Detail != vec.Expected.Detail {
					t.Errorf("vector[%d] error fields = %+v, want field=%q detail=%q",
						i, de.Fields, vec.Expected.Field, vec.Expected.Detail)
				}
				continue
			}
			if err != nil {
				t.Errorf("vector[%d] parse(%q, %d) unexpected error: %v", i, vec.Input.Text, vec.Input.Decimals, err)
				continue
			}
			if gotStr := strconv.FormatInt(got, 10); gotStr != vec.Expected.Value {
				t.Errorf("vector[%d] parse(%q, %d) = %s, want %s", i, vec.Input.Text, vec.Input.Decimals, gotStr, vec.Expected.Value)
			}

		case "format":
			a := parseI64(vec.Input.A)
			got := domain.FormatAmount(a, vec.Input.Decimals)
			if got != vec.Expected.Value {
				t.Errorf("vector[%d] format(%s, %d) = %q, want %q", i, vec.Input.A, vec.Input.Decimals, got, vec.Expected.Value)
			}

		case "checked":
			if vec.Expected.OK == nil {
				t.Fatalf("vector[%d] checked missing expected.ok", i)
			}
			a, b := parseI64(vec.Input.A), parseI64(vec.Input.B)
			got, ok := domain.AddChecked(a, b)
			if ok != *vec.Expected.OK || strconv.FormatInt(got, 10) != vec.Expected.Value {
				t.Errorf("vector[%d] add_checked(%s, %s) = (%d, %t), want (%s, %t)",
					i, vec.Input.A, vec.Input.B, got, ok, vec.Expected.Value, *vec.Expected.OK)
			}

		case "bounded":
			if vec.Expected.OK == nil {
				t.Fatalf("vector[%d] bounded missing expected.ok", i)
			}
			a, b := parseI64(vec.Input.A), parseI64(vec.Input.B)
			got, ok := domain.AddBounded(a, b)
			if ok != *vec.Expected.OK || strconv.FormatInt(got, 10) != vec.Expected.Value {
				t.Errorf("vector[%d] add_bounded(%s, %s) = (%d, %t), want (%s, %t)",
					i, vec.Input.A, vec.Input.B, got, ok, vec.Expected.Value, *vec.Expected.OK)
			}

		default:
			t.Fatalf("vector[%d] unknown op %q", i, vec.Input.Op)
		}
	}
}
