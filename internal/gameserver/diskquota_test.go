package gameserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A server placed on another storage source keeps its files there, reached
// through a link under the runtime root, and deleting it removes both.
func TestPlaceDataOnAnotherSource(t *testing.T) {
	ctx := context.Background()
	rt := NewRuntime(t.TempDir())
	h := &LocalHost{RT: rt}
	base := filepath.Join(t.TempDir(), "hdd", "hosting")
	id := "0b1c2d3e-0000-4000-8000-000000000001"
	if err := h.PlaceData(ctx, id, base); err != nil {
		t.Fatal(err)
	}
	// Placing it again is a no-op; placing it elsewhere is refused.
	if err := h.PlaceData(ctx, id, base); err != nil {
		t.Fatalf("idempotent place: %v", err)
	}
	if err := h.PlaceData(ctx, id, filepath.Join(t.TempDir(), "other")); err == nil {
		t.Fatal("placed a second time somewhere else")
	}
	want := filepath.Join(base, id)
	if got := rt.DataDir(id); got != want {
		t.Fatalf("data dir %s, want %s", got, want)
	}
	// Without its disk image the storage is not mounted, so the server
	// must not start on the empty folder.
	if _, err := h.EnsureData(ctx, id); err == nil || !strings.Contains(err.Error(), "is its storage mounted") {
		t.Fatalf("start without the disk image: %v", err)
	}
	if err := os.WriteFile(filepath.Join(want, "world.db"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := h.RemoveData(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(rt.Root, "gameservers", id)); !os.IsNotExist(err) {
		t.Fatalf("link left behind: %v", err)
	}
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Fatalf("placed folder left behind: %v", err)
	}
	// A server on the default disk cannot be moved by placing it.
	other := "0b1c2d3e-0000-4000-8000-000000000002"
	if err := os.MkdirAll(filepath.Join(rt.Root, "gameservers", other), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := h.PlaceData(ctx, other, base); err == nil {
		t.Fatal("placed a server that already has a folder on the default disk")
	}
	for _, bad := range []string{"relative/path", "/", filepath.Join(rt.Root, "gameservers", "x")} {
		if err := h.PlaceData(ctx, "0b1c2d3e-0000-4000-8000-000000000003", bad); err == nil {
			t.Fatalf("accepted base %q", bad)
		}
	}
	// Empty base is the default disk: nothing to do.
	if err := h.PlaceData(ctx, "0b1c2d3e-0000-4000-8000-000000000004", ""); err != nil {
		t.Fatal(err)
	}
}

func TestParseMeminfo(t *testing.T) {
	got, err := parseMeminfo("MemTotal:       65011712 kB\nMemFree:         1048576 kB\nMemAvailable:   39845888 kB\nSwapTotal: 49283068 kB\n")
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalBytes != 65011712<<10 || got.AvailableBytes != 39845888<<10 {
		t.Fatalf("%+v", got)
	}
	if _, err := parseMeminfo("MemTotal: 1 kB\n"); err == nil {
		t.Fatal("accepted meminfo without MemAvailable")
	}
	// The real file on this machine parses.
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		if m, err := parseMeminfo(string(raw)); err != nil || m.AvailableBytes > m.TotalBytes {
			t.Fatalf("/proc/meminfo: %+v %v", m, err)
		}
	}
}
