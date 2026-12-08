package advisor

import (
	"reflect"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/render"
)

func filterFixture() render.Document {
	doc := render.NewDocument(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		name   string
		status render.Status
		bump   render.Bump
	}{
		{"a/blocked-major", render.StatusBlocked, render.BumpMajor},
		{"b/available-patch", render.StatusAvailable, render.BumpPatch},
		{"c/cooldown-major", render.StatusCooldown, render.BumpMajor},
	} {
		pkg := render.NewPackage()
		pkg.Name = tc.name
		pkg.Status = tc.status
		pkg.Bump = tc.bump
		doc.Packages = append(doc.Packages, pkg)
	}
	return doc
}

func packageNames(packages []render.Package) []string {
	names := make([]string, len(packages))
	for i, pkg := range packages {
		names[i] = pkg.Name
	}
	return names
}

func TestFilterPackagesByStatus(t *testing.T) {
	doc := filterFixture()
	filterPackages(&doc, Options{Statuses: []render.Status{render.StatusBlocked, render.StatusCooldown}})
	want := []string{"a/blocked-major", "c/cooldown-major"}
	if got := packageNames(doc.Packages); !reflect.DeepEqual(got, want) {
		t.Fatalf("packages = %v, want %v", got, want)
	}
}

func TestFilterPackagesCombinesStatusAndBump(t *testing.T) {
	doc := filterFixture()
	filterPackages(&doc, Options{
		Statuses: []render.Status{render.StatusBlocked, render.StatusAvailable},
		Bumps:    []render.Bump{render.BumpMajor},
	})
	want := []string{"a/blocked-major"}
	if got := packageNames(doc.Packages); !reflect.DeepEqual(got, want) {
		t.Fatalf("packages = %v, want %v", got, want)
	}
}

func TestFilterPackagesKeepsAllWithoutFilters(t *testing.T) {
	doc := filterFixture()
	filterPackages(&doc, Options{})
	if len(doc.Packages) != 3 {
		t.Fatalf("packages = %v, want all three", packageNames(doc.Packages))
	}
}

func TestSortedLockfilesIsDeterministic(t *testing.T) {
	got := sortedLockfiles(map[string]struct{}{
		"pnpm-lock.yaml":    {},
		"composer.lock":     {},
		"package-lock.json": {},
	})
	want := []string{"composer.lock", "package-lock.json", "pnpm-lock.yaml"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lockfiles = %v, want %v", got, want)
	}
}
