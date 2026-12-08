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
