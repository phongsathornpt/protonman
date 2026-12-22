package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
)

// ModelDiscoveryRequest is the application alias for a provider catalog lookup.
type ModelDiscoveryRequest = modelcatalog.DiscoveryRequest

// ModelDiscovery is the outbound provider-catalog port.
type ModelDiscovery = modelcatalog.Discovery

// Models owns provider model-discovery use cases for inbound adapters.
type Models struct{ discovery ModelDiscovery }

func NewModels(discovery ModelDiscovery) Models { return Models{discovery: discovery} }

// WithCache returns a Models decorator that caches successful discovery results
// per provider/endpoint/protocol for ttl.
func (m Models) WithCache(ttl time.Duration) Models {
	if m.discovery == nil || ttl <= 0 {
		return m
	}
	return Models{discovery: &cachedModelDiscovery{base: m.discovery, ttl: ttl, entries: make(map[string]cachedModelEntry)}}
}

type cachedModelEntry struct {
	models    []modelcatalog.RemoteModel
	fetchedAt time.Time
}

type cachedModelDiscovery struct {
	base    ModelDiscovery
	ttl     time.Duration
	mu      sync.Mutex
	entries map[string]cachedModelEntry
}

func (c *cachedModelDiscovery) Discover(ctx context.Context, request ModelDiscoveryRequest) ([]modelcatalog.RemoteModel, error) {
	key := strings.ToLower(strings.TrimSpace(request.ProviderName)) + "\x00" +
		strings.ToLower(strings.TrimSpace(request.ProviderType)) + "\x00" +
		strings.TrimRight(strings.TrimSpace(request.BaseURL), "/")
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && time.Since(entry.fetchedAt) < c.ttl {
		cloned := append([]modelcatalog.RemoteModel(nil), entry.models...)
		c.mu.Unlock()
		return cloned, nil
	}
	c.mu.Unlock()
	models, err := c.base.Discover(ctx, request)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.entries[key] = cachedModelEntry{
		models:    append([]modelcatalog.RemoteModel(nil), models...),
		fetchedAt: time.Now(),
	}
	c.mu.Unlock()
	return models, nil
}

func (m Models) Discover(ctx context.Context, request ModelDiscoveryRequest) ([]modelcatalog.RemoteModel, error) {
	if m.discovery == nil {
		return nil, fmt.Errorf("model discovery is unavailable")
	}
	return m.discovery.Discover(ctx, request)
}
