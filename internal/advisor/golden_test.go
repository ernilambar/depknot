package advisor

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/bun"
	"github.com/ernilambar/depknot/internal/ecosystem/composer"
	"github.com/ernilambar/depknot/internal/ecosystem/gomod"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
	"github.com/ernilambar/depknot/internal/ecosystem/pnpm"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite scan golden files")

// TestScanGolden scans one committed project per ecosystem through recorded
// registry responses. HOME and PATH are emptied so user config and installed
// runtimes cannot change the output.
func TestScanGolden(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("COMPOSER_POLICY_COOLDOWN_PERIOD", "")
	t.Setenv("COMPOSER_POLICY_COOLDOWN_BLOCK", "")
	t.Setenv("COMPOSER_NO_BLOCKING", "")
	t.Setenv("GOPROXY", "")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GONOPROXY", "")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOTOOLCHAIN", "")

	transport, err := registry.NewRecordedTransport("../../testdata/registry/index.json")
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	for _, name := range []string{"composer", "npm", "pnpm", "bun", "go"} {
		t.Run(name, func(t *testing.T) {
			client := registry.New(registry.Options{Transport: transport})
			scanner := Scanner{
				Ecosystems: []ecosystem.Ecosystem{composer.New(client), npm.New(client), pnpm.New(client), bun.New(client), gomod.New(client)},
				Now:        func() time.Time { return time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC) },
			}
			doc, err := scanner.Scan(context.Background(), filepath.Join("../../testdata/scan", name), Options{
				IncludeDev:    true,
				WarnNewerThan: time.Hour,
			})
			if err != nil {
				t.Fatalf("Scan: %v", err)
			}
			// Elapsed is wall-clock; the header test covers its formatting.
			doc.Elapsed = 0

			var table bytes.Buffer
			if err := render.WriteTable(&table, doc, false); err != nil {
				t.Fatalf("WriteTable: %v", err)
			}
			var structured bytes.Buffer
			if err := render.WriteJSON(&structured, doc); err != nil {
				t.Fatalf("WriteJSON: %v", err)
			}
			compareGolden(t, filepath.Join("../../testdata/scan/golden", name+".table"), table.Bytes())
			compareGolden(t, filepath.Join("../../testdata/scan/golden", name+".json"), structured.Bytes())
		})
	}
}

func compareGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir golden dir: %v", err)
		}
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s changed (rerun with -update-golden):\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}
