package composer

import (
	"bytes"
	"encoding/json"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
)

// platform resolves PHP and extension versions for runtime blocker checks:
// config.platform first, then the local php binary, then the root requirement's
// lower bound marked as assumed.
func (c *Composer) platform(manifest manifestFile) (map[string]ecosystem.Platform, bool) {
	info := c.runtime()
	platform := make(map[string]ecosystem.Platform, len(info.extensions)+2)
	if info.php != "" {
		platform["php"] = ecosystem.Platform{Version: info.php, Source: "php binary"}
	}
	for name, version := range info.extensions {
		platform["ext-"+name] = ecosystem.Platform{Version: version, Source: "php binary"}
	}
	for name, version := range platformConfig(manifest.Config) {
		platform[name] = ecosystem.Platform{Version: version, Source: "config.platform." + name}
	}
	for name, raw := range manifest.Require {
		if !isPlatformRequirement(name) {
			continue
		}
		if _, ok := platform[name]; ok {
			continue
		}
		lower, ok := constraint.ComposerLowerBound(raw)
		if !ok {
			continue
		}
		platform[name] = ecosystem.Platform{
			Version: lower.String(),
			Source:  "composer.json require." + name,
			Assumed: true,
		}
	}
	return platform, info.ok
}

// platformConfig returns config.platform entries with string versions.
// false hides a platform package and is treated as absent.
func platformConfig(config json.RawMessage) map[string]string {
	trimmed := bytes.TrimSpace(config)
	if len(trimmed) == 0 {
		return nil
	}
	var doc struct {
		Platform map[string]json.RawMessage `json:"platform"`
	}
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return nil
	}
	versions := make(map[string]string, len(doc.Platform))
	for name, raw := range doc.Platform {
		var version string
		if err := json.Unmarshal(raw, &version); err == nil && version != "" {
			versions[name] = version
		}
	}
	return versions
}

// allowsAuthorTime reports whether a repository opted out of published-time.
func allowsAuthorTime(repositories json.RawMessage) bool {
	trimmed := bytes.TrimSpace(repositories)
	if len(trimmed) == 0 {
		return false
	}
	var entries []json.RawMessage
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return false
		}
	case '{':
		var asMap map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &asMap); err != nil {
			return false
		}
		if _, single := asMap["type"]; single {
			entries = []json.RawMessage{trimmed}
			break
		}
		for _, entry := range asMap {
			entries = append(entries, entry)
		}
	default:
		return false
	}
	for _, entry := range entries {
		var repo struct {
			RequirePublishedTime *bool `json:"require-published-time"`
		}
		if err := json.Unmarshal(entry, &repo); err != nil {
			continue
		}
		if repo.RequirePublishedTime != nil && !*repo.RequirePublishedTime {
			return true
		}
	}
	return false
}
