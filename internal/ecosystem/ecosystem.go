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
	// Warning reports a recoverable detection problem, such as a manager
	// declared in package.json that disagrees with the lockfile present.
	Warning string
}

// Locked is one package entry from a lockfile.
type Locked struct {
	Name    string
	Version string
	// BranchAlias is the numeric version Composer resolves a branch install
	// as, such as 10.x-dev for dev-develop. Empty when the lock declares none.
	BranchAlias  string
	Type         DependencyType
	PackageType  string
	Direct       bool
	Requires     map[string]string
	Conflicts    map[string]string
	Replaces     map[string]string
	Provides     map[string]string
	Peers        map[string]string
	PeerOptional map[string]bool
}

// DirectDependency is a package required by the root manifest.
type DirectDependency struct {
	Name       string
	Constraint string
	Type       DependencyType
	// Manifest is the declaring manifest relative to the project root. An
	// empty value means the project's own manifest.
	Manifest string
	// RegistryName is the package name to query when the manifest uses an
	// alias (npm:other-package@1.2.3). It defaults to Name.
	RegistryName string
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
	// Manager names the node package manager for npm-family projects.
	Manager string
	// EngineStrict makes an engines mismatch block instead of warn.
	EngineStrict bool
	// PeerBlocking makes a peer conflict block instead of warn.
	PeerBlocking bool
	// Warnings collects project-level problems found while parsing.
	Warnings []string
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
	Peers             map[string]string
	PeerOptional      map[string]bool
	Engines           map[string]string
	// Deprecated carries the registry deprecation message, if any.
	Deprecated string
	// Retracted marks a Go module version the module author retracted.
	Retracted bool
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
	Duration time.Duration
	// Cutoff withholds every release published after it (npm before=).
	Cutoff    time.Time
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
