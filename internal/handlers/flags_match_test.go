package handlers

import (
	"testing"

	"github.com/aapng-cmd/ctf_platform/internal/models"
)

func TestMatchFlags(t *testing.T) {
	rx := func(p, data string) []models.Flag {
		return []models.Flag{{Type: models.FlagRegex, Content: p, Data: data}}
	}
	cases := []struct {
		name  string
		flags []models.Flag
		in    string
		want  bool
	}{
		{"static", []models.Flag{{Type: models.FlagStatic, Content: "FLAG{a}"}}, "FLAG{a}", true},
		{"static case", []models.Flag{{Type: models.FlagStatic, Content: "FLAG{a}"}}, "flag{a}", false},
		{"static insensitive", []models.Flag{{Type: models.FlagStatic, Content: "FLAG{a}", Data: "case_insensitive"}}, "flag{A}", true},
		{"regex", rx(`FLAG\{\d+\}`, ""), "FLAG{12}", true},
		{"regex must cover the whole answer", rx(`FLAG\{\d+\}`, ""), "xx FLAG{12} yy", false},
		{"regex alternatives are grouped", rx(`cat|dog`, ""), "catalog", false},
		{"regex insensitive", rx(`FLAG\{abc\}`, "case_insensitive"), "Flag{ABC}", true},
		{"insensitive keeps classes", rx(`FLAG\{\D+\}`, "case_insensitive"), "FLAG{12}", false},
	}
	for _, tc := range cases {
		if got := matchFlags(tc.flags, tc.in); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
