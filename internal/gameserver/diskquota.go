package gameserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/no-dal/ndl-ce/internal/storage"
)

// HostedOps are the extra host operations hosted (integration-managed)
// servers need: a hard disk limit on the data folder, live CPU and memory
// limit changes, measured usage, and the size of the data filesystem. Hosts
// that cannot do these do not implement it, and callers that need them
// refuse instead of pretending.
type HostedOps interface {
	// SetDiskLimit creates the limit for a new, empty folder, or changes an
	// existing one. live says the server may be running: growing then works
	// in place and shrinking is refused.
	SetDiskLimit(ctx context.Context, id string, bytes int64, live bool) error
	DiskUsage(ctx context.Context, id string) (storage.SizedDirUsage, error)
	// UpdateLimits changes a running server's CPU and memory limits in
	// place. It fails when the server is not running.
	UpdateLimits(ctx context.Context, id string, cpus int, memoryBytes int64, noSwap bool) error
	// Usage measures a running server's CPU and memory now.
	Usage(ctx context.Context, id string) (ServerUsage, error)
	// DataFS is the size and use of the filesystem server data lives on.
	DataFS(ctx context.Context) (FSTotals, error)
	// PurgeBackups removes a destroyed server's backup folder, archives
	// and backup settings included.
	PurgeBackups(ctx context.Context, id string) error
}

// ServerUsage is measured, never estimated.
type ServerUsage struct {
	Running     bool    `json:"running"`
	CPUPercent  float64 `json:"cpu_percent"`
	MemoryBytes int64   `json:"memory_bytes"`
	MemoryLimit int64   `json:"memory_limit_bytes"`
}

// FSTotals is a filesystem's size and what is used of it (counting the
// blocks only root may use as used, so free space is never overstated).
type FSTotals struct {
	TotalBytes int64 `json:"total_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
}

var _ HostedOps = (*LocalHost)(nil)

// quotaDir is the sized-folder helper; tests replace Run.
func (h *LocalHost) quotaDir() storage.Directory {
	if h.Quota != nil {
		return *h.Quota
	}
	return storage.Directory{Run: storage.LiveRun}
}

func (h *LocalHost) SetDiskLimit(ctx context.Context, id string, bytes int64, live bool) error {
	dir, err := h.serverDir(id)
	if err != nil {
		return err
	}
	d := h.quotaDir()
	if !storage.HasSizedDir(dir) {
		return d.EnsureSizedDir(ctx, dir, bytes)
	}
	if err := d.MountSizedDir(ctx, dir); err != nil {
		return err
	}
	return d.ResizeSizedDir(ctx, dir, bytes, live)
}

func (h *LocalHost) DiskUsage(_ context.Context, id string) (storage.SizedDirUsage, error) {
	dir, err := h.serverDir(id)
	if err != nil {
		return storage.SizedDirUsage{}, err
	}
	return h.quotaDir().SizedDirUsageOf(dir)
}

// mountQuota mounts a limited folder before anything uses it. A server must
// never start on the bare folder under its image: it would write past its
// limit and the data would vanish once the image is mounted again.
func (h *LocalHost) mountQuota(ctx context.Context, id string) error {
	dir, err := h.serverDir(id)
	if err != nil {
		return err
	}
	if !storage.HasSizedDir(dir) {
		return nil
	}
	if err := h.quotaDir().MountSizedDir(ctx, dir); err != nil {
		return fmt.Errorf("mount the server's disk: %w", err)
	}
	return nil
}

func (h *LocalHost) releaseQuota(ctx context.Context, id string) error {
	dir, err := h.serverDir(id)
	if err != nil {
		return err
	}
	return h.quotaDir().ReleaseSizedDir(ctx, dir)
}

func (h *LocalHost) UpdateLimits(ctx context.Context, id string, cpus int, memoryBytes int64, noSwap bool) error {
	if !ValidHostID(id) {
		return fmt.Errorf("game server id is invalid")
	}
	return h.RT.UpdateLimits(ctx, id, cpus, memoryBytes, noSwap)
}

func (h *LocalHost) Usage(ctx context.Context, id string) (ServerUsage, error) {
	if !ValidHostID(id) {
		return ServerUsage{}, fmt.Errorf("game server id is invalid")
	}
	return h.RT.ServerUsage(ctx, id)
}

func (h *LocalHost) DataFS(_ context.Context) (FSTotals, error) {
	dir := filepath.Join(h.RT.Root, "gameservers")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return FSTotals{}, err
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return FSTotals{}, err
	}
	bs := int64(st.Bsize)
	total := int64(st.Blocks) * bs
	return FSTotals{TotalBytes: total, UsedBytes: total - int64(st.Bavail)*bs}, nil
}

// UpdateLimits changes a running container's CPU and memory limits.
func (r *Runtime) UpdateLimits(ctx context.Context, id string, cpus int, memoryBytes int64, noSwap bool) error {
	if !r.Running(ctx, id) {
		return fmt.Errorf("the server is not running")
	}
	args := []string{"update"}
	if cpus > 0 {
		args = append(args, "--cpus", strconv.Itoa(cpus))
	}
	if memoryBytes > 0 {
		args = append(args, "--memory", strconv.FormatInt(memoryBytes, 10))
		swap := int64(-1)
		if noSwap {
			swap = memoryBytes
		}
		args = append(args, "--memory-swap", strconv.FormatInt(swap, 10))
	}
	args = append(args, containerName(id))
	if out, err := r.run(ctx, r.dockerBin(), args...); err != nil {
		return fmt.Errorf("docker update: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ServerUsage samples a running server with docker stats.
func (r *Runtime) ServerUsage(ctx context.Context, id string) (ServerUsage, error) {
	if !r.Running(ctx, id) {
		return ServerUsage{}, nil
	}
	out, err := r.run(ctx, r.dockerBin(), "stats", "--no-stream", "--format", "{{.CPUPerc}}|{{.MemUsage}}", containerName(id))
	if err != nil {
		return ServerUsage{Running: true}, fmt.Errorf("docker stats: %w", err)
	}
	u := ServerUsage{Running: true}
	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	if len(parts) != 2 {
		return u, fmt.Errorf("docker stats returned %q", strings.TrimSpace(string(out)))
	}
	u.CPUPercent, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(parts[0]), "%"), 64)
	if mem := strings.Split(parts[1], "/"); len(mem) == 2 {
		u.MemoryBytes = parseDockerSize(mem[0])
		u.MemoryLimit = parseDockerSize(mem[1])
	}
	return u, nil
}

func (h *LocalHost) PurgeBackups(_ context.Context, id string) error {
	if !ValidHostID(id) {
		return fmt.Errorf("game server id is invalid")
	}
	return os.RemoveAll(filepath.Join(h.RT.Root, "game-backups", id))
}
