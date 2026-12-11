package gameserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Runner executes typed argv. Tests replace it.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Runtime starts and stops game-server containers.
type Runtime struct {
	Root        string
	Docker      string
	DockerHost  string
	NetworkMode string
	Run         Runner
	Now         func() time.Time
	// OnProgress, when set, receives install phase changes so the API can
	// persist them for the UI.
	OnProgress func(id, phase, message string)
	// CodeholdCLIURL is where the ch binary is downloaded from and its
	// SHA-256, or "" when the release cannot be looked up (codehold_cli.go).
	CodeholdCLIURL func(ctx context.Context) (url, sha256 string)
	// HostCH is the host's own ch, passed through when nothing is downloaded.
	HostCH  string
	chMu    sync.Mutex
	mu      sync.Mutex
	logs    map[string][]string
	input   map[string][]string
	imageMu sync.Mutex
}

func NewRuntime(root string) *Runtime {
	docker := strings.TrimSpace(os.Getenv("NDL_GS_DOCKER"))
	if docker == "" {
		docker = "/usr/bin/docker"
	}
	net := strings.TrimSpace(os.Getenv("NDL_GS_NETWORK"))
	if net == "" {
		net = "bridge"
	}
	return &Runtime{
		Root:        root,
		Docker:      docker,
		DockerHost:  strings.TrimSpace(os.Getenv("DOCKER_HOST")),
		NetworkMode: net,
		Now:         func() time.Time { return time.Now().UTC() },
		logs:        map[string][]string{},
		input:       map[string][]string{},
	}
}

func (r *Runtime) dockerBin() string {
	if strings.TrimSpace(r.Docker) != "" {
		return r.Docker
	}
	return "/usr/bin/docker"
}

// ErrNoDocker means the Docker Engine game servers run in is not installed.
var ErrNoDocker = errors.New("docker engine is not installed on this host")

// Ready reports whether game servers can run here: the Docker CLI exists
// and its daemon answers. Checked before a server is created or started, so
// a missing Docker is a clear message instead of a failed install.
func (r *Runtime) Ready(ctx context.Context) error {
	if r.Run == nil {
		if _, err := os.Stat(r.dockerBin()); err != nil {
			return ErrNoDocker
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := r.run(ctx, r.dockerBin(), "version", "--format", "{{.Server.Version}}")
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("docker engine is not running: %s", clip(msg, 300))
	}
	return nil
}

func (r *Runtime) networkMode() string {
	mode := strings.TrimSpace(r.NetworkMode)
	if mode == "" {
		return "bridge"
	}
	return mode
}

func (r *Runtime) networkArgs() []string {
	return networkArgsFor(r.networkMode())
}

func (r *Runtime) specNetworkMode(spec RunSpec) string {
	switch mode := strings.TrimSpace(spec.NetworkMode); mode {
	case "bridge", "host":
		return mode
	}
	return r.networkMode()
}

func networkArgsFor(mode string) []string {
	args := []string{"--network", mode}
	if mode != "host" {
		args = append(args, "--dns", "1.1.1.1", "--dns", "8.8.8.8")
	}
	return args
}

func (r *Runtime) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.runWithEnv(ctx, nil, name, args...)
}

// runWithEnv runs a command with extra NAME=value pairs in its environment.
func (r *Runtime) runWithEnv(ctx context.Context, extra []string, name string, args ...string) ([]byte, error) {
	if r.Run != nil {
		return r.Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if host := strings.TrimSpace(r.DockerHost); host != "" {
		cmd.Env = append(os.Environ(), "DOCKER_HOST="+host)
	}
	if len(extra) > 0 {
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, extra...)
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.Bytes(), err
}

// DataDir is where a server's files live. A server whose disk was placed
// on another storage source has a link here to its folder there.
func (r *Runtime) DataDir(id string) string {
	p := r.dataLink(id)
	if target, err := os.Readlink(p); err == nil && filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	return p
}

// dataLink is the server's folder, or its link, under the runtime root.
func (r *Runtime) dataLink(id string) string {
	return filepath.Join(r.Root, "gameservers", id)
}

// placedData reports whether the server's folder is on another source.
func (r *Runtime) placedData(id string) bool {
	st, err := os.Lstat(r.dataLink(id))
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

func (r *Runtime) EnsureData(id string) (string, error) {
	dir := r.DataDir(id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	return dir, nil
}

func containerName(id string) string {
	return "ndl-gs-" + id
}

type RunSpec struct {
	ID      string
	Image   string
	Startup string
	Env     map[string]string
	Ports   []Port
	CPUs    int
	// CPUQuota, when set, is a CPU limit that may be a fraction (0.5 is half
	// of one core's time). It wins over CPUs.
	CPUQuota float64 `json:",omitempty"`
	// SelfHeal makes the node's own agent start the server again after a
	// reboot or crash, even while the control node is offline. It is set
	// for servers on secondary nodes with autostart on.
	SelfHeal bool `json:",omitempty"`
	// CPUClass is shared (default), priority or dedicated (cpuclass.go).
	// A dedicated server runs on CPUSet, its own cores inside the node's
	// dedicated partition DedicatedCPUs, which is set up if missing.
	CPUClass      string `json:",omitempty"`
	CPUSet        string `json:",omitempty"`
	DedicatedCPUs string `json:",omitempty"`
	// Hardened runs an untrusted (hosting integration) server: not root,
	// no capabilities, a process limit, and the isolated hosted network
	// (hardened.go). Administrators' own servers never set it.
	Hardened    bool `json:",omitempty"`
	MemoryBytes int64
	WorkDir     string
	// Dependencies are Debian packages layered onto Image before start.
	Dependencies []string
	// NetworkMode is "bridge" or "host". Empty uses the runtime default.
	NetworkMode string `json:",omitempty"`
	// TTY runs Startup on a pseudo-terminal (via script, when the image has
	// it). Servers such as srcds hold their console output in a buffer when
	// it goes to a pipe, so without one the console stays empty.
	TTY bool `json:",omitempty"`
	// WorkshopSync asks the agent to mount the server's live Workshop sync
	// packs folder read-only.
	WorkshopSync bool `json:",omitempty"`
	// ReadOnly mounts host folders the server may read but never change,
	// at paths relative to its working folder. Set only by the agent itself,
	// never sent over the wire.
	ReadOnly []ReadOnlyMount `json:"-"`
	// Networks are extra private networks the server joins (its own
	// database's). Set by the agent itself, never by the caller.
	Networks []string `json:"-"`
	// Mounts are extra host folders at absolute paths (its database's
	// socket folder). Set by the agent itself, never by the caller.
	Mounts []BindMount `json:"-"`
	// NoSwap caps memory plus swap at MemoryBytes, so the server cannot
	// use swap beyond the RAM it was sold. Hosted servers set it.
	NoSwap bool `json:",omitempty"`
}

// ReadOnlyMount is a host folder shown read-only inside a game server.
type ReadOnlyMount struct {
	Host string
	Rel  string
}

// ttyWrapper runs $NDL_START on a pseudo-terminal when script is present,
// else straight. Console input still reaches it: script forwards its stdin.
const ttyWrapper = `if command -v script >/dev/null 2>&1; then exec script -qfec "$NDL_START" /dev/null; fi; exec /bin/sh -c "$NDL_START"`

func (r *Runtime) Start(ctx context.Context, spec RunSpec) (string, error) {
	dir, err := r.EnsureData(spec.ID)
	if err != nil {
		return "", err
	}
	_ = r.Stop(ctx, spec.ID)
	image, note := javaImageFor(spec.Image, dir, spec.Env)
	if note != "" {
		r.appendLog(spec.ID, note)
	}
	if len(spec.Dependencies) > 0 {
		built, err := r.EnsureRuntimeImage(ctx, image, spec.Dependencies)
		if err != nil {
			return "", fmt.Errorf("runtime dependencies failed: %w", err)
		}
		image = built
	}
	workdir := firstNonEmpty(spec.WorkDir, "/home/container")
	// -i keeps stdin open so console commands and graceful stop commands
	// written to /proc/1/fd/0 reach the server process.
	args := []string{
		"run", "-d", "-i", "--name", containerName(spec.ID),
		"--workdir", workdir,
		"-v", dir + ":" + workdir,
	}
	netMode := r.specNetworkMode(spec)
	if spec.Hardened {
		// Never the host's network, always the isolated one.
		netMode = HostedNetwork
		if err := r.EnsureHostedNetwork(ctx); err != nil {
			return "", err
		}
	}
	args = append(args, networkArgsFor(netMode)...)
	args = append(args,
		"--security-opt", "no-new-privileges",
		"--read-only=false",
	)
	if spec.Hardened {
		args = append(args, hardenedArgs()...)
	} else if ch := r.codeholdCLI(ctx); ch != "" {
		args = append(args, "-v", ch+":"+chContainerPath+":ro")
	}
	for _, m := range spec.ReadOnly {
		rel, err := cleanArchiveRel(m.Rel)
		if err != nil || strings.ContainsAny(m.Host+rel, ",\n") {
			return "", fmt.Errorf("read-only mount %q is not a safe path", m.Rel)
		}
		args = append(args, "--mount", "type=bind,src="+m.Host+",dst="+path.Join(workdir, rel)+",readonly")
	}
	for _, m := range spec.Mounts {
		if strings.ContainsAny(m.Host+m.Target, ",\n") || !strings.HasPrefix(m.Target, "/") {
			return "", fmt.Errorf("mount %q is not a safe path", m.Target)
		}
		mount := "type=bind,src=" + m.Host + ",dst=" + m.Target
		if m.ReadOnly {
			mount += ",readonly"
		}
		args = append(args, "--mount", mount)
	}
	if spec.MemoryBytes > 0 {
		args = append(args, "--memory", strconv.FormatInt(spec.MemoryBytes, 10))
		if spec.NoSwap {
			args = append(args, "--memory-swap", strconv.FormatInt(spec.MemoryBytes, 10))
		}
	}
	switch spec.CPUClass {
	case CPUDedicated:
		// Pinned to its own cores in the exclusive partition; no ceiling is
		// needed, nothing else can run there.
		if strings.TrimSpace(spec.CPUSet) == "" {
			return "", errors.New("a dedicated server needs its assigned cores")
		}
		args = append(args, "--cgroup-parent", DedicatedSlice, "--cpuset-cpus", spec.CPUSet)
	case CPUPriority:
		args = append(args, "--cgroup-parent", PrioritySlice)
	}
	if spec.CPUClass != CPUDedicated {
		if spec.CPUQuota > 0 {
			args = append(args, "--cpus", strconv.FormatFloat(spec.CPUQuota, 'f', -1, 64))
		} else if spec.CPUs > 0 {
			args = append(args, "--cpus", strconv.Itoa(spec.CPUs))
		}
	}
	if netMode != "host" {
		for _, p := range spec.Ports {
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			host := p.HostPort
			if host == 0 {
				host = p.ContainerPort
			}
			args = append(args, "-p", fmt.Sprintf("%d:%d/%s", host, p.ContainerPort, proto))
		}
	}
	if _, ok := spec.Env["HOME"]; !ok {
		// Game servers keep per-user state (Steam client libraries, Klei
		// clusters, Unity prefs) under $HOME, so it must be the persistent
		// server folder rather than the image's ephemeral /root.
		args = append(args, "-e", "HOME="+workdir)
	}
	envFlags, secretEnv := envArgs(spec.Env)
	args = append(args, envFlags...)
	switch {
	case strings.TrimSpace(spec.Startup) != "" && spec.TTY:
		args = append(args, "-e", "SHELL=/bin/sh", "-e", "NDL_START="+spec.Startup, "--entrypoint", "/bin/sh")
		args = append(args, image, "-c", ttyWrapper)
	case strings.TrimSpace(spec.Startup) != "":
		args = append(args, "--entrypoint", "/bin/sh")
		args = append(args, image, "-c", spec.Startup)
	default:
		args = append(args, image)
	}
	if len(spec.Networks) > 0 && netMode != "host" {
		// Docker cannot join its default network and a private one in
		// one run, so create the container, connect it, then start it:
		// the database is reachable from the server's first moment.
		args[0], args[1] = "create", "-i"
		args = append(args[:2], args[3:]...)
	}
	out, err := r.runWithEnv(ctx, secretEnv, r.dockerBin(), args...)
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(out)+" "+err.Error()))
	}
	id := strings.TrimSpace(string(out))
	if len(spec.Networks) > 0 && netMode != "host" {
		for _, n := range spec.Networks {
			if _, err := r.run(ctx, r.dockerBin(), "network", "connect", n, containerName(spec.ID)); err != nil {
				r.appendLog(spec.ID, "could not join network "+n+": "+err.Error())
			}
		}
		if out, err := r.run(ctx, r.dockerBin(), "start", containerName(spec.ID)); err != nil {
			return "", fmt.Errorf("%s", strings.TrimSpace(string(out)+" "+err.Error()))
		}
	}
	r.appendLog(spec.ID, "container started "+id)
	return id, nil
}

func (r *Runtime) Stop(ctx context.Context, id string) error {
	_, _ = r.run(ctx, r.dockerBin(), "stop", "-t", "15", containerName(id))
	_, _ = r.run(ctx, r.dockerBin(), "rm", "-f", containerName(id))
	return nil
}

// StopGraceful asks the server to shut down the way the game expects, then
// falls back to docker stop. stopCmd "^C" sends SIGINT, "^\\" SIGQUIT,
// "SIGTERM" or "" goes straight to docker stop, anything else is typed into
// the console. The wait is bounded by timeout.
func (r *Runtime) StopGraceful(ctx context.Context, id, stopCmd string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if !r.Running(ctx, id) {
		return r.Stop(ctx, id)
	}
	stopCmd = strings.TrimSpace(stopCmd)
	switch stopCmd {
	case "", "SIGTERM":
	case "^C", "SIGINT":
		_, _ = r.run(ctx, r.dockerBin(), "kill", "-s", "SIGINT", containerName(id))
	case "^\\", "SIGQUIT":
		_, _ = r.run(ctx, r.dockerBin(), "kill", "-s", "SIGQUIT", containerName(id))
	default:
		_ = r.Send(ctx, id, stopCmd)
	}
	if stopCmd != "" && stopCmd != "SIGTERM" {
		// docker wait returns as soon as the server exits; the context
		// bounds how long a server may take to save before docker stop.
		waitCtx, cancel := context.WithTimeout(ctx, timeout)
		_, _ = r.run(waitCtx, r.dockerBin(), "wait", containerName(id))
		cancel()
	}
	r.appendLog(id, "stopped with "+firstNonEmpty(stopCmd, "SIGTERM"))
	return r.Stop(ctx, id)
}

func (r *Runtime) Kill(ctx context.Context, id string) error {
	_, _ = r.run(ctx, r.dockerBin(), "kill", containerName(id))
	_, _ = r.run(ctx, r.dockerBin(), "rm", "-f", containerName(id))
	return nil
}

func (r *Runtime) Logs(ctx context.Context, id string, tail int) (string, error) {
	if tail <= 0 {
		tail = 200
	}
	out, err := r.run(ctx, r.dockerBin(), "logs", "--tail", strconv.Itoa(tail), containerName(id))
	if err != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		return strings.Join(r.logs[id], "\n"), nil
	}
	// A server on a pseudo-terminal ends its lines with CR LF.
	return strings.ReplaceAll(string(out), "\r\n", "\n"), nil
}

func (r *Runtime) Send(ctx context.Context, id, line string) error {
	r.mu.Lock()
	r.input[id] = append(r.input[id], line)
	r.mu.Unlock()
	_, err := r.run(ctx, r.dockerBin(), "exec", "-i", containerName(id), "/bin/sh", "-c", "printf '%s\\n' \"$1\" > /proc/1/fd/0", "--", line)
	if err != nil {
		r.appendLog(id, "> "+line)
		return nil
	}
	return nil
}

func (r *Runtime) Running(ctx context.Context, id string) bool {
	out, err := r.run(ctx, r.dockerBin(), "inspect", "-f", "{{.State.Running}}", containerName(id))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "true"
}

func (r *Runtime) progress(id, phase, msg string) {
	r.appendLog(id, "["+phase+"] "+msg)
	if r.OnProgress != nil {
		r.OnProgress(id, phase, msg)
	}
}

// LogTail returns the buffered install/runtime log lines for a server.
func (r *Runtime) LogTail(id string, max int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	lines := r.logs[id]
	if max > 0 && len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return strings.Join(lines, "\n")
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *Runtime) appendLog(id, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs[id] = append(r.logs[id], line)
	if len(r.logs[id]) > 500 {
		r.logs[id] = r.logs[id][len(r.logs[id])-500:]
	}
}

func (r *Runtime) Available(ctx context.Context) error {
	out, err := r.run(ctx, r.dockerBin(), "info")
	if err != nil {
		msg := strings.TrimSpace(string(out) + " " + err.Error())
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// envArgs turns a server's settings into docker run -e flags. A secret
// (a GSLT, a password, a licence key) is passed as a bare -e NAME and its
// value through the docker client's environment, so it never shows on a
// command line where any user of the host could read it with ps.
func envArgs(env map[string]string) (flags, secret []string) {
	for _, k := range sortedKeys(env) {
		v := env[k]
		if strings.TrimSpace(v) != "" && (looksSecretName(k) || looksSecretValue(v)) {
			flags = append(flags, "-e", k)
			secret = append(secret, k+"="+v)
			continue
		}
		flags = append(flags, "-e", k+"="+v)
	}
	return flags, secret
}

// BindMount is a host folder at an absolute path in a container.
type BindMount struct {
	Host     string
	Target   string
	ReadOnly bool
}

// HasReadOnlyMount reports whether the running server has a read-only mount
// at rel under its working folder.
func (r *Runtime) HasReadOnlyMount(ctx context.Context, id, workdir, rel string) bool {
	out, err := r.run(ctx, r.dockerBin(), "inspect", "-f", "{{range .Mounts}}{{.Destination}}|{{.RW}}\n{{end}}", containerName(id))
	if err != nil {
		return false
	}
	want := path.Join(firstNonEmpty(workdir, "/home/container"), rel) + "|false"
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}
