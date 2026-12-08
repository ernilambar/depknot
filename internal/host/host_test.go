package host

import (
	"errors"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	version := func() (string, error) { return "15.0", nil }
	tests := []struct {
		name       string
		goos       string
		goarch     string
		version    func() (string, error)
		wantErr    bool
		wantSubstr string
	}{
		{name: "supported", goos: "darwin", goarch: "arm64", version: version},
		{name: "macOS 27", goos: "darwin", goarch: "arm64", version: func() (string, error) { return "27.2.1", nil }},
		{name: "old macOS", goos: "darwin", goarch: "arm64", version: func() (string, error) { return "14.7.2", nil }, wantErr: true, wantSubstr: "macOS 15 or later"},
		{name: "linux", goos: "linux", goarch: "amd64", version: version, wantErr: true, wantSubstr: "unsupported platform linux/amd64"},
		{name: "windows", goos: "windows", goarch: "arm64", version: version, wantErr: true, wantSubstr: "unsupported platform windows/arm64"},
		{name: "intel mac", goos: "darwin", goarch: "amd64", version: version, wantErr: true, wantSubstr: "unsupported platform darwin/amd64"},
		{name: "version failure", goos: "darwin", goarch: "arm64", version: func() (string, error) { return "", errors.New("boom") }, wantErr: true, wantSubstr: "determine macOS version"},
		{name: "invalid version", goos: "darwin", goarch: "arm64", version: func() (string, error) { return "unknown", nil }, wantErr: true, wantSubstr: "parse macOS version"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := check(tc.goos, tc.goarch, tc.version)
			if tc.wantErr {
				if err == nil {
					t.Fatal("check succeeded, want error")
				}
				if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Errorf("error = %q, want substring %q", err, tc.wantSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("check: %v", err)
			}
		})
	}
}
