package storage

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeLoopMounts records mounts and reports them back through ReadMounts.
type fakeLoopMounts struct {
	mu     sync.Mutex
	mounts []string // mount points
	calls  [][]string
}

func (f *fakeLoopMounts) dir(t *testing.T) Directory {
	t.Helper()
	h := liveHost()
	h.ReadMounts = func() (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		text := "36 1 8:1 / / rw - ext4 /dev/sda1 rw\n"
		for i, m := range f.mounts {
			text += "40 1 7:" + string(rune('0'+i)) + " / " + m + " rw - ext4 /dev/loop" + string(rune('0'+i)) + " rw\n"
		}
		return text, nil
	}
	return Directory{Host: h, Run: func(_ context.Context, name string, args ...string) error {
		time.Sleep(20 * time.Millisecond) // widen any race window
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, append([]string{name}, args...))
		if name == BinMount {
			f.mounts = append(f.mounts, args[len(args)-1])
		}
		return nil
	}}
}

func containerRootFixture(t *testing.T) (pool, ctRoot string) {
	t.Helper()
	if filepath.Separator != '/' {
		t.Skip("requires a POSIX host")
	}
	base := filepath.ToSlash(t.TempDir())
	pool = base + "/pool"
	ctRoot = pool + "/volumes/" + ClassContainerRoot + "/98df"
	if err := os.MkdirAll(ctRoot, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, img := range []string{ctRoot + VolumeSizeExt, pool + VolumeSizeExt} {
		if err := os.WriteFile(img, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return pool, ctRoot
}

func TestEnsureEnclosingRootsMountsOwnerDisk(t *testing.T) {
	_, ctRoot := containerRootFixture(t)
	f := &fakeLoopMounts{}
	d := f.dir(t)
	// The borrowed folder does not exist until the owner's disk is mounted.
	if err := d.EnsureEnclosingRootsMounted(context.Background(), ctRoot+"/root"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("want one mount (the owner's disk only, never pool.img), got %v", f.calls)
	}
	if got := f.calls[0]; got[len(got)-2] != ctRoot+VolumeSizeExt || got[len(got)-1] != ctRoot {
		t.Fatalf("mounted the wrong image: %v", got)
	}
	// Already mounted: nothing more.
	if err := d.EnsureEnclosingRootsMounted(context.Background(), ctRoot+"/root"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("remounted a mounted disk: %v", f.calls)
	}
}

func TestEnsureDirectoryRootMountedOnceUnderRace(t *testing.T) {
	_, ctRoot := containerRootFixture(t)
	f := &fakeLoopMounts{}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each caller is its own Directory, as separate processes are.
			errs <- f.dir(t).EnsureEnclosingRootsMounted(context.Background(), ctRoot+"/root")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(f.calls) != 1 {
		t.Fatalf("image mounted %d times: %v", len(f.calls), f.calls)
	}
}
