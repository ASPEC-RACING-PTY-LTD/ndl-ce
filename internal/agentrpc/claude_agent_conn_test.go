package agentrpc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveInRootStaysInTheContainer(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "root", "app"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "srv"), 0o755)
	_ = os.Symlink("/root/app", filepath.Join(root, "srv", "abs"))
	_ = os.Symlink("../../..", filepath.Join(root, "srv", "up"))
	_ = os.Symlink("/etc", filepath.Join(root, "hostetc"))
	real, _ := filepath.EvalSymlinks(root)
	if p, err := resolveInRoot(root, "srv/abs"); err != nil || p != filepath.Join(real, "root", "app") {
		t.Fatalf("absolute link: %s %v", p, err)
	}
	if p, err := resolveInRoot(root, "srv/up"); err != nil || p != real {
		t.Fatalf("up link: %s %v", p, err)
	}
	if _, err := resolveInRoot(root, "hostetc"); err == nil {
		t.Fatal("/etc must resolve inside the container, where it does not exist")
	}
	if p, err := resolveInRoot(root, ""); err != nil || p != real {
		t.Fatalf("whole fs: %s %v", p, err)
	}
}
