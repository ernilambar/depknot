package main

import (
	"testing"
	"time"
)

func TestParseWarnAge(t *testing.T) {
	tests := []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{raw: "7d", want: 7 * 24 * time.Hour},
		{raw: "2w", want: 14 * 24 * time.Hour},
		{raw: "168h", want: 7 * 24 * time.Hour},
		{raw: "30m", want: 30 * time.Minute},
		{raw: "0d", wantErr: true},
		{raw: "-1d", wantErr: true},
		{raw: "0s", wantErr: true},
		{raw: "", wantErr: true},
		{raw: "week", wantErr: true},
	}
	for _, tc := range tests {
		got, err := parseWarnAge(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseWarnAge(%q) = %v, want error", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseWarnAge(%q): %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseWarnAge(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestShortFlags(t *testing.T) {
	cmd := newRootCommand()
	for short, long := range map[string]string{"V": "version", "h": "help", "v": "verbose"} {
		flag := cmd.Flags().ShorthandLookup(short)
		if flag == nil || flag.Name != long {
			t.Errorf("-%s = %v, want --%s", short, flag, long)
		}
	}
}
