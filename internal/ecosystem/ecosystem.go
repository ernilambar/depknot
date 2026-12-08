// Package ecosystem defines the contract every supported package manager
// implements.
package ecosystem

import (
	"context"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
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
	Name        string
	Version     string
	Type        DependencyType
	PackageType string
	Direct      bool
	Requires    map[string]string
	Conflicts   map[string]string
	Replaces    map[string]string
	Provides    map[string]string
}

// DirectDependency is a package required by the root manifest.
type DirectDependency struct {
	Name       string
	Constraint string
	Type       DependencyType
}

// Platform is a resolved PHP or extension version.
type Platform struct {
	Version string
	Source  string
	// Assumed marks a version derived from a root requirement rather than
	// observed configuration or a local runtime.
	Assumed bool
}

// Graph is the locked dependency graph for a project.
type Graph struct {
	Packages         []Locked
	Direct           []DirectDependency
	MinimumStability constraint.Stability
	PreferStable     bool
	Platform         map[string]Platform
	// PlatformKnown reports whether the local runtime was inspected, so a
	// missing extension really is missing rather than unknown.
	PlatformKnown bool
}

// PublishTimeSource identifies where a release's publication time came from.
type PublishTimeSource string

// Publish time sources.
const (
	PublishTimePublished PublishTimeSource = "published-time"
	PublishTimeAuthor    PublishTimeSource = "time"
	PublishTimeNone      PublishTimeSource = ""
)

// Release is one version of a package published to a registry.
type Release struct {
	Version           string
	PublishedAt       time.Time
	PublishedAtSource PublishTimeSource
	Requires          map[string]string
	Conflicts         map[string]string
	Replaces          map[string]string
	Provides          map[string]string
	Type              string
	Abandoned         bool
	Replacement       string
}

// IgnoreRule exempts a package name pattern and optional constraint.
type IgnoreRule struct {
	Pattern    string
	Constraint string
	Reason     string
}

// PolicyNote is a project-level observation about a release-age policy.
type PolicyNote struct {
	Code    string
	Message string
}

// ReleaseAgePolicy is a normalized release-age gate.
type ReleaseAgePolicy struct {
	Duration  time.Duration
	Block     bool
	Enforced  bool
	Source    string
	Excludes  []string
	Ignore    []IgnoreRule
	Notes     []PolicyNote
	Abandoned bool
	// Err makes every package in the project unknown: the policy could not be
	// parsed, so installability cannot be determined.
	Err string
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
