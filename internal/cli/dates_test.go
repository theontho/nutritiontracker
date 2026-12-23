package cli

import (
	"testing"
	"time"
)

func TestParseLocalDate(t *testing.T) {
	loc := time.FixedZone("PDT", -7*3600)
	today := time.Date(2026, 8, 10, 12, 30, 0, 0, loc)

	tests := []struct {
		input string
		want  string
	}{
		{"today", "2026-08-10"},
		{"  TODAY  ", "2026-08-10"},
		{"yesterday", "2026-08-09"},
		{"tomorrow", "2026-08-11"},
		{"2026-01-15", "2026-01-15"},
	}

	for _, tc := range tests {
		got, err := ParseLocalDate(tc.input, &today)
		if err != nil {
			t.Errorf("ParseLocalDate(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if FormatISODate(got) != tc.want {
			t.Errorf("ParseLocalDate(%q) = %s, want %s", tc.input, FormatISODate(got), tc.want)
		}
	}

	for _, bad := range []string{"", "not-a-date", "2026-02-30", "08/10/2026", "2026-8-1"} {
		if _, err := ParseLocalDate(bad, &today); err == nil {
			t.Errorf("ParseLocalDate(%q) expected error, got nil", bad)
		}
	}
}

func TestParseLocalMoment(t *testing.T) {
	loc := time.FixedZone("PDT", -7*3600)
	now := time.Date(2026, 8, 10, 0, 15, 42, 999999, loc)

	tests := []struct {
		input string
		want  string
	}{
		{"now", "2026-08-10T00:15:42-07:00"},
		{"right   now", "2026-08-10T00:15:42-07:00"},
		{"yesterday", "2026-08-09T00:15:42-07:00"},
		{"tomorrow", "2026-08-11T00:15:42-07:00"},
		{"30m ago", "2026-08-09T23:45:42-07:00"},
		{"2 hours ago", "2026-08-09T22:15:42-07:00"},
		{"45s ago", "2026-08-10T00:14:57-07:00"},
		{"2 days ago", "2026-08-08T00:15:42-07:00"},
		{"yesterday at 20:00", "2026-08-09T20:00:00-07:00"},
		{"yesterday 20:05:10", "2026-08-09T20:05:10-07:00"},
		{"today at 9:30", "2026-08-10T09:30:00-07:00"},
		{"14:30", "2026-08-10T14:30:00-07:00"},
		{"14:30:15", "2026-08-10T14:30:15-07:00"},
		{"2026-08-05T08:15:00", "2026-08-05T08:15:00-07:00"},
		{"2026-08-05 08:15", "2026-08-05T08:15:00-07:00"},
		{"2026-08-10T12:00:00Z", "2026-08-10T05:00:00-07:00"},
		{"2026-08-05", "2026-08-05T00:00:00-07:00"},
	}

	for _, tc := range tests {
		got, err := ParseLocalMoment(tc.input, &now)
		if err != nil {
			t.Errorf("ParseLocalMoment(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if FormatLocalRFC3339(got) != tc.want {
			t.Errorf("ParseLocalMoment(%q) = %s, want %s", tc.input, FormatLocalRFC3339(got), tc.want)
		}
	}

	for _, bad := range []string{"", "sometime later", "25:00", "yesterday 99:99"} {
		if _, err := ParseLocalMoment(bad, &now); err == nil {
			t.Errorf("ParseLocalMoment(%q) expected error, got nil", bad)
		}
	}
}

func TestFormatNumberAndCommas(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		in   *float64
		want string
	}{
		{nil, "-"},
		{f(0), "0"},
		{f(-0.01), "0"},
		{f(165), "165"},
		{f(3.6), "3.6"},
		{f(81.6466), "81.6"},
		{f(1234.5), "1,234.5"},
		{f(1234567.0), "1,234,567"},
		{f(-1234.5), "-1,234.5"},
	}
	for _, tc := range cases {
		if got := formatNumber(tc.in); got != tc.want {
			t.Errorf("formatNumber(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := formatIntCommas(1234567); got != "1,234,567" {
		t.Errorf("formatIntCommas = %q, want 1,234,567", got)
	}
}
