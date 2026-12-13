package agentrpc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/no-dal/ndl-ce/internal/claudeagent"
	"github.com/no-dal/ndl-ce/internal/lxc"
)

// Claude Agent connections: container folders found on the host for the
// agent's container to mount, the filter filesystem binary, and commands
// run in granted containers.

func (h *Handler) claudeConn(ctx context.Context, action string, req claudeagent.Request) (any, error) {
	g := h.claudeGuest(req.WorkloadID)
	id := ""
	if req.Conn != nil {
		id = req.Conn.ID
		if err := claudeagent.ValidConnID(id); err != nil {
			return nil, err
		}
	} else if action != "ct-resolve" && action != "ct-exec" {
		return nil, errors.New("conn is required")
	}
	switch action {
	case "conn-setup":
		c, err := claudeagent.NormalizeConnection(*req.Conn)
		if err != nil {
			return nil, err
		}
		if err := h.pushClaudeFS(ctx, req.WorkloadID); err != nil {
			return nil, err
		}
		if err := g.ConnSetup(ctx, c); err != nil {
			return nil, err
		}
		return g.ConnStatus(ctx, c), nil
	case "conn-apply":
		c, err := claudeagent.NormalizeConnection(*req.Conn)
		if err != nil {
			return nil, err
		}
		if err := h.pushClaudeFS(ctx, req.WorkloadID); err != nil {
			return nil, err
		}
		if err := g.ConnApply(ctx, c, req.APIURL, req.APIToken); err != nil {
			return nil, err
		}
		return g.ConnStatus(ctx, c), nil
	case "conn-token":
		return nil, g.ConnToken(ctx, id, req.APIURL, req.APIToken)
	case "conn-status":
		return g.ConnStatus(ctx, *req.Conn), nil
	case "conn-login-start":
		info, err := g.ConnLoginStart(ctx, *req.Conn)
		if err != nil {
			return nil, err
		}
		st := g.ConnStatus(ctx, *req.Conn)
		st.LoginURL, st.LoginUserCode, st.LoginPaste = info.URL, info.UserCode, info.Paste
		return st, nil
	case "conn-login-code":
		return g.ConnLoginCode(ctx, *req.Conn, req.Code)
	case "conn-logout":
		if err := g.ConnLogout(ctx, *req.Conn); err != nil {
			return nil, err
		}
		return g.ConnStatus(ctx, *req.Conn), nil
	case "conn-restart":
		if err := g.ConnRestart(ctx, *req.Conn); err != nil {
			return nil, err
		}
		return g.ConnStatus(ctx, *req.Conn), nil
	case "conn-pair":
		if req.Conn.Provider != claudeagent.ProviderCodex {
			return nil, errors.New("only Codex connections are paired with a code")
		}
		return g.ConnPair(ctx, id)
	case "conn-remove":
		return nil, g.ConnRemove(ctx, id)
	case "ct-resolve":
		return h.resolveCTSources(req.WorkloadID, req.Sources)
	case "ct-exec":
		if req.Exec == nil {
			return nil, errors.New("exec is required")
		}
		return h.execInContainer(ctx, req.WorkloadID, *req.Exec)
	}
	return nil, fmt.Errorf("claude agent action %q is not supported", action)
}

// idmapOf is a container's uid and gid maps as LXC applies them.
func idmapOf(spec lxc.Spec) string {
	u, g := strings.Join(strings.Fields(spec.UIDMap), " "), strings.Join(strings.Fields(spec.GIDMap), " ")
	if u == "" {
		u = lxc.DefaultUIDMap
	}
	if g == "" {
		g = lxc.DefaultGIDMap
	}
	return u + "|" + g
}

// grantableCT loads a container the agent's container may be given: a
// different, unprivileged system container on this node whose users are
// the agent container's users, so its root may read and write the files
// as their owner.
func (h *Handler) grantableCT(agentID, ctID string) (lxc.Spec, error) {
	if strings.TrimSpace(ctID) == "" || ctID == agentID {
		return lxc.Spec{}, errors.New("choose another container than the agent's own")
	}
	agent, err := h.Workloads.LastApplied(agentID)
	if err != nil {
		return lxc.Spec{}, errors.New("the agent container is not on this node")
	}
	ct, err := h.Workloads.LastApplied(ctID)
	if err != nil {
		return lxc.Spec{}, errors.New("that container is not on the agent's node")
	}
	if ct.Spec.Privileged {
		return lxc.Spec{}, errors.New("privileged containers cannot be shared with the agent")
	}
	if idmapOf(ct.Spec) != idmapOf(agent.Spec) {
		return lxc.Spec{}, errors.New("that container maps its users differently from the agent's container, so the agent could not use its files as their owner")
	}
	return ct.Spec, nil
}

// resolveCTSources finds each container folder on the host, and the mounts
// the container has inside it.
func (h *Handler) resolveCTSources(agentID string, sources []claudeagent.CTSource) ([]claudeagent.CTMount, error) {
	out := []claudeagent.CTMount{}
	for _, s := range sources {
		spec, err := h.grantableCT(agentID, s.ContainerID)
		if err != nil {
			return nil, err
		}
		folder, err := claudeagent.CleanCTFolder(s.Folder)
		if err != nil {
			return nil, err
		}
		root := strings.TrimPrefix(spec.RootfsPath, "dir:")
		real, err := resolveInRoot(root, strings.TrimPrefix(folder, "/"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", folder, err)
		}
		if strings.ContainsAny(real, " \t\n\r\x00\\,=#:") {
			return nil, fmt.Errorf("%s has a character a mount cannot use", folder)
		}
		out = append(out, claudeagent.CTMount{ContainerID: s.ContainerID, Folder: folder, Source: real})
		base := path.Join("/", strings.TrimPrefix(folder, "/"))
		for _, m := range spec.Mounts {
			t := path.Clean(m.Target)
			rel := strings.TrimPrefix(t, strings.TrimSuffix(base, "/")+"/")
			if rel == t || rel == "" {
				continue
			}
			out = append(out, claudeagent.CTMount{ContainerID: s.ContainerID, Folder: folder, Sub: rel, Source: m.Source})
		}
	}
	return out, nil
}

// resolveInRoot resolves rel inside a container's root folder the way the
// container sees it: an absolute link leads back to the container's root,
// never to the host's, and .. stops at the root.
func resolveInRoot(root, rel string) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errors.New("the container's files are not on this node")
	}
	cur := root
	parts := strings.Split(rel, "/")
	links := 0
	for len(parts) > 0 {
		p := parts[0]
		parts = parts[1:]
		switch p {
		case "", ".":
			continue
		case "..":
			if cur != root {
				cur = filepath.Dir(cur)
			}
			continue
		}
		next := filepath.Join(cur, p)
		fi, err := os.Lstat(next)
		if err != nil {
			return "", errors.New("the folder does not exist in the container")
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if links++; links > 40 {
				return "", errors.New("too many links")
			}
			t, err := os.Readlink(next)
			if err != nil {
				return "", err
			}
			if strings.HasPrefix(t, "/") {
				cur = root
			}
			parts = append(strings.Split(t, "/"), parts...)
			continue
		}
		cur = next
	}
	if cur != root && !strings.HasPrefix(cur, root+string(os.PathSeparator)) {
		return "", errors.New("the folder leads outside the container")
	}
	st, err := os.Stat(cur)
	if err != nil || !st.IsDir() {
		return "", errors.New("it is not a folder")
	}
	return cur, nil
}

var claudeFSMu sync.Mutex

// pushClaudeFS puts this agent's binary in the agent's container to run
// the filter filesystem, when the copy there differs.
func (h *Handler) pushClaudeFS(ctx context.Context, agentID string) error {
	claudeFSMu.Lock()
	defer claudeFSMu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	f, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return err
	}
	want := hex.EncodeToString(sum.Sum(nil))
	have, _ := h.Workloads.GuestCommand(ctx, agentID, "sha256sum", claudeagent.FSBinary)
	if strings.HasPrefix(strings.TrimSpace(string(have)), want) {
		return nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var out bytes.Buffer
	if err := h.Workloads.GuestStream(ctx, agentID, f, &out, "sh", "-c",
		`set -e; mkdir -p "$(dirname "$1")"; cat > "$1.new"; chmod 0755 "$1.new"; mv "$1.new" "$1"`, "sh", claudeagent.FSBinary); err != nil {
		return fmt.Errorf("copying the filter filesystem into the agent's container failed: %v: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// execOutput keeps the last max bytes written to it.
type execOutput struct {
	mu        sync.Mutex
	buf       []byte
	max       int
	truncated bool
}

func (t *execOutput) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append([]byte{}, t.buf[len(t.buf)-t.max:]...)
		t.truncated = true
	}
	return len(p), nil
}

const execScript = `export HOME=/root
cd "$1" 2>/dev/null || cd /
if command -v bash >/dev/null 2>&1; then exec bash -c "$2"; fi
exec sh -c "$2"`

// execInContainer runs one command in a granted container as root, with
// no input, and returns the end of its output and its exit code.
func (h *Handler) execInContainer(ctx context.Context, agentID string, req claudeagent.ExecRequest) (claudeagent.ExecResult, error) {
	if _, err := h.grantableCT(agentID, req.ContainerID); err != nil {
		return claudeagent.ExecResult{}, err
	}
	if strings.TrimSpace(req.Command) == "" {
		return claudeagent.ExecResult{}, errors.New("command is required")
	}
	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 300
	}
	if timeout > claudeagent.ExecMaxTimeout {
		timeout = claudeagent.ExecMaxTimeout
	}
	cwd := req.Cwd
	if cwd == "" || !strings.HasPrefix(cwd, "/") {
		cwd = "/"
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	out := &execOutput{max: claudeagent.ExecMaxOutput}
	err := h.Workloads.GuestStream(cctx, req.ContainerID, strings.NewReader(""), out, "/bin/sh", "-c", execScript, "sh", cwd, req.Command)
	res := claudeagent.ExecResult{Output: string(out.buf), Truncated: out.truncated}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case cctx.Err() == context.DeadlineExceeded:
		res.TimedOut, res.ExitCode = true, 124
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode()
	default:
		return res, fmt.Errorf("running the command failed: %v", err)
	}
	return res, nil
}
