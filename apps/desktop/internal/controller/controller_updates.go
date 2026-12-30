//go:build desktop_wails

package controller

import (
	"fmt"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
)

// SetUpdateService attaches the desktop OTA update service to the controller.
func (c *controller) SetUpdateService(svc *updateservice.Service) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.updates = svc
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// BumpUpdateRevision triggers a snapshot rebuild when updateservice state changes.
func (c *controller) BumpUpdateRevision() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// BusyWorkSummary counts active sessions and running terminals that would be
// interrupted by an immediate restart.
func (c *controller) BusyWorkSummary() (sessions int, terminals int) {
	if c == nil {
		return 0, 0
	}
	c.mu.RLock()
	for _, s := range c.state.Sessions {
		if SessionBusy(s.Status) {
			sessions++
		}
	}
	ut := c.userTerminals
	c.mu.RUnlock()
	if ut != nil {
		terminals = ut.RunningCount()
	}
	return sessions, terminals
}

func (c *controller) CheckForUpdates() {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc == nil {
		return
	}
	c.spawn(func() {
		_ = svc.Check(c.context(), true)
	})
}

func (c *controller) DownloadUpdate() {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc == nil {
		return
	}
	c.spawn(func() {
		_ = svc.Download(c.context())
	})
}

func (c *controller) CancelUpdateDownload() {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc != nil {
		svc.CancelDownload()
	}
}

func (c *controller) SkipUpdateVersion(version string) {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc != nil {
		_ = svc.SkipVersion(version)
	}
}

func (c *controller) DismissUpdateNotice() {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc != nil {
		svc.DismissNotice()
	}
}

func (c *controller) SetUpdatePreferences(autoCheck, autoDownload bool, channel string) error {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc == nil {
		return nil
	}
	return svc.UpdatePreferences(autoCheck, autoDownload, updateservice.NormalizeChannel(channel))
}

func (c *controller) ApplyUpdate(confirmStop bool) error {
	c.mu.RLock()
	svc := c.updates
	c.mu.RUnlock()
	if svc == nil {
		return fmt.Errorf("update service unavailable")
	}
	sessions, terminals := c.BusyWorkSummary()
	if !confirmStop && (sessions > 0 || terminals > 0) {
		return fmt.Errorf("busy:%d:%d", sessions, terminals)
	}
	if confirmStop && sessions > 0 {
		c.CancelPrompt()
		// Brief pause allows in-flight cancellations to flush before closing ACP.
		time.Sleep(150 * time.Millisecond)
	}
	return svc.Apply()
}
