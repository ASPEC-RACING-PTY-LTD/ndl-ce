package gameserver

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Hardened game servers: servers sold through a hosting integration run
// customer code (addons, plugins, mods), so they are treated as untrusted.
// Servers an administrator creates are not changed.
//
//   - not root: the server runs as HostedUID, owning only its own folder;
//   - no Linux capabilities and a process limit;
//   - their own network (HostedNetwork) where servers cannot reach each
//     other, the host, private networks or link-local addresses; only the
//     internet and their own published ports (hostedfw.go).
const (
	HostedUID      = 10001
	HostedGID      = 10001
	HostedPIDs     = 4096
	HostedNetwork  = "ndl-hosted"
	HostedBridge   = "ndlhosted0"
	hardenedMarker = "gameservers-hardened"
)

// hardenedArgs are the docker run flags of a hardened server.
func hardenedArgs() []string {
	return []string{
		"--user", fmt.Sprintf("%d:%d", HostedUID, HostedGID),
		"--cap-drop", "ALL",
		"--pids-limit", fmt.Sprint(HostedPIDs),
	}
}

func (h *LocalHost) hardenedPath(id string) string {
	return filepath.Join(h.RT.Root, hardenedMarker, id)
}

// isHardened reports whether a server runs hardened. The mark is kept
// outside the server's folder, where the server cannot remove it.
func (h *LocalHost) isHardened(id string) bool {
	if !ValidHostID(id) {
		return false
	}
	_, err := os.Stat(h.hardenedPath(id))
	return err == nil
}

func (h *LocalHost) markHardened(id string, on bool) {
	if !ValidHostID(id) {
		return
	}
	if !on {
		_ = os.Remove(h.hardenedPath(id))
		return
	}
	if err := os.MkdirAll(filepath.Dir(h.hardenedPath(id)), 0o700); err == nil {
		_ = os.WriteFile(h.hardenedPath(id), nil, 0o600)
	}
}

// chownFn changes one entry's owner relative to an open directory, never
// following a symlink (tests replace it).
var chownFn = func(dirfd int, name string, uid, gid int) error {
	return unix.Fchownat(dirfd, name, uid, gid, unix.AT_SYMLINK_NOFOLLOW)
}

// claim gives a hardened server's whole folder to HostedUID, so files the
// agent wrote as root (install, uploads, restores) stay usable by it.
func (h *LocalHost) claim(id string) {
	if !h.isHardened(id) {
		return
	}
	dir, err := h.serverDir(id)
	if err != nil {
		return
	}
	if err := ClaimTree(dir, HostedUID, HostedGID); err != nil {
		log.Printf("game server %s: give its folder to the server user: %v", id, err)
	}
}

// ClaimTree changes the owner of root and everything under it to uid:gid.
// It walks with directory descriptors (openat with O_NOFOLLOW, fchownat
// with AT_SYMLINK_NOFOLLOW), so a symlink or a directory swapped for one
// while it runs is never followed: the owner of the link itself changes,
// never what it points at. That matters because the folder's owner is
// untrusted and the agent runs as root.
func ClaimTree(root string, uid, gid int) error {
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := unix.Fchown(fd, uid, gid); err != nil {
		return err
	}
	return claimDir(fd, uid, gid, 0)
}

func claimDir(dfd, uid, gid, depth int) error {
	if depth > 64 {
		return fmt.Errorf("folders nested too deep")
	}
	dup, err := unix.Dup(dfd)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(dup), "dir")
	names, err := f.Readdirnames(-1)
	f.Close()
	if err != nil {
		return err
	}
	var firstErr error
	for _, name := range names {
		if name == "." || name == ".." || strings.Contains(name, "/") {
			continue
		}
		var st unix.Stat_t
		if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			continue
		}
		if int(st.Uid) != uid || int(st.Gid) != gid {
			if err := chownFn(dfd, name, uid, gid); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			continue
		}
		cfd, err := unix.Openat(dfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			continue // replaced by a symlink meanwhile: not followed
		}
		if err := claimDir(cfd, uid, gid, depth+1); err != nil && firstErr == nil {
			firstErr = err
		}
		unix.Close(cfd)
	}
	return firstErr
}

// EnsureHostedNetwork creates the hardened servers' network if missing:
// its own bridge, with traffic between its containers off.
func (r *Runtime) EnsureHostedNetwork(ctx context.Context) error {
	if _, err := r.run(ctx, r.dockerBin(), "network", "inspect", HostedNetwork); err == nil {
		return nil
	}
	out, err := r.run(ctx, r.dockerBin(), "network", "create", "--driver", "bridge",
		"-o", "com.docker.network.bridge.name="+HostedBridge,
		"-o", "com.docker.network.bridge.enable_icc=false",
		HostedNetwork)
	if err != nil {
		return fmt.Errorf("create the hosted servers' network: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
