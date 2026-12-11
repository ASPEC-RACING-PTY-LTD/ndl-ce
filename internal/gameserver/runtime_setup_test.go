package gameserver

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSetupInstallsDockerOnceWhenAsked(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	installed := false
	var cmds []string
	rt := NewRuntime(t.TempDir())
	rt.Run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if !installed {
			return []byte("Cannot connect to the Docker daemon"), context.DeadlineExceeded
		}
		return []byte("27.0\n"), nil
	}
	s := &Setup{RT: rt, Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, name+" "+strings.Join(args, " "))
		if strings.HasSuffix(name, "systemctl") {
			installed = true
		}
		return []byte("ok\n"), nil
	}}
	if st := s.Status(ctx); st.Ready || st.Installing {
		t.Fatalf("before setup: %+v", st)
	}
	if st := s.Begin(ctx); !st.Installing {
		t.Fatalf("begin: %+v", st)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.Status(ctx).Installing && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	st := s.Status(ctx)
	if !st.Ready || st.Error != "" {
		t.Fatalf("after setup: %+v", st)
	}
	mu.Lock()
	got := strings.Join(cmds, "\n")
	mu.Unlock()
	if !strings.Contains(got, "apt-get") || !strings.Contains(got, "install docker.io") || !strings.Contains(got, "enable --now docker") {
		t.Fatalf("commands:\n%s", got)
	}
	// Already set up: asking again installs nothing.
	n := len(cmds)
	if st := s.Begin(ctx); !st.Ready || len(cmds) != n {
		t.Fatalf("second begin ran commands: %+v", st)
	}
}
