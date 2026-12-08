package advisor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
)

type panickingEcosystem struct{ *fakeEcosystem }

func (p *panickingEcosystem) Versions(context.Context, string) ([]ecosystem.Release, error) {
	panic("boom")
}

func TestScanRecoversFromPanickingAnalyzer(t *testing.T) {
	eco := &panickingEcosystem{fakeEcosystem: &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{
				Name:       "vendor/pkg",
				Constraint: "^1.0",
				Type:       ecosystem.DependencyProd,
			}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0", Direct: true}},
		},
	}}
	scanner := Scanner{
		Ecosystems: []ecosystem.Ecosystem{eco},
		Now:        func() time.Time { return time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC) },
	}
	_, err := scanner.Scan(context.Background(), ".", Options{})
	if err == nil || !strings.Contains(err.Error(), "internal failure analyzing vendor/pkg") {
		t.Fatalf("Scan error = %v, want an internal failure naming the package", err)
	}
}

func scanWithOptions(t *testing.T, eco *fakeEcosystem, opts Options) error {
	t.Helper()
	scanner := Scanner{
		Ecosystems: []ecosystem.Ecosystem{eco},
		Now:        func() time.Time { return time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC) },
	}
	_, err := scanner.Scan(context.Background(), ".", opts)
	return err
}

func TestScanUnknownPackageIsError(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
	}
	err := scanWithOptions(t, eco, Options{IncludeDev: true, Package: "missing/pkg"})
	if err == nil || !strings.Contains(err.Error(), `"missing/pkg"`) {
		t.Fatalf("Scan error = %v, want unknown package error", err)
	}
}

func TestScanDevPackageSkippedByNoDevIsNotError(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{
				Name:       "vendor/tool",
				Constraint: "^1.0",
				Type:       ecosystem.DependencyDev,
			}},
			Packages: []ecosystem.Locked{{Name: "vendor/tool", Version: "1.0.0"}},
		},
	}
	if err := scanWithOptions(t, eco, Options{IncludeDev: false, Package: "vendor/tool"}); err != nil {
		t.Fatalf("Scan: %v", err)
	}
}
