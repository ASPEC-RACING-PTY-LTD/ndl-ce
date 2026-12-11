package gameserver

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Self-heal keeps game servers on secondary nodes running while the
// control node cannot reach them. When the control node starts a server
// with RunSpec.SelfHeal, the agent keeps that run spec on its own disk.
// If the server is then not running (the node rebooted, the container
// crashed) the agent starts it again from the kept spec. Stopping, killing
// or deleting a server through the agent forgets the spec, so a server
// stopped on purpose is never started again here.

// HealMaxRestarts within HealWindow is as often as a crashing server is
// started again; after that it is left stopped until the window passes, so
// a broken server does not loop.
const (
	HealMaxRestarts = 5
	HealWindow      = 10 * time.Minute
)

type healState struct {
	mu       sync.Mutex
	locks    map[string]*sync.Mutex
	restarts map[string][]time.Time
}

// lock serialises power operations on one server, so a heal never races a
// start or stop from the control node.
func (s *healState) lock(id string) func() {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = map[string]*sync.Mutex{}
	}
	m, ok := s.locks[id]
	if !ok {
		m = &sync.Mutex{}
		s.locks[id] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// allow records a restart and reports whether it is within the limit.
func (s *healState) allow(id string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.restarts == nil {
		s.restarts = map[string][]time.Time{}
	}
	var recent []time.Time
	for _, t := range s.restarts[id] {
		if now.Sub(t) < HealWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) >= HealMaxRestarts {
		s.restarts[id] = recent
		return false
	}
	s.restarts[id] = append(recent, now)
	return true
}

func (h *LocalHost) healDir() string { return filepath.Join(h.RT.Root, "gameservers-heal") }

func (h *LocalHost) healPath(id string) string { return filepath.Join(h.healDir(), id+".json") }

// rememberRun keeps a self-healing server's run spec, or forgets one that
// no longer heals.
func (h *LocalHost) rememberRun(spec RunSpec) {
	if !spec.SelfHeal {
		h.forgetRun(spec.ID)
		return
	}
	keep := spec
	// Mounts and networks are worked out again on every start.
	keep.ReadOnly, keep.Mounts, keep.Networks = nil, nil, nil
	raw, err := json.Marshal(keep)
	if err == nil {
		err = os.MkdirAll(h.healDir(), 0o700)
	}
	if err == nil {
		tmp := h.healPath(spec.ID) + ".tmp"
		if err = os.WriteFile(tmp, raw, 0o600); err == nil {
			err = os.Rename(tmp, h.healPath(spec.ID))
		}
	}
	if err != nil {
		log.Printf("game server %s: cannot keep its run spec for self-heal: %v", spec.ID, err)
	}
}

func (h *LocalHost) forgetRun(id string) {
	if ValidHostID(id) {
		_ = os.Remove(h.healPath(id))
	}
}

// HealList is the servers this node keeps running on its own.
func (h *LocalHost) HealList() []RunSpec {
	entries, err := os.ReadDir(h.healDir())
	if err != nil {
		return nil
	}
	var out []RunSpec
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !ValidHostID(id) {
			continue
		}
		raw, err := os.ReadFile(h.healPath(id))
		if err != nil {
			continue
		}
		var spec RunSpec
		if json.Unmarshal(raw, &spec) != nil || spec.ID != id {
			continue
		}
		out = append(out, spec)
	}
	return out
}

// HealOnce starts every self-healing server that is not running. It
// returns how many it started and the errors it met.
func (h *LocalHost) HealOnce(ctx context.Context) (int, []error) {
	if err := h.RT.Ready(ctx); err != nil {
		return 0, []error{err}
	}
	started := 0
	var errs []error
	for _, spec := range h.HealList() {
		if ctx.Err() != nil {
			break
		}
		if h.RT.Running(ctx, spec.ID) {
			continue
		}
		if !h.heal.allow(spec.ID, time.Now()) {
			errs = append(errs, errors.New("game server "+spec.ID+": restarted too often; waiting before trying again"))
			continue
		}
		// The spec is checked again under the server's lock: a stop that
		// came in meanwhile forgot it, and the server stays stopped.
		unlock := h.heal.lock(spec.ID)
		_, gone := os.Stat(h.healPath(spec.ID))
		var err error
		if gone == nil && !h.RT.Running(ctx, spec.ID) {
			_, err = h.startLocked(ctx, spec)
		}
		unlock()
		if gone != nil {
			continue
		}
		if err != nil {
			errs = append(errs, errors.New("game server "+spec.ID+": "+err.Error()))
			continue
		}
		log.Printf("game server %s: started again by this node (self-heal)", spec.ID)
		started++
	}
	return started, errs
}

// RunSelfHeal heals every interval until ctx ends. The first pass waits
// for Docker and the node's storage after a boot.
func (h *LocalHost) RunSelfHeal(ctx context.Context, first, interval time.Duration) {
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = interval
		if len(h.HealList()) == 0 {
			continue
		}
		if _, errs := h.HealOnce(ctx); len(errs) > 0 {
			for _, err := range errs {
				log.Printf("self-heal: %v", err)
			}
		}
	}
}
