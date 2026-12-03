package storage

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
)

const (
	BinMkfsExt4   = "/usr/sbin/mkfs.ext4"
	BinMount      = "/usr/bin/mount"
	BinUmount     = "/usr/bin/umount"
	BinE2fsck     = "/usr/sbin/e2fsck"
	BinResize2fs  = "/usr/sbin/resize2fs"
	BinLosetup    = "/usr/sbin/losetup"
	VolumeSizeExt = ".img"
)

// CommandRunner executes a validated argv. Tests replace it.
type CommandRunner func(ctx context.Context, name string, args ...string) error

func allowedLimitBin(name string) bool {
	switch name {
	case BinMkfsExt4, BinMount, BinUmount, BinE2fsck, BinResize2fs, BinLosetup:
		return true
	default:
		return false
	}
}

// LiveRun is the production runner for directory rootfs images.
func LiveRun(ctx context.Context, name string, args ...string) error {
	if !allowedLimitBin(name) {
		return fmt.Errorf("refusing unlisted binary %s", name)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if name == BinE2fsck {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() <= 1 {
				return nil
			}
		}
		if len(out) == 0 {
			return err
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d Directory) runLimit(ctx context.Context, name string, args ...string) error {
	if !allowedLimitBin(name) {
		return fmt.Errorf("refusing unlisted binary %s", name)
	}
	if d.Run != nil {
		return d.Run(ctx, name, args...)
	}
	return fmt.Errorf("directory filesystem limit runner is unavailable")
}

func directoryRootImage(abs string) string {
	return abs + VolumeSizeExt
}

func MkfsExt4ImageArgv(img string) ([]string, error) {
	img = path.Clean(img)
	if img == "" || img != path.Clean(img) || strings.Contains(img, "..") || !strings.HasPrefix(img, "/") {
		return nil, fmt.Errorf("rootfs image path is invalid")
	}
	return []string{BinMkfsExt4, "-F", "-q", img}, nil
}

func MountLoopArgv(img, mount string) ([]string, error) {
	img = path.Clean(img)
	mount = path.Clean(mount)
	if img == "" || mount == "" || strings.Contains(img, "..") || strings.Contains(mount, "..") {
		return nil, fmt.Errorf("loop mount locators are invalid")
	}
	if !strings.HasPrefix(img, "/") || !strings.HasPrefix(mount, "/") {
		return nil, fmt.Errorf("loop mount locators must be absolute")
	}
	// loop is a mount(8) userspace option. Do not pass filesystem-specific
	// flags such as nouuid (XFS). Debian 13 util-linux feeds remaining -o
	// values to fsconfig(), and ext4 rejects unknown parameters.
	return []string{BinMount, "-o", "loop", img, mount}, nil
}

func UmountArgv(mount string) ([]string, error) {
	mount = path.Clean(mount)
	if mount == "" || mount == "/" || strings.Contains(mount, "..") || !strings.HasPrefix(mount, "/") {
		return nil, fmt.Errorf("umount path is invalid")
	}
	return []string{BinUmount, mount}, nil
}

func Resize2fsArgv(img string) ([]string, error) {
	img = path.Clean(img)
	if img == "" || strings.Contains(img, "..") || !strings.HasPrefix(img, "/") {
		return nil, fmt.Errorf("resize2fs path is invalid")
	}
	return []string{BinResize2fs, img}, nil
}

func E2fsckImageArgv(img string) ([]string, error) {
	img = path.Clean(img)
	if img == "" || strings.Contains(img, "..") || !strings.HasPrefix(img, "/") {
		return nil, fmt.Errorf("e2fsck path is invalid")
	}
	return []string{BinE2fsck, "-f", "-p", img}, nil
}

func (d Directory) enforceContainerRootSize(ctx context.Context, abs string, size int64) error {
	if size < MinRootBytes {
		return ErrInvalidSize
	}
	img := directoryRootImage(abs)
	f, err := os.OpenFile(img, os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return err
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		_ = os.Remove(img)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(img)
		return err
	}
	if d.Run == nil {
		return nil
	}
	mkfs, err := MkfsExt4ImageArgv(img)
	if err != nil {
		_ = os.Remove(img)
		return err
	}
	if err := d.runLimit(ctx, mkfs[0], mkfs[1:]...); err != nil {
		_ = os.Remove(img)
		return err
	}
	mnt, err := MountLoopArgv(img, abs)
	if err != nil {
		_ = os.Remove(img)
		return err
	}
	if err := d.runLimit(ctx, mnt[0], mnt[1:]...); err != nil {
		_ = os.Remove(img)
		return err
	}
	return nil
}

func (d Directory) unmountContainerRoot(ctx context.Context, abs string) {
	if d.Run == nil {
		return
	}
	if argv, err := UmountArgv(abs); err == nil {
		_ = d.runLimit(ctx, argv[0], argv[1:]...)
	}
}

// ResizeVolume grows or shrinks a directory-backed container root. ext4 can
// only shrink unmounted, so a shrink requires a stopped container.
func (d Directory) ResizeVolume(ctx context.Context, req CreateVolumeRequest, hint PoolHint) error {
	if req.Class != ClassContainerRoot {
		return fmt.Errorf("directory resize is only implemented for container roots")
	}
	if req.Size < MinRootBytes || req.Size > MaxVolumeBytes {
		return ErrInvalidSize
	}
	if hint.RootPath == "" {
		hint.RootPath = req.RootPath
	}
	if hint.PoolID == "" {
		hint.PoolID = req.PoolID
	}
	pool, err := d.AssertWritablePool(hint)
	if err != nil {
		return err
	}
	rel := strings.TrimSpace(req.BackendRef)
	if rel == "" {
		rel = volumeRel(req.Class, req.VolumeID, FormatDirectory)
	}
	abs, err := JoinUnder(hint.RootPath, rel)
	if err != nil {
		return err
	}
	if err := d.refuseEscape(hint.RootPath, abs); err != nil {
		return err
	}
	img := directoryRootImage(abs)
	st, err := os.Stat(img)
	if err != nil {
		return fmt.Errorf("container root image is missing")
	}
	if req.Size == st.Size() {
		// A same-size resize finishes an interrupted grow; when the
		// filesystem already fills the image there is nothing to do.
		if n, err := ext4Bytes(img); err == nil && n == req.Size {
			return nil
		}
	}
	// The storage observer remounts unmounted container roots every few
	// seconds; the lock keeps it (and container start) off the image while
	// it is unmounted for fsck, resize2fs and truncate.
	unlock, err := lockImage(img)
	if err != nil {
		return err
	}
	defer unlock()
	if req.Size < st.Size() {
		if req.Live {
			return fmt.Errorf("a directory-backed disk can only shrink while the container is stopped")
		}
		return d.shrinkVolume(ctx, abs, img, req.Size)
	}
	if err := AdmitPhysicalFree(pool.Capacity.UsableBytes); err != nil {
		return err
	}
	if req.Live {
		return d.growVolumeLive(ctx, abs, img, st.Size(), req)
	}
	d.unmountContainerRoot(ctx, abs)
	if req.Size > st.Size() {
		f, err := os.OpenFile(img, os.O_RDWR, 0o640)
		if err != nil {
			return err
		}
		if err := f.Truncate(req.Size); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	if d.Run != nil {
		fsck, err := E2fsckImageArgv(img)
		if err != nil {
			return err
		}
		if err := d.runLimit(ctx, fsck[0], fsck[1:]...); err != nil {
			return err
		}
		resize, err := Resize2fsArgv(img)
		if err != nil {
			return err
		}
		if err := d.runLimit(ctx, resize[0], resize[1:]...); err != nil {
			return err
		}
		mnt, err := MountLoopArgv(img, abs)
		if err != nil {
			return err
		}
		if err := d.runLimit(ctx, mnt[0], mnt[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// Resize2fsToArgv resizes the filesystem in img to size bytes.
func Resize2fsToArgv(img string, size int64) ([]string, error) {
	argv, err := Resize2fsArgv(img)
	if err != nil {
		return nil, err
	}
	if size < MinRootBytes || size > MaxVolumeBytes {
		return nil, ErrInvalidSize
	}
	return append(argv, fmt.Sprintf("%dK", size/1024)), nil
}

// ext4Bytes is replaced in tests.
var ext4Bytes = ext4ImageBytes

// shrinkVolume shrinks a stopped container root. The image is truncated only
// after resize2fs succeeds and the superblock proves the filesystem fits, so a
// failure at any earlier step leaves the data intact and the disk remounted.
func (d Directory) shrinkVolume(ctx context.Context, abs, img string, size int64) error {
	if d.Run == nil {
		return fmt.Errorf("directory filesystem limit runner is unavailable")
	}
	if !d.containerRootMounted(abs) {
		if err := d.mountRoot(ctx, abs, img); err != nil {
			return err
		}
	}
	st, err := d.host().StatFS(abs)
	if err != nil {
		return fmt.Errorf("measure container disk usage: %w", err)
	}
	var used int64
	if st.Blocks > st.BlocksFree {
		used = int64(st.Blocks-st.BlocksFree) * st.BlockSize
	}
	if floor := ShrinkFloor(used); size < floor {
		return ShrinkTooSmallError(used, floor)
	}
	umount, err := UmountArgv(abs)
	if err != nil {
		return err
	}
	if err := d.runLimit(ctx, umount[0], umount[1:]...); err != nil {
		return fmt.Errorf("the container disk is busy; stop the container and try again: %w", err)
	}
	if d.containerRootMounted(abs) {
		return fmt.Errorf("the container disk is still mounted; stop the container and try again")
	}
	remount := func(cause error) error {
		if mnt, err := MountLoopArgv(img, abs); err == nil {
			_ = d.runLimit(ctx, mnt[0], mnt[1:]...)
		}
		return cause
	}
	fsck, err := E2fsckImageArgv(img)
	if err != nil {
		return remount(err)
	}
	if err := d.runLimit(ctx, fsck[0], fsck[1:]...); err != nil {
		return remount(fmt.Errorf("filesystem check failed before shrink; nothing was changed: %w", err))
	}
	resize, err := Resize2fsToArgv(img, size)
	if err != nil {
		return remount(err)
	}
	if err := d.runLimit(ctx, resize[0], resize[1:]...); err != nil {
		return remount(fmt.Errorf("filesystem shrink failed; the disk keeps its old size: %w", err))
	}
	fsBytes, err := ext4Bytes(img)
	if err != nil {
		return remount(fmt.Errorf("could not confirm the filesystem shrank; the disk keeps its old size: %w", err))
	}
	if fsBytes > size {
		return remount(fmt.Errorf("the filesystem is still %d bytes, larger than %d; the disk keeps its old size", fsBytes, size))
	}
	f, err := os.OpenFile(img, os.O_RDWR, 0o640)
	if err != nil {
		return remount(err)
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		return remount(err)
	}
	if err := f.Close(); err != nil {
		return remount(err)
	}
	if err := d.runLimit(ctx, fsck[0], fsck[1:]...); err != nil {
		return fmt.Errorf("filesystem check failed after shrink; the disk was left unmounted for inspection: %w", err)
	}
	mnt, err := MountLoopArgv(img, abs)
	if err != nil {
		return err
	}
	return d.runLimit(ctx, mnt[0], mnt[1:]...)
}

func expandFilesystem(req CreateVolumeRequest) bool {
	if req.ExpandFS == nil {
		return true
	}
	return *req.ExpandFS
}

func loopDevFromMounts(target string) string {
	target = path.Clean(target)
	raw, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if path.Clean(fields[1]) == target && strings.HasPrefix(fields[0], "/dev/loop") {
			return fields[0]
		}
	}
	return ""
}

func LosetupRefreshArgv(dev string) ([]string, error) {
	dev = path.Clean(dev)
	if !strings.HasPrefix(dev, "/dev/loop") || strings.Contains(dev, "..") {
		return nil, fmt.Errorf("loop device is invalid")
	}
	return []string{BinLosetup, "-c", dev}, nil
}

func (d Directory) growVolumeLive(ctx context.Context, abs, img string, current int64, req CreateVolumeRequest) error {
	if req.Size > current {
		f, err := os.OpenFile(img, os.O_RDWR, 0o640)
		if err != nil {
			return err
		}
		if err := f.Truncate(req.Size); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	if d.Run == nil {
		return nil
	}
	loop := mountedLoop(abs)
	if loop == "" {
		return fmt.Errorf("the container disk is not mounted, so it cannot grow while running; stop the container and try again")
	}
	argv, err := LosetupRefreshArgv(loop)
	if err != nil {
		return err
	}
	if err := d.runLimit(ctx, argv[0], argv[1:]...); err != nil {
		return err
	}
	if !expandFilesystem(req) {
		return nil
	}
	// resize2fs grows a mounted ext4 online through its block device; given
	// the mount point it fails with "Is a directory".
	resize, err := Resize2fsArgv(loop)
	if err != nil {
		return err
	}
	if err := d.runLimit(ctx, resize[0], resize[1:]...); err != nil {
		// The image is already larger; saving the same size again retries
		// only the filesystem step, online.
		return fmt.Errorf("the disk grew but its filesystem could not grow online; save the same size again to retry: %w", err)
	}
	return nil
}

// mountedLoop is replaced in tests.
var mountedLoop = loopDevFromMounts

func (d Directory) restoreContainerRoots(root string) {
	if d.Run == nil {
		return
	}
	dir := path.Join(root, "volumes", ClassContainerRoot)
	ents, err := d.host().ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		name := e.Name()
		if !strings.HasSuffix(name, VolumeSizeExt) {
			continue
		}
		abs := path.Join(dir, strings.TrimSuffix(name, VolumeSizeExt))
		_ = d.EnsureDirectoryRootMounted(context.Background(), abs)
	}
}

// RestoreLoopMounts remounts bounded Directory container-root images under storageRoot.
func (d Directory) RestoreLoopMounts(ctx context.Context, storageRoot string) error {
	storageRoot = path.Clean(storageRoot)
	if storageRoot == "" || storageRoot == "/" {
		return fmt.Errorf("storage root is invalid")
	}
	ents, err := os.ReadDir(storageRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		d.restoreContainerRoots(path.Join(storageRoot, e.Name()))
	}
	return nil
}

// EnsureDirectoryRootMounted loop-mounts a sized container-root image onto abs.
// A missing image is treated as a legacy unbounded directory and is left alone.
func (d Directory) EnsureDirectoryRootMounted(ctx context.Context, abs string) error {
	abs = path.Clean(abs)
	if abs == "" || abs == "/" || strings.Contains(abs, "..") || !strings.HasPrefix(abs, "/") {
		return fmt.Errorf("container root path is invalid")
	}
	img := directoryRootImage(abs)
	if _, err := os.Stat(img); err != nil {
		return nil
	}
	if d.containerRootMounted(abs) {
		return nil
	}
	if imageLocked(img) {
		return ErrDiskResizing
	}
	// Containers start in parallel at boot, and a container that borrows a
	// folder from another one mounts that one's image too. Serialise the
	// mount and check again under the lock, so an image is never mounted
	// twice (two r/w ext4 mounts of one image corrupt it).
	unlock, err := lockImageMount(img)
	if err != nil {
		return err
	}
	defer unlock()
	if d.containerRootMounted(abs) {
		return nil
	}
	return d.mountRoot(ctx, abs, img)
}

// isContainerRootDir reports whether p is <storage>/volumes/container-root/<id>.
func isContainerRootDir(p string) bool {
	parent := path.Dir(p)
	return path.Base(parent) == ClassContainerRoot && path.Base(path.Dir(parent)) == "volumes"
}

// EnsureEnclosingRootsMounted mounts every sized container-root image that
// holds abs, outermost first, then abs itself if it is one. A folder borrowed
// from inside another container's disk exists only once that disk is mounted,
// and its owner may not have started yet.
func (d Directory) EnsureEnclosingRootsMounted(ctx context.Context, abs string) error {
	abs = path.Clean(abs)
	if abs == "" || abs == "/" || strings.Contains(abs, "..") || !strings.HasPrefix(abs, "/") {
		return fmt.Errorf("container root path is invalid")
	}
	chain := []string{abs}
	for p := path.Dir(abs); p != "/"; p = path.Dir(p) {
		if isContainerRootDir(p) {
			chain = append(chain, p)
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if err := d.EnsureDirectoryRootMounted(ctx, chain[i]); err != nil {
			return err
		}
	}
	return nil
}

func (d Directory) mountRoot(ctx context.Context, abs, img string) error {
	if d.Run == nil {
		return fmt.Errorf("container root image is present but not mounted")
	}
	mnt, err := MountLoopArgv(img, abs)
	if err != nil {
		return err
	}
	return d.runLimit(ctx, mnt[0], mnt[1:]...)
}

func (d Directory) containerRootMounted(abs string) bool {
	text, err := d.host().ReadMounts()
	if err != nil {
		return false
	}
	cover, ok := CoveringMount(abs, ParseMountinfo(text))
	return ok && cover.MountPoint == abs
}
