package advisor

import (
	"reflect"
	"testing"
)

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
