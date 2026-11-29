//go:build linux

package claudeagent

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

// hidefs is the filter filesystem a connection's container folders are
// served through. It passes everything through to the real folder as the
// agent container's root (so the connection may read and write every file,
// whoever owns it), except names HiddenName hides: those cannot be looked
// up, listed, created, linked or renamed to or from. The connection's user
// never sees the real folder; it is mounted where only root can reach it.

type hideNode struct {
	fs.LoopbackNode
}

func newHideNode(rd *fs.LoopbackRoot, _ *fs.Inode, _ string, _ *syscall.Stat_t) fs.InodeEmbedder {
	return &hideNode{LoopbackNode: fs.LoopbackNode{RootData: rd}}
}

func (n *hideNode) realPath(name string) string {
	return filepath.Join(n.RootData.Path, n.Path(n.RootData.RootNode.EmbeddedInode()), name)
}

// inheritOwner gives a new file its folder's owner. The loopback would
// give it the caller's id, which means nothing in the container the folder
// belongs to.
func (n *hideNode) inheritOwner(name string) {
	var st syscall.Stat_t
	if syscall.Lstat(n.realPath(""), &st) == nil {
		_ = syscall.Lchown(n.realPath(name), int(st.Uid), int(st.Gid))
	}
}

func (n *hideNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if HiddenName(name) {
		return nil, syscall.ENOENT
	}
	return n.LoopbackNode.Lookup(ctx, name, out)
}

func (n *hideNode) OpendirHandle(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	ds, errno := fs.NewLoopbackDirStream(n.realPath(""))
	if errno != 0 {
		return nil, 0, errno
	}
	return &hideDir{ds: ds}, 0, 0
}

func (n *hideNode) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	ds, errno := fs.NewLoopbackDirStream(n.realPath(""))
	if errno != 0 {
		return nil, errno
	}
	return &hideDir{ds: ds}, 0
}

func (n *hideNode) Create(ctx context.Context, name string, flags uint32, mode uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	if HiddenName(name) {
		return nil, nil, 0, syscall.EACCES
	}
	ch, fh, ff, errno := n.LoopbackNode.Create(ctx, name, flags, mode, out)
	if errno == 0 {
		n.inheritOwner(name)
	}
	return ch, fh, ff, errno
}

func (n *hideNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if HiddenName(name) {
		return nil, syscall.EACCES
	}
	ch, errno := n.LoopbackNode.Mkdir(ctx, name, mode, out)
	if errno == 0 {
		n.inheritOwner(name)
	}
	return ch, errno
}

func (n *hideNode) Mknod(ctx context.Context, name string, mode, rdev uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if HiddenName(name) {
		return nil, syscall.EACCES
	}
	ch, errno := n.LoopbackNode.Mknod(ctx, name, mode, rdev, out)
	if errno == 0 {
		n.inheritOwner(name)
	}
	return ch, errno
}

func (n *hideNode) Symlink(ctx context.Context, target, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if HiddenName(name) {
		return nil, syscall.EACCES
	}
	ch, errno := n.LoopbackNode.Symlink(ctx, target, name, out)
	if errno == 0 {
		n.inheritOwner(name)
	}
	return ch, errno
}

func (n *hideNode) Link(ctx context.Context, target fs.InodeEmbedder, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if HiddenName(name) {
		return nil, syscall.EACCES
	}
	return n.LoopbackNode.Link(ctx, target, name, out)
}

func (n *hideNode) Rename(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	// Renaming a file to a hidden name would hide it, and RENAME_EXCHANGE
	// with a hidden file would bring that file's content into view.
	if HiddenName(name) || HiddenName(newName) {
		return syscall.EACCES
	}
	return n.LoopbackNode.Rename(ctx, name, newParent, newName, flags)
}

func (n *hideNode) Unlink(ctx context.Context, name string) syscall.Errno {
	if HiddenName(name) {
		return syscall.ENOENT
	}
	return n.LoopbackNode.Unlink(ctx, name)
}

func (n *hideNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	if HiddenName(name) {
		return syscall.ENOENT
	}
	return n.LoopbackNode.Rmdir(ctx, name)
}

// hideDir lists a folder without its hidden names. It does not offer
// Lookup, so READDIRPLUS goes through hideNode.Lookup, nor Ioctl.
type hideDir struct {
	ds   fs.DirStream
	next *fuse.DirEntry
	err  syscall.Errno
}

// fill reads ahead to the next name that is not hidden.
func (d *hideDir) fill() {
	for d.next == nil && d.err == 0 && d.ds.HasNext() {
		e, errno := d.ds.Next()
		if errno != 0 {
			d.err = errno
			return
		}
		if !HiddenName(e.Name) {
			d.next = &e
		}
	}
}

func (d *hideDir) HasNext() bool {
	d.fill()
	return d.next != nil || d.err != 0
}

func (d *hideDir) Next() (fuse.DirEntry, syscall.Errno) {
	d.fill()
	if d.err != 0 {
		errno := d.err
		d.err = 0
		return fuse.DirEntry{}, errno
	}
	if d.next == nil {
		return fuse.DirEntry{}, syscall.ENOENT
	}
	e := *d.next
	d.next = nil
	return e, 0
}

func (d *hideDir) Readdirent(ctx context.Context) (*fuse.DirEntry, syscall.Errno) {
	if !d.HasNext() {
		return nil, 0
	}
	e, errno := d.Next()
	if errno != 0 {
		return nil, errno
	}
	return &e, 0
}

func (d *hideDir) Close() { d.ds.Close() }

func (d *hideDir) Seekdir(ctx context.Context, off uint64) syscall.Errno {
	d.next, d.err = nil, 0
	if s, ok := d.ds.(fs.FileSeekdirer); ok {
		return s.Seekdir(ctx, off)
	}
	return syscall.ENOTSUP
}

func (d *hideDir) Releasedir(ctx context.Context, flags uint32) {
	if r, ok := d.ds.(fs.FileReleasedirer); ok {
		r.Releasedir(ctx, flags)
		return
	}
	d.ds.Close()
}

func (d *hideDir) Fsyncdir(ctx context.Context, flags uint32) syscall.Errno {
	if f, ok := d.ds.(fs.FileFsyncdirer); ok {
		return f.Fsyncdir(ctx, flags)
	}
	return 0
}

// HideMount is one folder hidefs serves.
type HideMount struct {
	Source string `json:"source"`
	Mount  string `json:"mount"`
}

// MountHidden mounts source at mountpoint through hidefs and returns the
// server; Wait on it serves until the mount goes away.
func MountHidden(source, mountpoint string) (*fuse.Server, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(source, &st); err != nil {
		return nil, fmt.Errorf("source %s: %w", source, err)
	}
	if err := os.MkdirAll(mountpoint, 0o755); err != nil {
		return nil, err
	}
	// A server that died leaves its mount behind ("transport endpoint is
	// not connected"); take it away first.
	_ = unix.Unmount(mountpoint, unix.MNT_DETACH)
	rd := &fs.LoopbackRoot{Path: source, Dev: uint64(st.Dev), NewNode: newHideNode}
	root := newHideNode(rd, nil, "", &st)
	rd.RootNode = root
	ttl := time.Second
	return fs.Mount(mountpoint, root, &fs.Options{
		AttrTimeout:     &ttl,
		EntryTimeout:    &ttl,
		NegativeTimeout: &ttl,
		MountOptions: fuse.MountOptions{
			AllowOther:  true,
			DirectMount: true,
			FsName:      "ndl-claude-fs",
			Name:        "ndl-claude-fs",
		},
	})
}

// ServeHidden mounts every folder and serves them until one ends or the
// process is told to stop; then it unmounts them all.
func ServeHidden(mounts []HideMount, ready func()) error {
	servers := make([]*fuse.Server, 0, len(mounts))
	stop := func() {
		for _, s := range servers {
			_ = s.Unmount()
		}
	}
	for _, m := range mounts {
		s, err := MountHidden(m.Source, m.Mount)
		if err != nil {
			stop()
			return fmt.Errorf("mounting %s: %w", m.Mount, err)
		}
		servers = append(servers, s)
	}
	if ready != nil {
		ready()
	}
	done := make(chan struct{}, len(servers))
	for _, s := range servers {
		go func(s *fuse.Server) { s.Wait(); done <- struct{}{} }(s)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	select {
	case <-done:
	case <-sig:
	}
	stop()
	return nil
}
