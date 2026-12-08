package npm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/npmrc"
	"github.com/ernilambar/depknot/internal/registry"
)

// Fetcher fetches full npm packuments, which include publication times that
// abbreviated metadata omits.
type Fetcher struct {
	client *registry.Client
	config npmrc.Config
}

// NewFetcher returns a registry fetcher.
func NewFetcher(client *registry.Client) *Fetcher {
	return &Fetcher{client: client}
}

// Configure applies .npmrc registries and auth settings.
func (f *Fetcher) Configure(config npmrc.Config) {
	f.config = config
}

type packument struct {
	Versions map[string]packumentVersion `json:"versions"`
	Time     map[string]string           `json:"time"`
}

type packumentVersion struct {
	Version              string            `json:"version"`
	Dependencies         map[string]string `json:"dependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	PeerDependenciesMeta map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta"`
	Engines    map[string]string `json:"engines"`
	Deprecated string            `json:"deprecated"`
}

// Versions returns every published version of pkg with its publication time.
func (f *Fetcher) Versions(ctx context.Context, pkg string) ([]ecosystem.Release, error) {
	base := f.config.RegistryURL(pkg)
	rawURL := npmrc.PackumentURL(base, pkg)
	data, err := f.client.GetWithAuth(ctx, rawURL, f.config.AuthHeader(rawURL))
	if err != nil {
		return nil, err
	}
	var doc packument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode %s: %w", pkg, err)
	}
	if len(doc.Versions) == 0 {
		return nil, fmt.Errorf("no versions for %s", pkg)
	}
	releases := make([]ecosystem.Release, 0, len(doc.Versions))
	for version, entry := range doc.Versions {
		if version == "" {
			continue
		}
		if entry.Version == "" {
			entry.Version = version
		}
		published, _ := time.Parse(time.RFC3339, doc.Time[version])
		releases = append(releases, ecosystem.Release{
			Version:           entry.Version,
			PublishedAt:       published,
			PublishedAtSource: ecosystem.PublishTimePublished,
			Requires:          entry.Dependencies,
			Peers:             entry.PeerDependencies,
			PeerOptional:      peerOptional(entry.PeerDependenciesMeta),
			Engines:           entry.Engines,
			Deprecated:        entry.Deprecated,
		})
	}
	return releases, nil
}
