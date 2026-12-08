// Package host enforces the supported runtime platform.
package host

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// MinMacOSMajor is the oldest supported macOS major version.
const MinMacOSMajor = 15

// Check returns an error unless the process runs on Apple Silicon macOS 15 or
// later.
func Check() error {
	return check(runtime.GOOS, runtime.GOARCH, macOSVersion)
}

func check(goos, goarch string, version func() (string, error)) error {
	if goos != "darwin" || goarch != "arm64" {
		return fmt.Errorf("unsupported platform %s/%s: only Apple Silicon (arm64) macOS %d or later is supported", goos, goarch, MinMacOSMajor)
	}
	raw, err := version()
	if err != nil {
		return fmt.Errorf("determine macOS version: %w", err)
	}
	majorText, _, _ := strings.Cut(strings.TrimSpace(raw), ".")
	major, err := strconv.Atoi(majorText)
	if err != nil {
		return fmt.Errorf("parse macOS version %q: %w", raw, err)
	}
	if major < MinMacOSMajor {
		return fmt.Errorf("macOS %s is not supported: macOS %d or later is required", strings.TrimSpace(raw), MinMacOSMajor)
	}
	return nil
}

func macOSVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
