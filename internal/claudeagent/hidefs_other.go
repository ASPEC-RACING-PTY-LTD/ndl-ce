//go:build !linux

package claudeagent

import "errors"

// HideMount is one folder hidefs serves.
type HideMount struct {
	Source string `json:"source"`
	Mount  string `json:"mount"`
}

// ServeHidden is only supported on Linux.
func ServeHidden(mounts []HideMount, ready func()) error {
	return errors.New("the filter filesystem is only supported on Linux")
}
