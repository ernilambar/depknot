// Package detect discovers manifests, lockfiles, package managers, and
// workspaces under a project directory.
package detect

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NodeProject is a discovered npm-family project.
type NodeProject struct {
	Dir          string
	ManifestPath string
	LockfilePath string
	Manager      string
	Version      string
	Warning      string
}

// Node finds an npm, pnpm, or Bun project at dir. It returns false when no
// supported lockfile is present.
func Node(dir string) (NodeProject, bool, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return NodeProject{}, false, err
	}
	if !info.IsDir() {
		if filepath.Base(dir) != "package.json" {
			return NodeProject{}, false, fmt.Errorf("%s is not package.json", dir)
		}
		dir = filepath.Dir(dir)
	}
	manifestPath := filepath.Join(dir, "package.json")
	if _, err := os.Stat(manifestPath); err != nil {
		if os.IsNotExist(err) {
			return NodeProject{}, false, nil
		}
		return NodeProject{}, false, err
	}
	declaredName, declaredVersion, err := readPackageManager(manifestPath)
	if err != nil {
		return NodeProject{}, false, err
	}

	npmLock := filepath.Join(dir, "package-lock.json")
	pnpmLock := filepath.Join(dir, "pnpm-lock.yaml")
	bunLock := filepath.Join(dir, "bun.lock")
	bunLockb := filepath.Join(dir, "bun.lockb")
	hasNPM := fileExists(npmLock)
	hasPNPM := fileExists(pnpmLock)
	hasBun := fileExists(bunLock)
	hasBunLegacy := fileExists(bunLockb)
	if !hasNPM && !hasPNPM && !hasBun && !hasBunLegacy {
		return NodeProject{}, false, nil
	}

	project := NodeProject{Dir: dir, ManifestPath: manifestPath, Version: declaredVersion}
	pick := func(manager string) NodeProject {
		project.Manager = manager
		switch manager {
		case "pnpm":
			project.LockfilePath = pnpmLock
		case "bun":
			if hasBun {
				project.LockfilePath = bunLock
			} else {
				project.LockfilePath = bunLockb
			}
		default:
			project.LockfilePath = npmLock
		}
		return project
	}
	warn := func(message string) {
		if project.Warning == "" {
			project.Warning = message
			return
		}
		project.Warning += " " + message
	}
	fallback := func(reason string) NodeProject {
		if reason != "" {
			warn(reason)
		}
		switch {
		case hasPNPM:
			if hasNPM || hasBun || hasBunLegacy {
				warn("Multiple lockfiles are present; using pnpm-lock.yaml.")
			}
			return pick("pnpm")
		case hasBun:
			if hasNPM || hasBunLegacy {
				warn("Multiple lockfiles are present; using bun.lock.")
			}
			return pick("bun")
		case hasNPM:
			if hasBunLegacy {
				warn("bun.lockb is a legacy binary lockfile; scanning package-lock.json instead. Migrate with `bun install --save-text-lockfile --frozen-lockfile --lockfile-only`.")
			}
			return pick("npm")
		case hasBunLegacy:
			warn("bun.lockb is a legacy binary lockfile; migrate with `bun install --save-text-lockfile --frozen-lockfile --lockfile-only`.")
			return pick("bun")
		default:
			return pick("npm")
		}
	}

	switch declaredName {
	case "pnpm":
		if !hasPNPM {
			return fallback("packageManager declares pnpm but pnpm-lock.yaml is missing; scanning another lockfile instead."), true, nil
		}
		if hasNPM || hasBun || hasBunLegacy {
			warn("Multiple lockfiles are present; using pnpm-lock.yaml from packageManager.")
		}
		return pick("pnpm"), true, nil
	case "npm":
		if !hasNPM {
			return fallback("packageManager declares npm but package-lock.json is missing; scanning another lockfile instead."), true, nil
		}
		if hasPNPM || hasBun || hasBunLegacy {
			warn("Multiple lockfiles are present; using package-lock.json from packageManager.")
		}
		return pick("npm"), true, nil
	case "bun":
		if hasBun {
			if hasNPM || hasPNPM || hasBunLegacy {
				warn("Multiple lockfiles are present; using bun.lock from packageManager.")
			}
			return pick("bun"), true, nil
		}
		if hasBunLegacy {
			warn("bun.lockb is a legacy binary lockfile; migrate with `bun install --save-text-lockfile --frozen-lockfile --lockfile-only`.")
			return pick("bun"), true, nil
		}
		return fallback("packageManager declares bun but bun.lock is missing; scanning another lockfile instead."), true, nil
	case "yarn":
		return fallback("packageManager declares yarn, which is not supported; scanning the lockfile present."), true, nil
	case "":
		return fallback(""), true, nil
	default:
		return fallback(fmt.Sprintf("packageManager declares %s, which is not supported; scanning the lockfile present.", declaredName)), true, nil
	}
}

func readPackageManager(path string) (string, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", path, err)
	}
	var manifest struct {
		PackageManager string `json:"packageManager"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", "", fmt.Errorf("parse %s: %w", path, err)
	}
	name, version, _ := strings.Cut(manifest.PackageManager, "@")
	return strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(version), nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
