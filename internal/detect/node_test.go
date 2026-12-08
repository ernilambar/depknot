package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestNodeUsesDeclaredManager(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"packageManager":"pnpm@12.4.1"}`)
	writeFile(t, dir, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
	writeFile(t, dir, "package-lock.json", `{"lockfileVersion":3}`)
	project, ok, err := Node(dir)
	if err != nil || !ok {
		t.Fatalf("Node: ok=%v err=%v", ok, err)
	}
	if project.Manager != "pnpm" || project.Version != "12.4.1" {
		t.Errorf("project = %+v", project)
	}
	if project.Warning == "" {
		t.Error("multiple lockfiles should warn")
	}
}

func TestNodePrefersPNPMWithoutDeclaredManager(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{}`)
	writeFile(t, dir, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
	writeFile(t, dir, "package-lock.json", `{"lockfileVersion":3}`)
	project, ok, err := Node(dir)
	if err != nil || !ok {
		t.Fatalf("Node: ok=%v err=%v", ok, err)
	}
	if project.Manager != "pnpm" || project.Warning == "" {
		t.Errorf("project = %+v", project)
	}
}

func TestNodeMismatchedManagerFallsBack(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"packageManager":"npm@11.0.0"}`)
	writeFile(t, dir, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
	project, ok, err := Node(dir)
	if err != nil || !ok {
		t.Fatalf("Node: ok=%v err=%v", ok, err)
	}
	if project.Manager != "pnpm" || project.Warning == "" {
		t.Errorf("project = %+v", project)
	}
}

func TestNodeUnsupportedManagerWarns(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"packageManager":"yarn@4.1.0"}`)
	writeFile(t, dir, "package-lock.json", `{"lockfileVersion":3}`)
	project, ok, err := Node(dir)
	if err != nil || !ok {
		t.Fatalf("Node: ok=%v err=%v", ok, err)
	}
	if project.Manager != "npm" || project.Warning == "" {
		t.Errorf("project = %+v", project)
	}
}

func TestNodeWithoutLockfile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{}`)
	if _, ok, err := Node(dir); err != nil || ok {
		t.Fatalf("Node: ok=%v err=%v, want no project", ok, err)
	}
}
