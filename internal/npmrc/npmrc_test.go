package npmrc

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestLoadFiles(t *testing.T) {
	dir := t.TempDir()
	user := writeFile(t, dir, "user.npmrc", "registry=https://user.example.test/\nengine-strict=true\n")
	project := writeFile(t, dir, ".npmrc", `registry=https://project.example.test/
@scope:registry=https://scope.example.test/
//project.example.test/:_authToken=secret-token
//scope.example.test/path/:_auth=abc123
legacy-peer-deps=false
minimumReleaseAge=1440
minimumReleaseAgeExclude[]=@wordpress/prettier-config
minimumReleaseAgeExclude[]=wp-prettier
`)
	config := LoadFiles(user, project)

	if got, _, _ := config.Get("registry"); got != "https://project.example.test/" {
		t.Errorf("registry = %q, want project override", got)
	}
	if got := config.RegistryURL("left-pad"); got != "https://project.example.test/" {
		t.Errorf("RegistryURL = %q", got)
	}
	if got := config.RegistryURL("@scope/pkg"); got != "https://scope.example.test/" {
		t.Errorf("scoped RegistryURL = %q", got)
	}
	if got := config.AuthHeader("https://project.example.test/left-pad"); got != "Bearer secret-token" {
		t.Errorf("auth = %q", got)
	}
	if got := config.AuthHeader("https://scope.example.test/path/pkg"); got != "Basic abc123" {
		t.Errorf("scoped auth = %q", got)
	}
	if got := config.AuthHeader("https://other.example.test/pkg"); got != "" {
		t.Errorf("unrelated auth = %q", got)
	}
	if !config.Bool("engine-strict") {
		t.Error("engine-strict = false, want user fallback")
	}
	if config.Bool("legacy-peer-deps") {
		t.Error("legacy-peer-deps = true, want project false")
	}
	excludes := config.List("minimumReleaseAgeExclude")
	if len(excludes) != 2 || excludes[0] != "@wordpress/prettier-config" || excludes[1] != "wp-prettier" {
		t.Errorf("excludes = %+v", excludes)
	}
}

func TestAuthUsernamePassword(t *testing.T) {
	dir := t.TempDir()
	// base64("secret")
	path := writeFile(t, dir, ".npmrc", `//registry.example.test/:_authToken=
//registry.example.test/:username=alice
//registry.example.test/:_password=c2VjcmV0
`)
	config := LoadFiles(path)
	if got := config.AuthHeader("https://registry.example.test/pkg"); got != "Basic YWxpY2U6c2VjcmV0" {
		t.Errorf("auth = %q", got)
	}
}

func TestLongestAuthPrefixWins(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, ".npmrc", `//registry.example.test/:_authToken=root
//registry.example.test/private/:_authToken=private
`)
	config := LoadFiles(path)
	if got := config.AuthHeader("https://registry.example.test/private/pkg"); got != "Bearer private" {
		t.Errorf("private auth = %q", got)
	}
	if got := config.AuthHeader("https://registry.example.test/public/pkg"); got != "Bearer root" {
		t.Errorf("public auth = %q", got)
	}
}

func TestPackumentURL(t *testing.T) {
	if got := PackumentURL("https://registry.npmjs.org/", "@scope/pkg"); got != "https://registry.npmjs.org/@scope%2Fpkg" {
		t.Errorf("PackumentURL = %q", got)
	}
	if got := PackumentURL("https://r.example.test/api", "left-pad"); got != "https://r.example.test/api/left-pad" {
		t.Errorf("PackumentURL = %q", got)
	}
}

func TestQuotedValuesAndComments(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, ".npmrc", `registry="https://r.example.test/" # comment
; full comment
min-release-age=3    ; days
`)
	config := LoadFiles(path)
	if got, _, _ := config.Get("registry"); got != "https://r.example.test/" {
		t.Errorf("registry = %q", got)
	}
	if got, _, _ := config.Get("min-release-age"); got != "3" {
		t.Errorf("min-release-age = %q", got)
	}
}
