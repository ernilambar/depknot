package composer

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"time"
)

// runtimeInfo is the PHP version and extension versions installed locally.
type runtimeInfo struct {
	php        string
	extensions map[string]string
	ok         bool
}

const runtimeProbe = `echo PHP_VERSION, "\n"; foreach (get_loaded_extensions() as $e) { $v = phpversion($e); echo $e, "=", ($v === false ? "0" : $v), "\n"; }`

// detectRuntime asks the local php binary for its version and loaded
// extensions. A missing or failing binary leaves ok false so callers do not
// mistake "not inspected" for "not installed".
func detectRuntime() runtimeInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "php", "-r", runtimeProbe)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return runtimeInfo{}
	}
	info := runtimeInfo{extensions: map[string]string{}, ok: true}
	for i, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i == 0 {
			info.php = line
			continue
		}
		name, version, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		info.extensions[strings.ToLower(name)] = version
	}
	if info.php == "" {
		return runtimeInfo{}
	}
	return info
}

// detectComposerVersion reports the local Composer major and minor version.
func detectComposerVersion() (int, int, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "composer", "--version", "--no-interaction")
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, false
	}
	return parseComposerVersion(string(out))
}

func parseComposerVersion(output string) (int, int, bool) {
	for _, field := range strings.Fields(output) {
		field = strings.TrimPrefix(field, "v")
		major, rest, ok := cutDigits(field)
		if !ok {
			continue
		}
		minor, _, ok := cutDigits(strings.TrimPrefix(rest, "."))
		if !ok {
			continue
		}
		return major, minor, true
	}
	return 0, 0, false
}

func cutDigits(s string) (int, string, bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, s, false
	}
	var n int
	for _, b := range []byte(s[:i]) {
		n = n*10 + int(b-'0')
	}
	return n, s[i:], true
}
