package pnpm

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"gopkg.in/yaml.v3"
)

type lockDocument struct {
	LockfileVersion any                     `yaml:"lockfileVersion"`
	Importers       map[string]importer     `yaml:"importers"`
	Packages        map[string]lockPackage  `yaml:"packages"`
	Snapshots       map[string]lockSnapshot `yaml:"snapshots"`
}

type importer struct {
	Dependencies         map[string]importerDependency `yaml:"dependencies"`
	DevDependencies      map[string]importerDependency `yaml:"devDependencies"`
	OptionalDependencies map[string]importerDependency `yaml:"optionalDependencies"`
}

type importerDependency struct {
	Specifier string `yaml:"specifier"`
	Version   string `yaml:"version"`
}

type lockPackage struct {
	Dev                  bool              `yaml:"dev"`
	Optional             bool              `yaml:"optional"`
	Engines              map[string]string `yaml:"engines"`
	Dependencies         map[string]string `yaml:"dependencies"`
	OptionalDependencies map[string]string `yaml:"optionalDependencies"`
	PeerDependencies     map[string]string `yaml:"peerDependencies"`
	PeerDependenciesMeta map[string]struct {
		Optional bool `yaml:"optional"`
	} `yaml:"peerDependenciesMeta"`
}

type lockSnapshot struct {
	Dependencies         map[string]string `yaml:"dependencies"`
	OptionalDependencies map[string]string `yaml:"optionalDependencies"`
}

type lockData struct {
	Version   string
	Importers map[string]importer
	Packages  []ecosystem.Locked
	// ImporterVersions maps an importer-relative dependency name to the
	// registry package and base version pnpm resolved.
	ImporterVersions map[string]map[string]resolvedDependency
}

type resolvedDependency struct {
	RegistryName string
	Version      string
}

func parseLockfile(path string) (lockData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return lockData{}, fmt.Errorf("read %s: %w", path, err)
	}
	documents, err := decodeDocuments(data)
	if err != nil {
		return lockData{}, fmt.Errorf("parse %s: %w", path, err)
	}
	// A lockfile may contain several YAML documents; the project lock is the
	// last non-empty document with importers.
	var document *lockDocument
	for i := range documents {
		if len(documents[i].Importers) > 0 {
			document = &documents[i]
		}
	}
	if document == nil {
		return lockData{}, fmt.Errorf("%s: no importers found", path)
	}
	version := fmt.Sprint(document.LockfileVersion)
	major, _, _ := strings.Cut(version, ".")
	if majorNumber, convErr := strconv.Atoi(major); convErr != nil || majorNumber < 6 {
		return lockData{}, fmt.Errorf("%s: unsupported lockfileVersion %s", path, version)
	}

	result := lockData{
		Version:          version,
		Importers:        document.Importers,
		ImporterVersions: map[string]map[string]resolvedDependency{},
	}
	seen := map[string]int{}
	for key, entry := range document.Packages {
		name, version, ok := splitPackageKey(key)
		if !ok {
			continue
		}
		snapshot := document.Snapshots[key]
		requires := mergeRequires(entry.Dependencies, snapshot.Dependencies)
		locked := ecosystem.Locked{
			Name:         name,
			Version:      version,
			Type:         ecosystem.DependencyProd,
			Requires:     requires,
			Peers:        entry.PeerDependencies,
			PeerOptional: peerOptional(entry.PeerDependenciesMeta),
		}
		if entry.Dev {
			locked.Type = ecosystem.DependencyDev
		}
		keyVersion := name + "@" + version
		if index, ok := seen[keyVersion]; ok {
			if len(result.Packages[index].Requires) == 0 {
				result.Packages[index].Requires = requires
			}
			continue
		}
		seen[keyVersion] = len(result.Packages)
		result.Packages = append(result.Packages, locked)
	}
	sort.Slice(result.Packages, func(i, j int) bool {
		if result.Packages[i].Name != result.Packages[j].Name {
			return result.Packages[i].Name < result.Packages[j].Name
		}
		return result.Packages[i].Version < result.Packages[j].Version
	})

	for importerPath, imp := range document.Importers {
		resolved := map[string]resolvedDependency{}
		for _, group := range []map[string]importerDependency{imp.Dependencies, imp.DevDependencies, imp.OptionalDependencies} {
			for name, dep := range group {
				registryName, version, ok := resolvedImporterDependency(dep)
				if !ok {
					continue
				}
				resolved[name] = resolvedDependency{RegistryName: registryName, Version: version}
			}
		}
		result.ImporterVersions[importerPath] = resolved
	}
	return result, nil
}

func decodeDocuments(data []byte) ([]lockDocument, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var documents []lockDocument
	for {
		var document lockDocument
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		documents = append(documents, document)
	}
	return documents, nil
}

func mergeRequires(groups ...map[string]string) map[string]string {
	var merged map[string]string
	for _, group := range groups {
		for name, constraint := range group {
			if merged == nil {
				merged = map[string]string{}
			}
			merged[name] = constraint
		}
	}
	return merged
}

// splitPackageKey parses both v9 keys (name@version) and v6 keys
// (/name/version or /@scope/name/version).
func splitPackageKey(key string) (string, string, bool) {
	if strings.HasPrefix(key, "/") {
		trimmed := strings.TrimPrefix(key, "/")
		index := strings.LastIndex(trimmed, "/")
		if index < 0 {
			return "", "", false
		}
		name := trimmed[:index]
		version := trimPeerSuffix(trimmed[index+1:])
		if name == "" || version == "" {
			return "", "", false
		}
		return name, version, true
	}
	index := strings.LastIndex(key, "@")
	if index <= 0 {
		return "", "", false
	}
	name := key[:index]
	version := trimPeerSuffix(key[index+1:])
	if name == "" || version == "" {
		return "", "", false
	}
	return name, version, true
}

// resolvedImporterDependency extracts the registry package and installed
// version from an importer entry. Aliases look like "wp-prettier@3.9.6" and
// peer suffixes look like "5.0.0(wp-prettier@3.9.6)".
func resolvedImporterDependency(dep importerDependency) (string, string, bool) {
	version := strings.TrimSpace(dep.Version)
	if version == "" || strings.HasPrefix(version, "link:") || strings.HasPrefix(version, "file:") {
		return "", "", false
	}
	base := trimPeerSuffix(version)
	registryName := ""
	if index := strings.LastIndex(base, "@"); index > 0 {
		registryName = base[:index]
		base = base[index+1:]
	}
	if registryName == "" {
		if rest, found := strings.CutPrefix(dep.Specifier, "npm:"); found {
			if index := strings.LastIndex(rest, "@"); index > 0 {
				registryName = rest[:index]
			} else {
				registryName = rest
			}
		}
	}
	if base == "" {
		return "", "", false
	}
	return registryName, base, true
}

func trimPeerSuffix(version string) string {
	if index := strings.IndexByte(version, '('); index >= 0 {
		return version[:index]
	}
	return version
}

func peerOptional(meta map[string]struct {
	Optional bool `yaml:"optional"`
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
