// Package ecosystem defines the contract every supported package manager
// implements.
package ecosystem

import (
	"context"
	"time"
)

// DependencyType distinguishes runtime dependencies from development ones.
type DependencyType string

// Dependency types.
const (
	DependencyProd DependencyType = "prod"
	DependencyDev  DependencyType = "dev"
)

// Project is one manifest and its lockfile.
type Project struct {
	Dir           string
	ManifestPath  string
	LockfilePath  string
	Manager       string
	WorkspaceRoot string
}

// Locked is one package entry from a lockfile.
type Locked struct {
	Name      string
	Version   string
	Type      DependencyType
	Direct    bool
	Requires  map[string]string
	Conflicts map[string]string
	Replaces  map[string]string
	Provides  map[string]string
}

// Graph is the locked dependency graph for a project.
type Graph struct {
	Packages []Locked
}

// Release is one version of a package published to a registry.
type Release struct {
	Version     string
	PublishedAt time.Time
	Requires    map[string]string
	Conflicts   map[string]string
}

// ReleaseAgePolicy is a normalized release-age gate.
type ReleaseAgePolicy struct {
	Duration time.Duration
	Enforced bool
	Source   string
	Excludes []string
}

// Ecosystem reads projects, lockfiles, releases, and policies for one package
// manager family.
type Ecosystem interface {
	Name() string
	Detect(dir string) ([]Project, error)
	Parse(p Project) (Graph, error)
	Versions(ctx context.Context, pkg string) ([]Release, error)
	Policy(p Project) (ReleaseAgePolicy, error)
}
