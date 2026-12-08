package pnpm

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ernilambar/depknot/internal/policy"
	"gopkg.in/yaml.v3"
)

// workspaceFile is pnpm-workspace.yaml: workspace globs plus pnpm settings.
type workspaceFile struct {
	Packages                 []string `yaml:"packages"`
	MinimumReleaseAge        *int64   `yaml:"minimumReleaseAge"`
	MinimumReleaseAgeExclude []string `yaml:"minimumReleaseAgeExclude"`
	StrictPeerDependencies   *bool    `yaml:"strictPeerDependencies"`
	EngineStrict             *bool    `yaml:"engineStrict"`
}

func readWorkspace(root string) (workspaceFile, error) {
	path := filepath.Join(root, "pnpm-workspace.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return workspaceFile{}, nil
		}
		return workspaceFile{}, fmt.Errorf("read %s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var workspace workspaceFile
	if err := decoder.Decode(&workspace); err != nil {
		return workspaceFile{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return workspace, nil
}

func (w workspaceFile) settings() policy.PnpmSettings {
	return policy.PnpmSettings{
		MinimumReleaseAge: w.MinimumReleaseAge,
		Excludes:          w.MinimumReleaseAgeExclude,
		StrictPeers:       w.StrictPeerDependencies != nil && *w.StrictPeerDependencies,
		EngineStrict:      w.EngineStrict != nil && *w.EngineStrict,
	}
}
