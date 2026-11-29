//go:build linux

package claudeagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHideFS(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root to mount")
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		t.Skip("no /dev/fuse")
	}
	dir := t.TempDir()
	src, mnt := filepath.Join(dir, "src"), filepath.Join(dir, "mnt")
	_ = os.MkdirAll(filepath.Join(src, "app"), 0o755)
	for name, body := range map[string]string{".env": "SECRET", ".env.local": "SECRET", ".env.example": "K=", "main.js": "code"} {
		_ = os.WriteFile(filepath.Join(src, "app", name), []byte(body), 0o644)
	}
	_ = os.Symlink(".env", filepath.Join(src, "app", "link"))
	_ = os.MkdirAll(filepath.Join(src, "app", ".ssh"), 0o700)
	_ = os.WriteFile(filepath.Join(src, "app", ".ssh", "id_rsa"), []byte("KEY"), 0o600)
	_ = os.WriteFile(filepath.Join(src, "app", ".git-credentials"), []byte("https://u:p@h"), 0o600)
	srv, err := MountHidden(src, mnt)
	if err != nil {
		t.Skipf("cannot mount here: %v", err)
	}
	defer srv.Unmount()
	app := filepath.Join(mnt, "app")
	ents, _ := os.ReadDir(app)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, ","); got != ".env.example,link,main.js" {
		t.Fatalf("listing %s", got)
	}
	for _, p := range []string{".env", ".env.local", "link", ".ssh/id_rsa", ".git-credentials"} {
		if b, err := os.ReadFile(filepath.Join(app, p)); err == nil {
			t.Fatalf("%s readable: %s", p, b)
		}
	}
	if err := os.WriteFile(filepath.Join(app, ".env.new"), []byte("x"), 0o644); err == nil {
		t.Fatal("created a hidden file")
	}
	if err := os.Rename(filepath.Join(app, "main.js"), filepath.Join(app, ".env2")); err == nil {
		t.Fatal("renamed to a hidden name")
	}
	if err := os.WriteFile(filepath.Join(app, "new.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "app", "new.txt")); string(b) != "hi" {
		t.Fatal("write did not pass through")
	}
}
