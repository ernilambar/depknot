package npm

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/ernilambar/depknot/internal/ecosystem"
)

type lockFile struct {
	LockfileVersion int                    `json:"lockfileVersion"`
	Packages        map[string]lockPackage `json:"packages"`
}

type lockPackage struct {
	Name                 string            `json:"name"`
	Version              string            `json:"version"`
	Dev                  bool              `json:"dev"`
	Link                 bool              `json:"link"`
	Dependencies         map[string]string `json:"dependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	PeerDependenciesMeta map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta"`
}

func parseLockfile(path string) ([]ecosystem.Locked, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var lock lockFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if lock.LockfileVersion == 1 {
		return nil, fmt.Errorf("%s: lockfileVersion 1 is not supported; regenerate it with npm 7 or later", path)
	}
	if lock.LockfileVersion < 2 {
		return nil, fmt.Errorf("%s: unsupported lockfileVersion %d", path, lock.LockfileVersion)
	}
	type entry struct {
		pkg   ecosystem.Locked
		depth int
		key   string
	}
	byName := make(map[string]entry)
	for key, pkg := range lock.Packages {
		if pkg.Link || !strings.Contains(key, "node_modules/") {
			continue
		}
		name := packageNameFromKey(key)
		if name == "" || pkg.Version == "" {
			continue
		}
		locked := ecosystem.Locked{
			Name:         name,
			Version:      pkg.Version,
			Type:         ecosystem.DependencyProd,
			Requires:     pkg.Dependencies,
			Peers:        pkg.PeerDependencies,
			PeerOptional: peerOptional(pkg.PeerDependenciesMeta),
		}
		if pkg.Dev {
			locked.Type = ecosystem.DependencyDev
		}
		depth := strings.Count(key, "node_modules/")
		current, ok := byName[name]
		if !ok || depth < current.depth || (depth == current.depth && key < current.key) {
			byName[name] = entry{pkg: locked, depth: depth, key: key}
		}
	}
	packages := make([]ecosystem.Locked, 0, len(byName))
	for _, item := range byName {
		packages = append(packages, item.pkg)
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	return packages, nil
}

func packageNameFromKey(key string) string {
	index := strings.LastIndex(key, "node_modules/")
	if index < 0 {
		return ""
	}
	return key[index+len("node_modules/"):]
}

func peerOptional(meta map[string]struct {
	Optional bool `json:"optional"`
}) map[string]bool {
	if len(meta) == 0 {
		return nil
	}
	optional := make(map[string]bool, len(meta))
	for name, value := range meta {
		if value.Optional {
			optional[name] = true
		}
	}
	return optional
}
