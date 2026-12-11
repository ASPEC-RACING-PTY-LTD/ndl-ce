package gameserver

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Setting up the game runtime on a node: Docker Engine from the
// distribution (Debian's docker.io). It runs only when an administrator asks
// for it on that node, never on its own.

// DockerPackages are installed to run game servers.
var DockerPackages = []string{"docker.io"}

// SetupStatus is where a node's runtime setup stands.
type SetupStatus struct {
	Ready      bool      `json:"ready"`
	Installing bool      `json:"installing"`
	Error      string    `json:"error,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Log        string    `json:"log,omitempty"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

// Setup installs and starts Docker once; Status reports on it.
type Setup struct {
	RT *Runtime
	// Run replaces the commands (tests).
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)

	mu     sync.Mutex
	status SetupStatus
}

func (s *Setup) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if s.Run != nil {
		return s.Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	return cmd.CombinedOutput()
}

// Status reports whether game servers can run here and how a setup went.
func (s *Setup) Status(ctx context.Context) SetupStatus {
	s.mu.Lock()
	st := s.status
	s.mu.Unlock()
	if st.Installing {
		return st
	}
	if err := s.RT.Ready(ctx); err != nil {
		st.Ready, st.Reason = false, HumanError(err.Error())
	} else {
		st.Ready, st.Reason = true, ""
	}
	return st
}

// Begin starts installing Docker in the background unless it is already
// there or being installed, and returns the status right after.
func (s *Setup) Begin(ctx context.Context) SetupStatus {
	if st := s.Status(ctx); st.Ready || st.Installing {
		return st
	}
	s.mu.Lock()
	if s.status.Installing {
		st := s.status
		s.mu.Unlock()
		return st
	}
	s.status = SetupStatus{Installing: true, StartedAt: time.Now().UTC()}
	st := s.status
	s.mu.Unlock()
	go s.install()
	return st
}

func (s *Setup) install() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	var log strings.Builder
	step := func(name string, args ...string) error {
		fmt.Fprintf(&log, "$ %s %s\n", name, strings.Join(args, " "))
		out, err := s.run(ctx, name, args...)
		log.Write(clipTail(out, 4000))
		if err != nil {
			return fmt.Errorf("%s %s: %v", name, strings.Join(args, " "), err)
		}
		return nil
	}
	err := func() error {
		if _, err := os.Stat("/usr/bin/apt-get"); err != nil && s.Run == nil {
			return fmt.Errorf("this node has no apt-get; install Docker Engine on it yourself")
		}
		if err := step("/usr/bin/apt-get", "-o", "APT::Get::AllowUnauthenticated=false", "update"); err != nil {
			return err
		}
		install := append([]string{"-o", "APT::Get::AllowUnauthenticated=false", "-y", "--no-install-recommends", "install"}, DockerPackages...)
		if err := step("/usr/bin/apt-get", install...); err != nil {
			return err
		}
		if err := step("/usr/bin/systemctl", "enable", "--now", "docker"); err != nil {
			return err
		}
		return s.RT.Ready(ctx)
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Installing = false
	s.status.FinishedAt = time.Now().UTC()
	s.status.Log = clipString(log.String(), 8000)
	if err != nil {
		s.status.Error = HumanError(err.Error())
	}
}

func clipTail(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return b[len(b)-n:]
}

func clipString(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return v[len(v)-n:]
}
