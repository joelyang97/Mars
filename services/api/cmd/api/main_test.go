package main

import (
	"strings"
	"testing"

	"github.com/joelabx/mars/services/api/internal/modules/auth"
)

func TestValidateUserFlags(t *testing.T) {
	for _, tc := range []struct {
		name, email, role string
		valid             bool
	}{
		{"owner", "owner@example.test", "owner", true},
		{"editor", "editor@example.test", "editor", true},
		{"at limit", strings.Repeat("a", auth.MaxEmailBytes-2) + "@b", "owner", true},
		{"over limit", strings.Repeat("a", auth.MaxEmailBytes-1) + "@b", "owner", false},
		{"invalid format", "@example.test", "owner", false},
		{"nul", "owner\x00@example.test", "owner", false},
		{"missing email", "", "owner", false},
		{"invalid role", "owner@example.test", "admin", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateUserFlags(tc.email, tc.role); (err == nil) != tc.valid {
				t.Fatalf("valid=%t, got %v", tc.valid, err)
			}
		})
	}
}

func TestReadPasswordInput(t *testing.T) {
	sample := strings.Repeat("字", minPasswordLen)
	maximum := strings.Repeat("字", 340) + "abcd"
	tooLong := maximum + "x"
	for _, tc := range []struct {
		name, input, want string
		stdin             bool
	}{
		{"two lines", sample + "\n" + sample + "\n", sample, false},
		{"CRLF and EOF", sample + "\r\n" + sample, sample, false},
		{"mismatch", sample + "\n" + sample + "x\n", "", false},
		{"no confirmation", sample + "\n", "", false},
		{"too short", "short\n", "", true},
		{"single line mode", sample + "\r\n", sample, true},
		{"standalone maximum", maximum + "\r\n", maximum, true},
		{"confirmed maximum", maximum + "\r\n" + maximum + "\r\n", maximum, false},
		{"standalone over limit", tooLong + "\r\n", "", true},
		{"confirmation over limit", maximum + "\r\n" + tooLong + "\r\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readPasswordInput(strings.NewReader(tc.input), tc.stdin)
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Fatalf("expected length=%d, got length=%d, err=%v", len(tc.want), len(got), err)
			}
		})
	}
}
