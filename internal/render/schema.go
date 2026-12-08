// Package render writes scan results as JSON and tables.
//
// The JSON types in this file are schema v1. It is not frozen before v1.0, but
// change keys, field order, and reason codes deliberately.
package render

import "time"

// SchemaVersion is the public JSON schema version.
const SchemaVersion = "1"

// Status is the verdict for a package.
type Status string

// Status values.
const (
	StatusAvailable             Status = "available"
	StatusCooldown              Status = "cooldown"
	StatusNeedsConstraintChange Status = "needs_constraint_change"
	StatusBlocked               Status = "blocked"
	StatusUnknown               Status = "unknown"
)

// Bump classifies the change from installed to latest.
type Bump string

// Bump values.
const (
	BumpMajor Bump = "major"
	BumpMinor Bump = "minor"
	BumpPatch Bump = "patch"
	BumpNone  Bump = "none"
)

// DependencyType distinguishes runtime dependencies from development ones.
type DependencyType string

// Dependency types.
const (
	DependencyProd DependencyType = "prod"
	DependencyDev  DependencyType = "dev"
)

// Ecosystem identifies the package ecosystem.
type Ecosystem string

// Ecosystem values.
const (
	EcosystemComposer Ecosystem = "composer"
	EcosystemNPM      Ecosystem = "npm"
	EcosystemGo       Ecosystem = "go"
)

// ReasonCode is a fixed identifier for the logic behind a verdict.
type ReasonCode string

// Reason codes.
const (
	ReasonFitsConstraint             ReasonCode = "fits_constraint"
	ReasonOutsideConstraint          ReasonCode = "outside_constraint"
	ReasonDirectConflict             ReasonCode = "direct_conflict"
	ReasonSharedDependencyConflict   ReasonCode = "shared_dependency_conflict"
	ReasonRuntimePHP                 ReasonCode = "runtime_php"
	ReasonRuntimeNode                ReasonCode = "runtime_node"
	ReasonRuntimeGo                  ReasonCode = "runtime_go"
	ReasonReleaseAgePolicy           ReasonCode = "release_age_policy"
	ReasonReleaseAgePolicyTransitive ReasonCode = "release_age_policy_transitive"
	ReasonAbandoned                  ReasonCode = "abandoned"
	ReasonPeerConflict               ReasonCode = "peer_conflict"
	ReasonRegistryAuthFailed         ReasonCode = "registry_auth_failed"
	ReasonRegistryUnreachable        ReasonCode = "registry_unreachable"
	ReasonUnparsableConstraint       ReasonCode = "unparsable_constraint"
)

// BlockerType identifies what prevents an update.
type BlockerType string

// Blocker types.
const (
	BlockerDirect           BlockerType = "direct"
	BlockerSharedDependency BlockerType = "shared_dependency"
	BlockerRuntime          BlockerType = "runtime"
	BlockerPeer             BlockerType = "peer"
)

// NextActionType identifies the action a user should take.
type NextActionType string

// Next action types.
const (
	NextActionNone    NextActionType = "none"
	NextActionCommand NextActionType = "command"
	NextActionWait    NextActionType = "wait"
)

// Document is the root of the JSON output.
type Document struct {
	SchemaVersion string       `json:"schema_version"`
	GeneratedAt   time.Time    `json:"generated_at"`
	Summary       Summary      `json:"summary"`
	Policies      []Policy     `json:"policies"`
	Packages      []Package    `json:"packages"`
	Notes         []Note       `json:"notes"`
	Errors        []ErrorEntry `json:"errors"`

	// Lockfiles names the lockfiles that contributed to the scan. It is
	// excluded from JSON: the header is terminal-only.
	Lockfiles []string `json:"-"`
	// Elapsed is the scan duration. Excluded from JSON for the same reason.
	Elapsed time.Duration `json:"-"`
}

// Summary counts verdicts and collects suggested commands.
type Summary struct {
	Available             int      `json:"available"`
	Cooldown              int      `json:"cooldown"`
	NeedsConstraintChange int      `json:"needs_constraint_change"`
	Blocked               int      `json:"blocked"`
	Unknown               int      `json:"unknown"`
	SuggestedCommands     []string `json:"suggested_commands"`
}

// Policy describes an enforced release-age policy.
type Policy struct {
	Ecosystem     string   `json:"ecosystem"`
	Manager       string   `json:"manager"`
	MinReleaseAge string   `json:"min_release_age"`
	Source        string   `json:"source"`
	Excludes      []string `json:"excludes"`
}

// Package is the verdict and evidence for one direct dependency.
type Package struct {
	Name           string         `json:"name"`
	Ecosystem      Ecosystem      `json:"ecosystem"`
	Manifest       string         `json:"manifest"`
	DependencyType DependencyType `json:"dependency_type"`
	Installed      string         `json:"installed"`
	Latest         string         `json:"latest"`
	Target         *string        `json:"target"`
	Bump           Bump           `json:"bump"`
	Status         Status         `json:"status"`
	ReasonCode     ReasonCode     `json:"reason_code"`
	Reason         string         `json:"reason"`
	Blockers       []Blocker      `json:"blockers"`
	Warnings       []Warning      `json:"warnings"`
	NextAction     NextAction     `json:"next_action"`
}

// Blocker explains one constraint or runtime exclusion.
type Blocker struct {
	Type       BlockerType `json:"type"`
	Package    string      `json:"package"`
	Version    string      `json:"version,omitempty"`
	Via        string      `json:"via,omitempty"`
	Constraint string      `json:"constraint,omitempty"`
}

// Warning is a non-blocking observation about a package.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// NextAction tells the user what to do next.
type NextAction struct {
	Type        NextActionType `json:"type"`
	Command     string         `json:"command,omitempty"`
	AvailableOn string         `json:"available_on,omitempty"`
	Note        string         `json:"note,omitempty"`
}

// Note is a project-level observation.
type Note struct {
	Code    string `json:"code"`
	Package string `json:"package,omitempty"`
	Message string `json:"message"`
}

// ErrorEntry is a non-fatal failure encountered during a scan.
type ErrorEntry struct {
	Code    string `json:"code"`
	Package string `json:"package,omitempty"`
	Message string `json:"message"`
}

// NewDocument returns a Document with every slice initialized so JSON output
// uses empty arrays rather than null.
func NewDocument(generatedAt time.Time) Document {
	return Document{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   generatedAt.UTC(),
		Summary:       Summary{SuggestedCommands: []string{}},
		Policies:      []Policy{},
		Packages:      []Package{},
		Notes:         []Note{},
		Errors:        []ErrorEntry{},
		Lockfiles:     []string{},
	}
}

// NewPackage returns a Package with every slice initialized and the next
// action set to none.
func NewPackage() Package {
	return Package{
		Blockers:   []Blocker{},
		Warnings:   []Warning{},
		NextAction: NextAction{Type: NextActionNone},
	}
}
