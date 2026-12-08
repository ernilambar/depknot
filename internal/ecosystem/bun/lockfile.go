package bun

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
)

type lockFile struct {
	LockfileVersion int                          `json:"lockfileVersion"`
	ConfigVersion   int                          `json:"configVersion"`
	Workspaces      map[string]lockWorkspace     `json:"workspaces"`
	Packages        map[string][]json.RawMessage `json:"packages"`
}

type lockWorkspace struct {
	Name                 string            `json:"name"`
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

type lockPackageInfo struct {
	Dependencies     map[string]string `json:"dependencies"`
	PeerDependencies map[string]string `json:"peerDependencies"`
	OptionalPeers    []string          `json:"optionalPeers"`
}

type lockData struct {
	Packages []ecosystem.Locked
	Direct   []ecosystem.DirectDependency
	Warnings []string
}

func parseLockfile(file string) (lockData, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return lockData{}, fmt.Errorf("read %s: %w", file, err)
	}
	var lock lockFile
	if err := json.Unmarshal(sanitizeJSONC(data), &lock); err != nil {
		return lockData{}, fmt.Errorf("parse %s: %w", file, err)
	}
	if lock.LockfileVersion < 0 || lock.LockfileVersion > 3 {
		return lockData{}, fmt.Errorf("%s: unsupported lockfileVersion %d", file, lock.LockfileVersion)
	}

	type entry struct {
		pkg   ecosystem.Locked
		depth int
		key   string
	}
	byName := make(map[string]entry, len(lock.Packages))
	for key, tuple := range lock.Packages {
		if len(tuple) == 0 {
			continue
		}
		var resolution string
		if err := json.Unmarshal(tuple[0], &resolution); err != nil {
			continue
		}
		name, version, ok := splitResolution(resolution)
		if !ok {
			continue
		}
		info := readPackageInfo(tuple[1:])
		locked := ecosystem.Locked{
			Name:         name,
			Version:      version,
			Type:         ecosystem.DependencyProd,
			Requires:     info.Dependencies,
			Peers:        info.PeerDependencies,
			PeerOptional: peerOptional(info.OptionalPeers),
		}
		depth := packageDepth(key, name)
		current, found := byName[name]
		if !found || depth < current.depth || (depth == current.depth && key < current.key) {
			byName[name] = entry{pkg: locked, depth: depth, key: key}
		}
	}

	result := lockData{Packages: make([]ecosystem.Locked, 0, len(byName))}
	for _, item := range byName {
		result.Packages = append(result.Packages, item.pkg)
	}
	sort.Slice(result.Packages, func(i, j int) bool {
		if result.Packages[i].Name != result.Packages[j].Name {
			return result.Packages[i].Name < result.Packages[j].Name
		}
		return result.Packages[i].Version < result.Packages[j].Version
	})

	workspaces := make([]string, 0, len(lock.Workspaces))
	for workspace := range lock.Workspaces {
		workspaces = append(workspaces, workspace)
	}
	sort.Strings(workspaces)
	direct := make(map[string]ecosystem.DirectDependency)
	for _, workspace := range workspaces {
		manifest := lock.Workspaces[workspace]
		groups := []struct {
			deps map[string]string
			kind ecosystem.DependencyType
		}{
			{manifest.Dependencies, ecosystem.DependencyProd},
			{manifest.DevDependencies, ecosystem.DependencyDev},
			{manifest.OptionalDependencies, ecosystem.DependencyProd},
		}
		for _, group := range groups {
			for name, raw := range group.deps {
				registryName, effective, ok := npm.DirectConstraint(name, raw)
				if !ok {
					result.Warnings = append(result.Warnings, fmt.Sprintf("Skipped %s: %q is not a registry dependency.", name, raw))
					continue
				}
				lookup := registryName
				if lookup == "" {
					lookup = name
				}
				if _, found := byName[lookup]; !found {
					result.Warnings = append(result.Warnings, fmt.Sprintf("%s is declared but missing from bun.lock.", name))
					continue
				}
				key := name + "\x00" + workspace
				if existing, found := direct[key]; found && existing.Type == ecosystem.DependencyProd {
					continue
				}
				direct[key] = ecosystem.DirectDependency{
					Name:         name,
					Constraint:   effective,
					Type:         group.kind,
					Manifest:     manifestDisplay(workspace),
					RegistryName: registryName,
				}
			}
		}
	}
	for _, dep := range direct {
		result.Direct = append(result.Direct, dep)
	}
	sort.Slice(result.Direct, func(i, j int) bool {
		if result.Direct[i].Manifest != result.Direct[j].Manifest {
			return result.Direct[i].Manifest < result.Direct[j].Manifest
		}
		return result.Direct[i].Name < result.Direct[j].Name
	})
	return result, nil
}

// splitResolution extracts the registry package name and version from a Bun
// lock resolution. Workspace, file, link, git, and tarball resolutions are not
// registry packages.
func splitResolution(raw string) (name, version string, ok bool) {
	if raw == "" {
		return "", "", false
	}
	index := strings.LastIndex(raw, "@")
	if index <= 0 || index == len(raw)-1 {
		return "", "", false
	}
	name = raw[:index]
	version = raw[index+1:]
	if strings.ContainsRune(version, ':') {
		return "", "", false
	}
	return name, version, true
}

// packageDepth ranks duplicate package entries. Top-level entries win over
// nested conflict copies.
func packageDepth(key, resolutionName string) int {
	if key == resolutionName {
		return 0
	}
	return strings.Count(key, "/") + 1
}

func readPackageInfo(items []json.RawMessage) lockPackageInfo {
	for _, item := range items {
		trimmed := strings.TrimSpace(string(item))
		if trimmed == "" || trimmed[0] != '{' {
			continue
		}
		var info lockPackageInfo
		if err := json.Unmarshal(item, &info); err == nil {
			return info
		}
	}
	return lockPackageInfo{}
}

func peerOptional(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	optional := make(map[string]bool, len(names))
	for _, name := range names {
		optional[name] = true
	}
	return optional
}

func manifestDisplay(workspace string) string {
	if workspace == "" || workspace == "." {
		return ""
	}
	return path.Join(workspace, "package.json")
}
