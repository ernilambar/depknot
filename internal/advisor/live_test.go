//go:build live

package advisor

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/brand"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/bun"
	"github.com/ernilambar/depknot/internal/ecosystem/composer"
	"github.com/ernilambar/depknot/internal/ecosystem/gomod"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
	"github.com/ernilambar/depknot/internal/ecosystem/pnpm"
	"github.com/ernilambar/depknot/internal/registry"
)

// TestLiveScan scans a real project over the network. Set LIVE_SCAN_DIR to
// a project directory and run with -tags=live. It is never part of CI.
func TestLiveScan(t *testing.T) {
	dir := os.Getenv("LIVE_SCAN_DIR")
	if dir == "" {
		t.Skip("set LIVE_SCAN_DIR to a project directory")
	}
	client := registry.New(registry.Options{UserAgent: brand.UserAgent("live-test")})
	scanner := Scanner{
		Ecosystems: []ecosystem.Ecosystem{composer.New(client), npm.New(client), pnpm.New(client), bun.New(client), gomod.New(client)},
		Now:        time.Now,
	}
	doc, err := scanner.Scan(context.Background(), dir, Options{IncludeDev: true})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(doc.Packages) == 0 {
		t.Fatal("no direct dependencies reported")
	}
	t.Logf("%d packages: available=%d cooldown=%d needs_constraint_change=%d blocked=%d unknown=%d",
		len(doc.Packages), doc.Summary.Available, doc.Summary.Cooldown,
		doc.Summary.NeedsConstraintChange, doc.Summary.Blocked, doc.Summary.Unknown)
}
