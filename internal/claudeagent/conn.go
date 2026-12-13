package claudeagent

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Connections are extra Remote Control connections in the agent's
// container, each a separate entry in claude.ai/code. Each runs as its own
// Linux user with its own Claude sign-in, working folder and grants, so
// one connection cannot read another's files. Their grants are system
// containers: folders of the container's filesystem, served through the
// filter filesystem (secrets hidden), and optionally a shell.

// Connection is one extra connection.
type Connection struct {
	ID string `json:"id"`
	// Provider is the assistant: claude (default), codex or antigravity.
	Provider       string           `json:"provider,omitempty"`
	Name           string           `json:"name"`
	PermissionMode string           `json:"permission_mode"`
	UID            int              `json:"uid"`
	Containers     []ContainerGrant `json:"containers"`
}

// ContainerGrant is what a connection may use of one system container.
type ContainerGrant struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Slug string `json:"slug,omitempty"`
	// Folders are paths in the container's filesystem ("root", "srv/app");
	// "/" is the whole filesystem.
	Folders []string `json:"folders"`
	// Shell lets the connection run commands in the container as root.
	Shell bool `json:"shell,omitempty"`
}

// CTSource asks the agent to find a container folder on the host.
type CTSource struct {
	ContainerID string `json:"container_id"`
	Folder      string `json:"folder"`
}

// CTMount is a container folder found on the host: the folder itself, or
// (Sub set) a mount the container has inside it.
type CTMount struct {
	ContainerID string `json:"container_id"`
	Folder      string `json:"folder"`
	Sub         string `json:"sub,omitempty"`
	Source      string `json:"source"`
}

// ExecRequest runs one command in a granted container.
type ExecRequest struct {
	ContainerID string `json:"container_id"`
	Command     string `json:"command"`
	Cwd         string `json:"cwd,omitempty"`
	TimeoutSec  int    `json:"timeout_sec,omitempty"`
}

// ExecResult is a command's output and exit code.
type ExecResult struct {
	Output    string `json:"output"`
	ExitCode  int    `json:"exit_code"`
	Truncated bool   `json:"truncated,omitempty"`
	TimedOut  bool   `json:"timed_out,omitempty"`
}

const (
	// ConnRoot holds each connection's working folder, /conn/<id>.
	ConnRoot = "/conn"
	// StageRoot is where the agent container's mounts of granted container
	// folders land. Only root can reach it; connections see the folders
	// through the filter filesystem.
	StageRoot = "/var/lib/ndl-claude/src"
	// ConnConfigRoot holds each connection's settings.
	ConnConfigRoot = ConfigDir + "/conn"
	// FirstConnUID is the first user id given to a connection.
	FirstConnUID = 1101
	// MaxConnections bounds the extra connections.
	MaxConnections = 8
	// ExecMaxTimeout bounds one command.
	ExecMaxTimeout = 30 * 60
	// ExecMaxOutput is how much output a command returns (the end of it).
	ExecMaxOutput = 256 << 10
)

var connIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)

// ValidConnID checks a connection id.
func ValidConnID(id string) error {
	if !connIDRe.MatchString(id) {
		return fmt.Errorf("connection id must be 1 to 20 lowercase letters, digits or dashes")
	}
	return nil
}

// ConnUser is the Linux user a connection runs as.
func ConnUser(id string) string { return "ca-" + id }

// ConnHome is the connection user's home.
func ConnHome(id string) string { return "/home/" + ConnUser(id) }

// ConnWorkDir is where the connection's Remote Control runs.
func ConnWorkDir(id string) string { return path.Join(ConnRoot, id) }

// ConnService is the connection's Remote Control unit.
func ConnService(id string) string { return "ndl-claude@" + id + ".service" }

// ConnFSService is the connection's filter filesystem unit.
func ConnFSService(id string) string { return "ndl-claude-fs@" + id + ".service" }

// CleanCTFolder checks a container folder: "/" for the whole filesystem,
// otherwise a relative path inside it that a mount can use.
func CleanCTFolder(p string) (string, error) {
	p = strings.TrimSpace(p)
	if strings.Trim(p, "/") == "" {
		return "/", nil
	}
	return CleanFolder(p)
}

// NormalizeContainerGrants cleans container grants: unique containers and
// slugs, clean folders, no folder inside another.
func NormalizeContainerGrants(in []ContainerGrant) ([]ContainerGrant, error) {
	out := make([]ContainerGrant, 0, len(in))
	slugs := map[string]bool{}
	ids := map[string]bool{}
	for _, g := range in {
		if strings.TrimSpace(g.ID) == "" || ids[g.ID] {
			return nil, fmt.Errorf("each container can be granted once")
		}
		ids[g.ID] = true
		g.Slug = Slug(g.Name, g.ID)
		for base, n := g.Slug, 2; slugs[g.Slug]; n++ {
			g.Slug = fmt.Sprintf("%s-%d", base, n)
		}
		slugs[g.Slug] = true
		seen := map[string]bool{}
		folders := make([]string, 0, len(g.Folders))
		for _, f := range g.Folders {
			p, err := CleanCTFolder(f)
			if err != nil {
				return nil, err
			}
			if !seen[p] {
				seen[p] = true
				folders = append(folders, p)
			}
		}
		sort.Strings(folders)
		if len(folders) > 1 && folders[0] == "/" {
			return nil, fmt.Errorf("%s: the whole filesystem is granted, so other folders cannot be granted too", g.Slug)
		}
		for i := 1; i < len(folders); i++ {
			for j := 0; j < i; j++ {
				if strings.HasPrefix(folders[i], folders[j]+"/") {
					return nil, fmt.Errorf("%s is inside %s; grant one or the other", folders[i], folders[j])
				}
			}
		}
		if len(folders) == 0 && !g.Shell {
			return nil, fmt.Errorf("%s: grant at least one folder or the shell", g.Slug)
		}
		g.Folders = folders
		out = append(out, g)
	}
	return out, nil
}

// NormalizeConnection checks a connection and cleans its grants.
func NormalizeConnection(c Connection) (Connection, error) {
	if err := ValidConnID(c.ID); err != nil {
		return c, err
	}
	if err := ValidName(c.Name); err != nil {
		return c, err
	}
	p, err := NormalizeProvider(c.Provider)
	if err != nil {
		return c, err
	}
	c.Provider = p
	if c.PermissionMode == "" {
		c.PermissionMode = "default"
	}
	if err := ValidMode(c.PermissionMode); err != nil {
		return c, err
	}
	if c.UID < FirstConnUID || c.UID > 59999 {
		return c, fmt.Errorf("connection user id %d is out of range", c.UID)
	}
	cts, err := NormalizeContainerGrants(c.Containers)
	if err != nil {
		return c, err
	}
	c.Containers = cts
	return c, nil
}

// folderPart is a folder's path below a container's slug.
func folderPart(folder string) string {
	if folder == "/" {
		return ""
	}
	return folder
}

// StagePath is where the agent container mounts a container folder (sub
// is a mount inside it, or "").
func StagePath(connID string, g ContainerGrant, folder, sub string) string {
	return path.Join(StageRoot, connID, g.Slug, folderPart(folder), sub)
}

// ViewPath is where the connection sees a container folder.
func ViewPath(connID string, g ContainerGrant, folder string) string {
	return path.Join(ConnWorkDir(connID), g.Slug, folderPart(folder))
}

// ContainerPath maps a path the connection sees (its working folder, say)
// to the same path inside the granted container. ok is false when p is not
// in one of g's folders.
func ContainerPath(connID string, g ContainerGrant, p string) (string, bool) {
	p = path.Clean(p)
	for _, f := range g.Folders {
		view := ViewPath(connID, g, f)
		if p == view || strings.HasPrefix(p, view+"/") {
			return path.Join("/", folderPart(f), strings.TrimPrefix(p, view)), true
		}
	}
	return "", false
}

// HideMounts lists the filter filesystem mounts of a connection.
func HideMounts(c Connection) []HideMount {
	var out []HideMount
	for _, g := range c.Containers {
		for _, f := range g.Folders {
			out = append(out, HideMount{Source: StagePath(c.ID, g, f, ""), Mount: ViewPath(c.ID, g, f)})
		}
	}
	return out
}

// ConnClaudeMD is the CLAUDE.md of a connection's working folder.
func ConnClaudeMD(c Connection) string {
	var b strings.Builder
	b.WriteString("# No-dal AI agent: " + c.Name + "\n\n")
	b.WriteString("You run in a No-dal system container as your own user. Only what is listed below is shared with you.\n\n")
	if len(c.Containers) == 0 {
		b.WriteString("Nothing is shared yet. The operator grants access in No-dal under AI.\n")
		return b.String()
	}
	for _, g := range c.Containers {
		fmt.Fprintf(&b, "## %s (system container)\n\n", firstNonEmpty(g.Name, g.ID))
		for _, f := range g.Folders {
			fmt.Fprintf(&b, "- `%s` is the container's `%s` (read-write)\n", ViewPath(c.ID, g, f), path.Join("/", folderPart(f)))
		}
		if len(g.Folders) > 0 {
			b.WriteString("\nSecrets are hidden from these folders: " + HiddenRule + ". They cannot be read, listed or created there. ")
			b.WriteString("Do not try to reach them another way; ask the operator for any value you need.\n")
		}
		if g.Shell {
			fmt.Fprintf(&b, "\n`ndl exec %s COMMAND...` runs a command in the container as root and prints its output. ", g.Slug)
			b.WriteString("Run from a shared folder, it starts in the same folder inside the container; otherwise in /. ")
			b.WriteString("`--timeout SECONDS` (default 300, at most 1800) bounds it. ")
			b.WriteString("Commands that read .env files or process and container environments are refused.\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("These are live systems: ask before restarting services or containers, and before deleting data.\n")
	return b.String()
}
