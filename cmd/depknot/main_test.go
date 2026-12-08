package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/render"
)

func TestParseStatusesAcceptsRepeatedAndCommaSeparated(t *testing.T) {
	got, err := parseStatuses([]string{"blocked,cooldown", "unknown"})
	if err != nil {
		t.Fatalf("parseStatuses: %v", err)
	}
	want := []render.Status{render.StatusBlocked, render.StatusCooldown, render.StatusUnknown}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
}

func TestParseStatusesRejectsUnknown(t *testing.T) {
	if _, err := parseStatuses([]string{"blocked,ready"}); err == nil {
		t.Fatal("parseStatuses accepted an unknown status")
	}
}

func TestParseBumpsRejectsNone(t *testing.T) {
	if _, err := parseBumps([]string{"none"}); err == nil {
		t.Fatal("parseBumps accepted none")
	}
	got, err := parseBumps([]string{"major,patch"})
	if err != nil {
		t.Fatalf("parseBumps: %v", err)
	}
	if !reflect.DeepEqual(got, []render.Bump{render.BumpMajor, render.BumpPatch}) {
		t.Fatalf("bumps = %v", got)
	}
}

func TestParseAdvisoryAge(t *testing.T) {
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
		got, err := parseAdvisoryAge(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseAdvisoryAge(%q) = %v, want error", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseAdvisoryAge(%q): %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseAdvisoryAge(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestMatchesFailOnUsesDisplayedPackages(t *testing.T) {
	blocked := render.NewPackage()
	blocked.Status = render.StatusBlocked
	available := render.NewPackage()
	available.Status = render.StatusAvailable

	failOn := []render.Status{render.StatusBlocked}
	if !matchesFailOn([]render.Package{available, blocked}, failOn) {
		t.Fatal("matchesFailOn missed a blocked package")
	}
	if matchesFailOn([]render.Package{available}, failOn) {
		t.Fatal("matchesFailOn matched a filtered-out verdict")
	}
	if matchesFailOn([]render.Package{available}, nil) {
		t.Fatal("matchesFailOn matched with no --fail-on values")
	}
}
