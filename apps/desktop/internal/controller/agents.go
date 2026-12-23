//go:build desktop_wails

package controller

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

// ACPAgentProfile describes a supervised local CLI ACP agent process.
type ACPAgentProfile struct {
	ID                  string
	DisplayName         string
	Kind                string // "builtin" | "cli" | "ssh"
	Transport           string // "builtin" | "native" | "adapter" | "custom"
	Command             string
	Args                []string
	Env                 []string
	InstallCmd          string
	Enabled             bool
	AutoStart           bool
	PreferredAuthMethod string
	Custom              bool
}

func DefaultACPAgentProfile() ACPAgentProfile {
	return ACPAgentProfile{
		ID:          ProtonmanAgentID,
		DisplayName: "Protonman",
		Kind:        "builtin",
		Transport:   "builtin",
		Command:     resolveACPBinary(),
		Args:        []string{"--acp"},
		Enabled:     true,
		AutoStart:   true,
	}
}

func CloneACPAgentProfile(profile ACPAgentProfile) ACPAgentProfile {
	profile.Args = slices.Clone(profile.Args)
	profile.Env = slices.Clone(profile.Env)
	return profile
}

func CommandSpecForACPAgent(profile ACPAgentProfile) acpclient.CommandSpec {
	spec := acpclient.CommandSpec{
		Path: strings.TrimSpace(profile.Command),
		Args: slices.Clone(profile.Args),
	}
	for _, key := range profile.Env {
		if strings.ContainsRune(key, '=') {
			spec.Env = append(spec.Env, key)
			continue
		}
		if value, ok := os.LookupEnv(key); ok {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	return spec
}

type agentSessionLock struct {
	token chan struct{}
	refs  int
}

type agentSessionLockRegistry struct {
	mu    sync.Mutex
	locks map[string]*agentSessionLock
}

func (r *agentSessionLockRegistry) lock() func() {
	return r.lockFor(ProtonmanAgentID)
}

func (r *agentSessionLockRegistry) lockFor(agentID string) func() {
	unlock, _ := r.lockForContext(context.Background(), agentID)
	return unlock
}

func (r *agentSessionLockRegistry) lockContext(ctx context.Context) (func(), bool) {
	return r.lockForContext(ctx, ProtonmanAgentID)
}

func (r *agentSessionLockRegistry) lockForContext(ctx context.Context, agentID string) (func(), bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(agentID)
	if key == "" {
		key = ProtonmanAgentID
	}
	r.mu.Lock()
	if r.locks == nil {
		r.locks = make(map[string]*agentSessionLock)
	}
	lock := r.locks[key]
	if lock == nil {
		lock = &agentSessionLock{token: make(chan struct{}, 1)}
		lock.token <- struct{}{}
		r.locks[key] = lock
	}
	lock.refs++
	r.mu.Unlock()

	select {
	case <-ctx.Done():
		r.release(key, lock)
		return nil, false
	case <-lock.token:
	}
	if ctx.Err() != nil {
		lock.token <- struct{}{}
		r.release(key, lock)
		return nil, false
	}
	return func() {
		lock.token <- struct{}{}
		r.release(key, lock)
	}, true
}

func (r *agentSessionLockRegistry) release(key string, lock *agentSessionLock) {
	r.mu.Lock()
	lock.refs--
	if lock.refs == 0 && r.locks[key] == lock {
		delete(r.locks, key)
	}
	r.mu.Unlock()
}

func (c *controller) lockAgentSession() func() {
	return c.sessionLocks.lockFor(ProtonmanAgentID)
}

func (c *controller) lockSessionForAgent(agentID string) func() {
	return c.sessionLocks.lockFor(agentID)
}

func (c *controller) lockAgentSessionContext(ctx context.Context) (func(), bool) {
	if ctx == nil {
		ctx = c.context()
	}
	return c.sessionLocks.lockForContext(ctx, ProtonmanAgentID)
}
