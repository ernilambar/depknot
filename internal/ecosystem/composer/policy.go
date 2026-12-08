package composer

import (
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/policy"
)

// minCooldownVersion is the first Composer release reported to support
// config.policy.cooldown. Documentation does not state it; secondary sources
// say 2.11, so an older local Composer disables the configured gate.
var minCooldownVersion = [2]int{2, 11}

// Policy reads config.policy from the root composer.json.
func (c *Composer) Policy(p ecosystem.Project) (ecosystem.ReleaseAgePolicy, error) {
	manifest, err := readManifest(p.ManifestPath)
	if err != nil {
		return ecosystem.ReleaseAgePolicy{}, err
	}
	parsed := policy.ParseComposer(manifest.Config, nil)
	result := ecosystem.ReleaseAgePolicy{
		Duration:  parsed.Cooldown.Duration,
		Block:     parsed.Cooldown.Block,
		Source:    parsed.Cooldown.Source,
		Abandoned: parsed.AbandonedBlock,
		Err:       parsed.Err,
		Notes:     policyNotes(parsed.Notes, parsed.Cooldown.Notes),
	}
	for _, rule := range parsed.Cooldown.Ignore {
		result.Ignore = append(result.Ignore, ecosystem.IgnoreRule{
			Pattern:    rule.Pattern,
			Constraint: rule.Constraint,
			Reason:     rule.Reason,
		})
		result.Excludes = append(result.Excludes, rule.Pattern)
	}
	if result.Excludes == nil {
		result.Excludes = []string{}
	}

	if result.Duration > 0 {
		major, minor, ok := c.composerVersion()
		switch {
		case !ok:
			result.Notes = append(result.Notes, ecosystem.PolicyNote{
				Code:    "composer_version_unknown",
				Message: "Local Composer version could not be determined; the configured cooldown is applied as written.",
			})
		case versionLess(major, minor, minCooldownVersion[0], minCooldownVersion[1]):
			result.Duration = 0
			result.Source = ""
			result.Notes = append(result.Notes, ecosystem.PolicyNote{
				Code:    "unsupported_composer_version",
				Message: "Composer before 2.11 does not support config.policy.cooldown; the configured cooldown is ignored.",
			})
		}
	}
	result.Enforced = result.Duration > 0 && result.Block
	return result, nil
}

func policyNotes(groups ...[]policy.Note) []ecosystem.PolicyNote {
	var notes []ecosystem.PolicyNote
	for _, group := range groups {
		for _, note := range group {
			notes = append(notes, ecosystem.PolicyNote{Code: note.Code, Message: note.Message})
		}
	}
	return notes
}

func versionLess(major, minor, wantMajor, wantMinor int) bool {
	if major != wantMajor {
		return major < wantMajor
	}
	return minor < wantMinor
}

func (c *Composer) composerVersion() (int, int, bool) {
	c.versionOnce.Do(func() {
		c.versionMajor, c.versionMinor, c.versionOK = c.versionFn()
	})
	return c.versionMajor, c.versionMinor, c.versionOK
}

func (c *Composer) runtime() runtimeInfo {
	c.runtimeOnce.Do(func() { c.runtimeInfo = c.runtimeFn() })
	return c.runtimeInfo
}
