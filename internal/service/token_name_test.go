package service

import (
	"strings"
	"testing"
)

func TestNormalizeAPITokenName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		valid bool
	}{
		{name: "empty", input: "", want: "", valid: false},
		{name: "whitespace", input: " \t ", want: "", valid: false},
		{name: "trimmed", input: " cafe ", want: "cafe", valid: true},
		{name: "ASCII at limit", input: strings.Repeat("a", 80), want: strings.Repeat("a", 80), valid: true},
		{name: "ASCII beyond limit", input: strings.Repeat("a", 81), want: strings.Repeat("a", 81), valid: false},
		{name: "Unicode at limit", input: strings.Repeat("é", 80), want: strings.Repeat("é", 80), valid: true},
		{name: "Unicode beyond limit", input: strings.Repeat("é", 81), want: strings.Repeat("é", 81), valid: false},
		{name: "four-byte code points", input: strings.Repeat("雪", 79) + "😀", want: strings.Repeat("雪", 79) + "😀", valid: true},
		{name: "invalid UTF-8", input: string([]byte{0xff}), want: string([]byte{0xff}), valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := normalizeAPITokenName(tt.input)
			if got != tt.want || ok != tt.valid {
				t.Fatalf("normalizeAPITokenName() = (%q, %t), want (%q, %t)", got, ok, tt.want, tt.valid)
			}
		})
	}
}
