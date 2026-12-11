package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
)

// A sized folder is a plain directory with a hard size limit: an ext4 image
// kept next to it (<dir>.img) and loop-mounted onto it. It is the same
// mechanism container roots use, offered for any folder the agent owns, such
// as a hosted game server's data folder.

// SizedDirUsage is a sized folder's limit and what its filesystem holds.
type SizedDirUsage struct {
	Limited    bool  `json:"limited"`
	Mounted    bool  `json:"mounted"`
	LimitBytes int64 `json:"limit_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
	FreeBytes  int64 `json:"free_bytes"`
}

// ErrSizedDirNotEmpty refuses to put a limit on a folder that already holds
// data: mounting the image over it would hide that data.
var ErrSizedDirNotEmpty = errors.New("the folder already holds data, so a size limit cannot be added to it")

func cleanSizedDir(abs string) (string, error) {
	abs = path.Clean(abs)
	if abs == "" || abs == "/" || strings.Contains(abs, "..") || !strings.HasPrefix(abs, "/") {
		return "", fmt.Errorf("sized folder path is invalid")
	}
	return abs, nil
}

// SizedDirImage is where the image for abs lives.
func SizedDirImage(abs string) string { return directoryRootImage(path.Clean(abs)) }

// HasSizedDir reports whether abs has a size-limit image.
func HasSizedDir(abs string) bool {
	_, err := os.Stat(SizedDirImage(abs))
	return err == nil
}

func dirEmpty(abs string) (bool, error) {
	f, err := os.Open(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, err
	}
	defer f.Close()
	names, err := f.Readdirnames(1)
	if err != nil && len(names) == 0 {
		return true, nil
	}
	return len(names) == 0, nil
}

// EnsureSizedDir gives abs a hard limit of size bytes. A new folder gets a
// fresh image; an existing image is only mounted (never resized or
// reformatted). A folder that already holds data without an image is
// refused, so nothing is ever hidden or lost.
func (d Directory) EnsureSizedDir(ctx context.Context, abs string, size int64) error {
	abs, err := cleanSizedDir(abs)
	if err != nil {
		return err
	}
	if size < MinRootBytes || size > MaxVolumeBytes {
		return ErrInvalidSize
	}
	img := SizedDirImage(abs)
	if _, err := os.Stat(img); err == nil {
		return d.EnsureDirectoryRootMounted(ctx, abs)
	}
	empty, err := dirEmpty(abs)
	if err != nil {
		return err
	}
	if !empty {
		return ErrSizedDirNotEmpty
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return err
	}
	if fs, err := d.host().StatFS(path.Dir(abs)); err == nil {
		free := int64(fs.BlocksAvail) * fs.BlockSize
		if err := AdmitPhysicalFree(&free); err != nil {
			return err
		}
	}
	unlock, err := lockImageMount(img)
	if err != nil {
		return err
	}
	defer unlock()
	if err := d.enforceContainerRootSize(ctx, abs, size); err != nil {
		return err
	}
	return nil
}

// MountSizedDir mounts abs's image when it has one and it is not mounted.
// A folder without an image is left alone.
func (d Directory) MountSizedDir(ctx context.Context, abs string) error {
	abs, err := cleanSizedDir(abs)
	if err != nil {
		return err
	}
	return d.EnsureDirectoryRootMounted(ctx, abs)
}

// ResizeSizedDir changes abs's limit. Growing works while the folder is in
// use. Shrinking needs the folder unused (its server stopped) and never
// goes below what the data needs (ShrinkFloor).
func (d Directory) ResizeSizedDir(ctx context.Context, abs string, size int64, live bool) error {
	abs, err := cleanSizedDir(abs)
	if err != nil {
		return err
	}
	if size < MinRootBytes || size > MaxVolumeBytes {
		return ErrInvalidSize
	}
	img := SizedDirImage(abs)
	st, err := os.Stat(img)
	if err != nil {
		return fmt.Errorf("the folder has no size limit to change")
	}
	if size == st.Size() {
		if n, err := ext4Bytes(img); err == nil && n == size {
			return nil
		}
	}
	unlock, err := lockImage(img)
	if err != nil {
		return err
	}
	defer unlock()
	if size < st.Size() {
		if live {
			return fmt.Errorf("the disk can only shrink while the server is stopped")
		}
		return d.shrinkVolume(ctx, abs, img, size)
	}
	if !d.containerRootMounted(abs) {
		if err := d.mountRoot(ctx, abs, img); err != nil {
			return err
		}
	}
	return d.growVolumeLive(ctx, abs, img, st.Size(), CreateVolumeRequest{Size: size})
}

// SizedDirUsageOf measures abs. Limited is false for a folder without an
// image, and the other fields are then zero.
func (d Directory) SizedDirUsageOf(abs string) (SizedDirUsage, error) {
	abs, err := cleanSizedDir(abs)
	if err != nil {
		return SizedDirUsage{}, err
	}
	img := SizedDirImage(abs)
	st, err := os.Stat(img)
	if err != nil {
		return SizedDirUsage{}, nil
	}
	out := SizedDirUsage{Limited: true, LimitBytes: st.Size()}
	if !d.containerRootMounted(abs) {
		return out, nil
	}
	out.Mounted = true
	fs, err := d.host().StatFS(abs)
	if err != nil {
		return out, err
	}
	if fs.Blocks > fs.BlocksFree {
		out.UsedBytes = int64(fs.Blocks-fs.BlocksFree) * fs.BlockSize
	}
	out.FreeBytes = int64(fs.BlocksAvail) * fs.BlockSize
	return out, nil
}

// ReleaseSizedDir unmounts abs and deletes its image, with every byte that
// was in it. Callers delete the folder itself afterwards.
func (d Directory) ReleaseSizedDir(ctx context.Context, abs string) error {
	abs, err := cleanSizedDir(abs)
	if err != nil {
		return err
	}
	img := SizedDirImage(abs)
	if _, err := os.Stat(img); err != nil {
		return nil
	}
	unlock, err := lockImage(img)
	if err != nil {
		return err
	}
	defer unlock()
	if d.containerRootMounted(abs) {
		argv, err := UmountArgv(abs)
		if err != nil {
			return err
		}
		if err := d.runLimit(ctx, argv[0], argv[1:]...); err != nil {
			return fmt.Errorf("the disk is still in use; stop the server and try again: %w", err)
		}
		if d.containerRootMounted(abs) {
			return fmt.Errorf("the disk is still mounted; stop the server and try again")
		}
	}
	if err := os.Remove(img); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(imageLockPath(img))
	_ = os.Remove(imageMountLockPath(img))
	return nil
}
