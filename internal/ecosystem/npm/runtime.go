package npm

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// DetectNodeVersion returns the local Node.js version without its leading "v".
func DetectNodeVersion() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "node", "--version").Output()
	if err != nil {
		return "", false
	}
	version := strings.TrimSpace(string(out))
	version = strings.TrimPrefix(version, "v")
	if version == "" {
		return "", false
	}
	return version, true
}
