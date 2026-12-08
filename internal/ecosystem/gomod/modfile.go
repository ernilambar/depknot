package gomod

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// Detect finds go.mod at dir. Recursion is left to go.work, which is not
// scanned yet.
func (g *Go) Detect(dir string) ([]ecosystem.Project, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	manifestPath := dir
	if info.IsDir() {
		manifestPath = filepath.Join(dir, "go.mod")
	}
	if filepath.Base(manifestPath) != "go.mod" {
		return nil, fmt.Errorf("%s is not go.mod", manifestPath)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return []ecosystem.Project{{
		Dir:          filepath.Dir(manifestPath),
		ManifestPath: manifestPath,
		LockfilePath: manifestPath,
		Manager:      "go",
	}}, nil
}

// Parse reads go.mod. go.sum only holds hashes, so it is not read.
func (g *Go) Parse(p ecosystem.Project) (ecosystem.Graph, error) {
	data, err := os.ReadFile(p.ManifestPath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	file, err := modfile.Parse(p.ManifestPath, data, nil)
	if err != nil {
		return ecosystem.Graph{}, fmt.Errorf("%s: %w", p.ManifestPath, err)
	}

	g.replaces = map[string]string{}
	g.excludes = map[string]struct{}{}
	g.directive = ""
	if file.Go != nil {
		g.directive = file.Go.Version
	}
	g.toolchainMode = g.proxySettings().toolchain
	g.toolchain, g.toolchainKnown = g.versionFn()
	for _, replace := range file.Replace {
		target := replace.New.Path
		if replace.New.Version != "" {
			target += " " + replace.New.Version
		}
		key := replace.Old.Path
		if replace.Old.Version != "" {
			key += "@" + replace.Old.Version
		}
		g.replaces[key] = target
	}
	for _, exclude := range file.Exclude {
		g.excludes[exclude.Mod.Path+"@"+exclude.Mod.Version] = struct{}{}
	}

	graph := ecosystem.Graph{Manager: "go"}
	for _, req := range file.Require {
		locked := ecosystem.Locked{
			Name:    req.Mod.Path,
			Version: req.Mod.Version,
			Type:    ecosystem.DependencyProd,
			Direct:  !req.Indirect,
		}
		graph.Packages = append(graph.Packages, locked)
		if !req.Indirect {
			graph.Direct = append(graph.Direct, ecosystem.DirectDependency{
				Name:       req.Mod.Path,
				Constraint: req.Mod.Version,
				Type:       ecosystem.DependencyProd,
			})
		}
	}
	sort.Slice(graph.Packages, func(i, j int) bool { return graph.Packages[i].Name < graph.Packages[j].Name })
	sort.Slice(graph.Direct, func(i, j int) bool { return graph.Direct[i].Name < graph.Direct[j].Name })

	platform := map[string]ecosystem.Platform{}
	if g.toolchainKnown {
		platform["go"] = ecosystem.Platform{Version: g.toolchain, Source: "go binary"}
	} else if g.directive != "" {
		platform["go"] = ecosystem.Platform{Version: g.directive, Source: "go.mod", Assumed: true}
	}
	graph.Platform = platform
	graph.PlatformKnown = g.toolchainKnown

	if file.Go == nil || semver.Compare("v"+file.Go.Version, "v1.17") < 0 {
		graph.Warnings = append(graph.Warnings, "go.mod predates graph pruning; indirect requirements may be incomplete.")
	}
	if goWorkFound(p.Dir) {
		graph.Warnings = append(graph.Warnings, "go.work found; workspace modules are scanned separately.")
	}
	return graph, nil
}

func goWorkFound(dir string) bool {
	dir = filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
