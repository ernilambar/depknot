package gomod

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// detectGoVersion returns the local toolchain version without its "go" prefix,
// such as 1.22.5. A missing or development binary leaves ok false so callers
// do not mistake "not inspected" for "not installed".
func detectGoVersion() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "go", "env", "GOVERSION").Output()
	if err != nil {
		return "", false
	}
	version := strings.TrimPrefix(strings.TrimSpace(string(out)), "go")
	if version == "" || !semver.IsValid("v"+version) {
		return "", false
	}
	return version, true
}
