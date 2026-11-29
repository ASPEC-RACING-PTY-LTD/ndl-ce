package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"

	"github.com/no-dal/ndl-ce/internal/claudeagent"
)

// claudeFS serves the folders listed in the config file (claude-fs
// --config PATH, a JSON list of {source, mount}) through the filter
// filesystem, and tells systemd it is ready once they are all mounted.
func claudeFS(args []string) error {
	if len(args) != 2 || args[0] != "--config" {
		return errors.New("usage: ndl-agent claude-fs --config PATH")
	}
	raw, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	var mounts []claudeagent.HideMount
	if err := json.Unmarshal(raw, &mounts); err != nil {
		return err
	}
	return claudeagent.ServeHidden(mounts, sdNotifyReady)
}

func sdNotifyReady() {
	sock := os.Getenv("NOTIFY_SOCKET")
	if sock == "" {
		return
	}
	if sock[0] == '@' {
		sock = "\x00" + sock[1:]
	}
	c, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: sock, Net: "unixgram"})
	if err != nil {
		return
	}
	defer c.Close()
	_, _ = c.Write([]byte("READY=1"))
}
