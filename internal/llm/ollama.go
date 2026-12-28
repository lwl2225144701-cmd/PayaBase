package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// OllamaModel describes one locally available Ollama model from /api/tags.
type OllamaModel struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// OllamaDiscoverer lists locally pulled Ollama models with short in-memory caching.
type OllamaDiscoverer struct {
	baseURL string
	http    *http.Client
	ttl     time.Duration

	mu        sync.RWMutex
	cached    []OllamaModel
	expiresAt time.Time
}

// NewOllamaDiscoverer creates a fast, non-blocking Ollama model discoverer.
func NewOllamaDiscoverer(baseURL string) *OllamaDiscoverer {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // Local Ollama should bypass system proxies.
	return &OllamaDiscoverer{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http: &http.Client{
			Timeout:   3 * time.Second,
			Transport: transport,
		},
		ttl: 15 * time.Second,
	}
}

// ListModels returns locally available Ollama models; returns empty slice if Ollama is offline.
func (d *OllamaDiscoverer) ListModels(ctx context.Context) []OllamaModel {
	if d == nil || d.baseURL == "" {
		return nil
	}

	d.mu.RLock()
	if time.Now().Before(d.expiresAt) {
		out := append([]OllamaModel(nil), d.cached...)
		d.mu.RUnlock()
		return out
	}
	d.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.baseURL+"/api/tags", nil)
	if err != nil {
		return nil
	}
	resp, err := d.http.Do(req)
	if err != nil {
		d.cacheModels(nil)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		d.cacheModels(nil)
		return nil
	}

	var payload struct {
		Models []OllamaModel `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		d.cacheModels(nil)
		return nil
	}
	d.cacheModels(payload.Models)
	return append([]OllamaModel(nil), payload.Models...)
}

func (d *OllamaDiscoverer) cacheModels(models []OllamaModel) {
	d.mu.Lock()
	d.cached = append([]OllamaModel(nil), models...)
	d.expiresAt = time.Now().Add(d.ttl)
	d.mu.Unlock()
}
