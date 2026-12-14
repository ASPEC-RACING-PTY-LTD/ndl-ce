package debian

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func asWorker(t *testing.T, worker bool) {
	t.Helper()
	prev := WorkerOnly
	WorkerOnly = func() bool { return worker }
	t.Cleanup(func() { WorkerOnly = prev })
}

func TestWorkerUpdateInstallsAgentAndRemovesControlPlane(t *testing.T) {
	asWorker(t, true)
	argv, err := InstallArgv(false, "1.2.3", false)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(argv, " ")
	if !strings.HasSuffix(got, "install ndl-agent=1.2.3 nodalctl=1.2.3 nodal- ndl-ui- ndl-control-") {
		t.Fatalf("worker install = %s", got)
	}
	rb, err := RollbackLaunchArgv("1.2.3", "")
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(rb, " "); strings.Contains(s, "ndl-control.service") && !strings.Contains(s, "ndl-control-") {
		t.Fatalf("worker rollback starts the control plane: %s", s)
	}
	if strings.Contains(strings.Join(rb, " "), "ExecStartPost") {
		t.Fatalf("worker rollback = %v", rb)
	}

	asWorker(t, false)
	argv, _ = InstallArgv(false, "", false)
	if got := strings.Join(argv, " "); !strings.HasSuffix(got, "install ndl-control ndl-agent ndl-ui nodal nodalctl") {
		t.Fatalf("control install = %s", got)
	}
}

func TestRetireUnclaimedControl(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NODAL_DATA_DIR", dir)
	open := `{"open":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(open))
	}))
	defer srv.Close()
	prevURL, prevRetire, prevMasked := SetupURL, Retire, controlMasked
	t.Cleanup(func() { SetupURL, Retire, controlMasked = prevURL, prevRetire, prevMasked })
	SetupURL = srv.URL
	masked := false
	controlMasked = func() bool { return masked }
	calls := 0
	Retire = func(context.Context) error { calls++; return nil }
	ctx := context.Background()

	// Not joined: a control node, never touched.
	if done, _ := RetireUnclaimedControl(ctx); done || calls != 0 {
		t.Fatal("retired on a control node")
	}
	if err := os.WriteFile(filepath.Join(dir, "node.crt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Joined but claimed (an HA standby): left alone.
	open = `{"open":false}`
	if done, _ := RetireUnclaimedControl(ctx); done || calls != 0 {
		t.Fatal("retired a claimed control plane")
	}
	// Joined and not answering: left alone.
	open = `not json`
	if done, _ := RetireUnclaimedControl(ctx); done || calls != 0 {
		t.Fatal("retired a control plane that did not answer")
	}
	// Joined and unclaimed: retired once, then left masked.
	open = `{"open":true}`
	if done, err := RetireUnclaimedControl(ctx); !done || err != nil || calls != 1 {
		t.Fatalf("unclaimed = %v %v calls %d", done, err, calls)
	}
	masked = true
	if done, _ := RetireUnclaimedControl(ctx); done || calls != 1 {
		t.Fatal("retired twice")
	}
}
