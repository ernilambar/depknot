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

// NodeProject is a discovered npm or pnpm project.
type NodeProject struct {
	Dir          string
	ManifestPath string
	LockfilePath string
	Manager      string
	Version      string
	Warning      string
}

// Node finds an npm or pnpm project at dir. It returns false when no supported
// lockfile is present.
func Node(dir string) (NodeProject, bool, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return NodeProject{}, false, fmt.Errorf("stat %s: %w", dir, err)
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
		return NodeProject{}, false, fmt.Errorf("stat %s: %w", manifestPath, err)
	}
	declaredName, declaredVersion, err := readPackageManager(manifestPath)
	if err != nil {
		return NodeProject{}, false, err
	}

	npmLock := filepath.Join(dir, "package-lock.json")
	pnpmLock := filepath.Join(dir, "pnpm-lock.yaml")
	hasNPM := fileExists(npmLock)
	hasPNPM := fileExists(pnpmLock)
	if !hasNPM && !hasPNPM {
		return NodeProject{}, false, nil
	}

	project := NodeProject{Dir: dir, ManifestPath: manifestPath, Version: declaredVersion}
	pick := func(manager string) NodeProject {
		project.Manager = manager
		if manager == "pnpm" {
			project.LockfilePath = pnpmLock
		} else {
			project.LockfilePath = npmLock
		}
		return project
	}
	switch declaredName {
	case "pnpm":
		if !hasPNPM {
			project.Warning = "packageManager declares pnpm but pnpm-lock.yaml is missing; scanning package-lock.json instead."
			return pick("npm"), true, nil
		}
		if hasNPM {
			project.Warning = "Both pnpm-lock.yaml and package-lock.json are present; using pnpm-lock.yaml from packageManager."
		}
		return pick("pnpm"), true, nil
	case "npm":
		if !hasNPM {
			project.Warning = "packageManager declares npm but package-lock.json is missing; scanning pnpm-lock.yaml instead."
			return pick("pnpm"), true, nil
		}
		if hasPNPM {
			project.Warning = "Both package-lock.json and pnpm-lock.yaml are present; using package-lock.json from packageManager."
		}
		return pick("npm"), true, nil
	case "yarn", "bun":
		project.Warning = fmt.Sprintf("packageManager declares %s, which is not supported; scanning the lockfile present.", declaredName)
	}
	if hasPNPM {
		if hasNPM {
			project.Warning = "Both package-lock.json and pnpm-lock.yaml are present; using pnpm-lock.yaml."
		}
		return pick("pnpm"), true, nil
	}
	return pick("npm"), true, nil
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
