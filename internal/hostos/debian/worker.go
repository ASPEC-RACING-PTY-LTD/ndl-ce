package debian

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A worker runs the agent only. Workers used to be installed with the nodal
// metapackage, which pulls in the control plane: an unclaimed ndl-control
// then served its setup page on every worker, on the internet for a VPS.

// WorkerPackageNames are the core packages of a worker.
var WorkerPackageNames = []string{"ndl-agent", "nodalctl"}

// ControlPackageNames are removed from a worker by its platform update.
var ControlPackageNames = []string{"nodal", "ndl-ui", "ndl-control"}

// controlUnitsAll are every unit that serves the control plane.
var controlUnitsAll = []string{"ndl-control-http.socket", "ndl-control.socket", "ndl-control.service"}

// WorkerOnly reports whether this host is a joined worker without a control
// plane in use: ndl-control is not installed, or it was retired (masked).
// A worker that runs a claimed control plane (an HA standby) is left with
// every package. Replaced in tests.
var WorkerOnly = workerOnly

// CorePackages are the packages this host's platform update installs.
func CorePackages() []string {
	if WorkerOnly() {
		return WorkerPackageNames
	}
	return PackageNames
}

func dataDir() string {
	if dir := strings.TrimSpace(os.Getenv("NODAL_DATA_DIR")); dir != "" {
		return dir
	}
	return "/var/lib/ndl"
}

// Joined reports whether this host holds a worker's node certificate.
func Joined() bool {
	_, err := os.Stat(filepath.Join(dataDir(), "node.crt"))
	return err == nil
}

func workerOnly() bool {
	if !Joined() {
		return false
	}
	out, _ := exec.Command("/usr/bin/dpkg-query", "-W", "-f=${db:Status-Status}", "ndl-control").Output()
	if strings.TrimSpace(string(out)) != "installed" {
		return true
	}
	return controlMasked()
}

// controlMasked reports whether ndl-control.service is masked. Replaced in
// tests.
var controlMasked = func() bool {
	out, _ := exec.Command("/usr/bin/systemctl", "is-enabled", "ndl-control.service").Output()
	return strings.TrimSpace(string(out)) == "masked"
}

// SetupURL is where a local control plane reports whether it is claimed.
var SetupURL = "http://127.0.0.1:8080/api/v1/setup/status"

// Retire runs the commands that turn the control plane off for good.
// Replaced in tests.
var Retire = func(ctx context.Context) error {
	args := append([]string{"disable", "--now"}, controlUnitsAll...)
	if out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl disable: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", "mask", "ndl-control.service").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl mask: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RetireUnclaimedControl turns off a control plane on a joined worker when
// it was never claimed. A claimed one (an HA standby, or a node someone set
// up on purpose) is left alone, and so is one that does not answer.
// It reports whether it retired one.
func RetireUnclaimedControl(ctx context.Context) (bool, error) {
	if !Joined() || controlMasked() {
		return false, nil
	}
	open, ok := setupOpen(ctx)
	if !ok || !open {
		return false, nil
	}
	if err := Retire(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func setupOpen(ctx context.Context) (open, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, SetupURL, nil)
	if err != nil {
		return false, false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, false
	}
	var body struct {
		Open *bool `json:"open"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 4096)).Decode(&body); err != nil || body.Open == nil {
		return false, false
	}
	return *body.Open, true
}
