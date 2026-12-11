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
	// cpuset, when set, pins a dedicated server to those cores instead.
	UpdateLimits(ctx context.Context, id string, cpus float64, memoryBytes int64, noSwap bool, cpuset string) error
	// Usage measures a running server's CPU and memory now.
	Usage(ctx context.Context, id string) (ServerUsage, error)
	// DataFS is the size and use of the filesystem under base, or of the
	// one server data lives on by default when base is empty.
	DataFS(ctx context.Context, base string) (FSTotals, error)
	// PlaceData puts a new server's folder under base, another storage
	// source, instead of the default data disk. Empty base does nothing.
	PlaceData(ctx context.Context, id, base string) error
	// HostMemory is the node's RAM and what each running game server uses.
	HostMemory(ctx context.Context) (HostMemory, error)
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

// HostMemory is measured, never estimated. Servers is the memory each
// running game server uses now, by server ID.
type HostMemory struct {
	TotalBytes     int64            `json:"total_bytes"`
	AvailableBytes int64            `json:"available_bytes"`
	Servers        map[string]int64 `json:"servers"`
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
		// A placed folder always has its image next to it. Without it the
		// storage is not mounted, and the server must not start on an
		// empty folder that would hide its data once it is.
		if h.RT.placedData(id) {
			return fmt.Errorf("the server's disk in %s is missing; is its storage mounted?", filepath.Dir(dir))
		}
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

func (h *LocalHost) UpdateLimits(ctx context.Context, id string, cpus float64, memoryBytes int64, noSwap bool, cpuset string) error {
	if !ValidHostID(id) {
		return fmt.Errorf("game server id is invalid")
	}
	return h.RT.UpdateLimits(ctx, id, cpus, memoryBytes, noSwap, cpuset)
}

func (h *LocalHost) Usage(ctx context.Context, id string) (ServerUsage, error) {
	if !ValidHostID(id) {
		return ServerUsage{}, fmt.Errorf("game server id is invalid")
	}
	return h.RT.ServerUsage(ctx, id)
}

func (h *LocalHost) DataFS(_ context.Context, base string) (FSTotals, error) {
	dir := filepath.Join(h.RT.Root, "gameservers")
	if base != "" {
		b, err := cleanBase(base)
		if err != nil {
			return FSTotals{}, err
		}
		dir = b
	} else if err := os.MkdirAll(dir, 0o750); err != nil {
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
func (r *Runtime) UpdateLimits(ctx context.Context, id string, cpus float64, memoryBytes int64, noSwap bool, cpuset string) error {
	if !r.Running(ctx, id) {
		return fmt.Errorf("the server is not running")
	}
	args := []string{"update"}
	if cpuset != "" {
		args = append(args, "--cpuset-cpus", cpuset)
	} else if cpus > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(cpus, 'f', -1, 64))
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

// cleanBase checks a storage source folder given by the control plane.
func cleanBase(base string) (string, error) {
	b := filepath.Clean(strings.TrimSpace(base))
	if !filepath.IsAbs(b) || b == "/" || strings.Contains(base, "..") {
		return "", fmt.Errorf("storage folder %q is not a usable absolute path", base)
	}
	return b, nil
}

func (h *LocalHost) PlaceData(_ context.Context, id, base string) error {
	if !ValidHostID(id) {
		return fmt.Errorf("game server id is invalid")
	}
	if strings.TrimSpace(base) == "" {
		return nil
	}
	b, err := cleanBase(base)
	if err != nil {
		return err
	}
	root := filepath.Join(h.RT.Root, "gameservers")
	if b == root || strings.HasPrefix(b+"/", root+"/") {
		return fmt.Errorf("storage folder %q is inside the default data folder", base)
	}
	if err := os.MkdirAll(b, 0o750); err != nil {
		return fmt.Errorf("prepare storage folder: %w", err)
	}
	target := filepath.Join(b, id)
	link := h.RT.dataLink(id)
	if cur, err := os.Readlink(link); err == nil {
		if filepath.Clean(cur) == target {
			return nil
		}
		return fmt.Errorf("the server's folder is already placed elsewhere")
	}
	if _, err := os.Lstat(link); err == nil {
		return fmt.Errorf("the server already has a folder on the default data disk")
	}
	if empty, err := dirIsEmpty(target); err != nil || !empty {
		return fmt.Errorf("the folder %s already holds data", target)
	}
	if _, err := os.Stat(target + ".img"); err == nil {
		return fmt.Errorf("a disk image for this server already exists in %s", b)
	}
	if err := os.MkdirAll(target, 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return err
	}
	return os.Symlink(target, link)
}

func dirIsEmpty(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

func (h *LocalHost) HostMemory(ctx context.Context) (HostMemory, error) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return HostMemory{}, err
	}
	out, err := parseMeminfo(string(raw))
	if err != nil {
		return HostMemory{}, err
	}
	out.Servers = map[string]int64{}
	got, err := h.RT.run(ctx, h.RT.dockerBin(), "stats", "--no-stream", "--format", "{{.Name}}|{{.MemUsage}}")
	if err != nil {
		return out, fmt.Errorf("docker stats: %w", err)
	}
	for _, line := range strings.Split(string(got), "\n") {
		name, use, ok := strings.Cut(strings.TrimSpace(line), "|")
		id, isGame := strings.CutPrefix(name, "ndl-gs-")
		if !ok || !isGame || !ValidHostID(id) {
			continue
		}
		cur, _, _ := strings.Cut(use, "/")
		out.Servers[id] = parseDockerSize(cur)
	}
	return out, nil
}

// parseMeminfo reads MemTotal and MemAvailable from /proc/meminfo.
func parseMeminfo(raw string) (HostMemory, error) {
	var out HostMemory
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			out.TotalBytes = v << 10
		case "MemAvailable:":
			out.AvailableBytes = v << 10
		}
	}
	if out.TotalBytes <= 0 || out.AvailableBytes <= 0 {
		return out, fmt.Errorf("/proc/meminfo has no MemTotal or MemAvailable")
	}
	return out, nil
}
