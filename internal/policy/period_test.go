package policy

import (
	"testing"
	"time"
)

func TestParsePeriod(t *testing.T) {
	tests := []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{"7 days", 7 * 24 * time.Hour, false},
		{"24 hours", 24 * time.Hour, false},
		{"1 week", 7 * 24 * time.Hour, false},
		{"2 weeks", 14 * 24 * time.Hour, false},
		{"30 minutes", 30 * time.Minute, false},
		{"1 second", time.Second, false},
		{"3600", time.Hour, false},
		{"0", 0, false},
		{"0 seconds", 0, false},
		{"7d", 0, true},
		{"tomorrow", 0, true},
		{"next week", 0, true},
		{"-1 day", 0, true},
		{"1.5 hours", 0, true},
		{"", 0, true},
		{"1 fortnight", 0, true},
		{"99999999999999999999 seconds", 0, true},
	}
	for _, tc := range tests {
		got, err := ParsePeriod(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParsePeriod(%q) = %s, want error", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePeriod(%q): %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParsePeriod(%q) = %s, want %s", tc.raw, got, tc.want)
		}
	}
}
