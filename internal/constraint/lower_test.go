package constraint

import "testing"

func TestComposerLowerBound(t *testing.T) {
	tests := []struct {
		raw       string
		want      string
		wantFound bool
	}{
		{"^8.0", "8.0.0", true},
		{">=8.1 <9", "8.1.0", true},
		{"7.4.*", "7.4.0", true},
		{"8.2.1", "8.2.1", true},
		{"^7.4 || ^8.0", "7.4.0", true},
		{"*", "", false},
		{"<9", "", false},
		{"dev-main", "", false},
		{"8.0 - 8.3", "8.0.0", true},
	}
	for _, tc := range tests {
		got, found := ComposerLowerBound(tc.raw)
		if found != tc.wantFound {
			t.Errorf("ComposerLowerBound(%q) found = %v, want %v", tc.raw, found, tc.wantFound)
			continue
		}
		if found && got.String() != tc.want {
			t.Errorf("ComposerLowerBound(%q) = %s, want %s", tc.raw, got, tc.want)
		}
	}
}
