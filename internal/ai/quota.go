package ai

import (
	"math"
	"os"
	"sync"

	"gopkg.in/yaml.v3"
)

// QuotaPolicy configures one provider's free-tier quota window and safety hard cap.
type QuotaPolicy struct {
	Unit       string  `yaml:"unit" json:"unit"`               // seconds | images | requests | tokens
	Window     string  `yaml:"window" json:"window"`           // daily | monthly | total_pack
	FreeLimit  int64   `yaml:"free_limit" json:"freeLimit"`
	HardCapPct float64 `yaml:"hard_cap_pct" json:"hardCapPct"` // default 0.90
	ExpiresAt  string  `yaml:"expires_at" json:"expiresAt"`
}

// QuotaConfig matches config/quota_policies.example.yaml.
type QuotaConfig struct {
	Providers map[string]QuotaPolicy `yaml:"providers"`
}

// QuotaStatus summarizes live usage and circuit-breaker state for one provider.
type QuotaStatus struct {
	Provider     string `json:"provider"`
	Unit         string `json:"unit"`
	Window       string `json:"window"`
	Used         int64  `json:"used"`
	Reserved     int64  `json:"reserved"`
	FreeLimit    int64  `json:"freeLimit"`
	HardCap      int64  `json:"hardCap"`
	RemainingPct int    `json:"remainingPct"`
	Warning      bool   `json:"warning"`
	Tripped      bool   `json:"tripped"`
	Tripped429   bool   `json:"tripped429"`
}

type providerQuota struct {
	policy     QuotaPolicy
	used       int64
	reserved   int64
	tripped429 bool
}

// QuotaGuard enforces concurrent atomic reservation, 90% hard cap, and instant 429 tripping.
type QuotaGuard struct {
	mu    sync.Mutex
	items map[string]*providerQuota
}

// DefaultQuotaConfig returns safe free-tier defaults when no YAML file is passed.
func DefaultQuotaConfig() QuotaConfig {
	return QuotaConfig{
		Providers: map[string]QuotaPolicy{
			"asr":   {Unit: "seconds", Window: "daily", FreeLimit: 3600, HardCapPct: 0.90},
			"embed": {Unit: "images", Window: "monthly", FreeLimit: 5000, HardCapPct: 0.90},
			"vlm":   {Unit: "requests", Window: "monthly", FreeLimit: 1000, HardCapPct: 0.90},
			"llm":   {Unit: "tokens", Window: "daily", FreeLimit: 200000, HardCapPct: 0.90},
		},
	}
}

// LoadQuotaConfig reads a YAML quota policy file.
func LoadQuotaConfig(path string) (QuotaConfig, error) {
	if path == "" {
		return DefaultQuotaConfig(), nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return QuotaConfig{}, err
	}
	var cfg QuotaConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return QuotaConfig{}, err
	}
	if len(cfg.Providers) == 0 {
		return DefaultQuotaConfig(), nil
	}
	return cfg, nil
}

// NewQuotaGuard creates a thread-safe quota circuit breaker.
func NewQuotaGuard(cfg QuotaConfig) *QuotaGuard {
	items := make(map[string]*providerQuota, len(cfg.Providers))
	for k, p := range cfg.Providers {
		if p.HardCapPct <= 0 || p.HardCapPct > 1 {
			p.HardCapPct = 0.90
		}
		if p.FreeLimit <= 0 {
			p.FreeLimit = 100
		}
		items[k] = &providerQuota{policy: p}
	}
	return &QuotaGuard{items: items}
}

func (q *providerQuota) hardCap() int64 {
	return int64(math.Floor(float64(q.policy.FreeLimit) * q.policy.HardCapPct))
}

// Reserve atomically pre-deducts estimated quota before calling an external API.
func (g *QuotaGuard) Reserve(provider string, est int64) (bool, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	it, ok := g.items[provider]
	if !ok {
		return false, "UNKNOWN_PROVIDER"
	}
	if it.tripped429 {
		return false, "TRIPPED_429"
	}
	if est < 0 {
		est = 0
	}
	if it.used+it.reserved+est > it.hardCap() {
		return false, "HARD_CAP_REACHED"
	}
	it.reserved += est
	return true, "OK"
}

// Settle releases the reserved estimate and records actual consumption.
func (g *QuotaGuard) Settle(provider string, est, actual int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	it, ok := g.items[provider]
	if !ok {
		return
	}
	it.reserved -= est
	if it.reserved < 0 {
		it.reserved = 0
	}
	if actual > 0 {
		it.used += actual
	}
}

// TripOn429 immediately opens the circuit breaker when upstream returns 429/QuotaExceeded.
func (g *QuotaGuard) TripOn429(provider string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if it, ok := g.items[provider]; ok {
		it.tripped429 = true
	}
}

// SetRemainingPct sets remaining percentage directly (used by demo/test simulation endpoints).
func (g *QuotaGuard) SetRemainingPct(provider string, pct int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	it, ok := g.items[provider]
	if !ok {
		return
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	it.tripped429 = false
	it.reserved = 0
	it.used = int64(math.Round(float64(it.policy.FreeLimit) * (1.0 - float64(pct)/100.0)))
}

// Status returns a snapshot of one provider's quota status.
func (g *QuotaGuard) Status(provider string) (QuotaStatus, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	it, ok := g.items[provider]
	if !ok {
		return QuotaStatus{}, false
	}
	return it.snapshot(provider), true
}

// AllStatuses returns snapshots for all configured providers.
func (g *QuotaGuard) AllStatuses() map[string]QuotaStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string]QuotaStatus, len(g.items))
	for k, it := range g.items {
		out[k] = it.snapshot(k)
	}
	return out
}

func (q *providerQuota) snapshot(provider string) QuotaStatus {
	total := q.used + q.reserved
	rem := int(math.Round((1.0 - float64(total)/float64(q.policy.FreeLimit)) * 100.0))
	if rem < 0 {
		rem = 0
	}
	hc := q.hardCap()
	tripped := q.tripped429 || total >= hc
	return QuotaStatus{
		Provider:     provider,
		Unit:         q.policy.Unit,
		Window:       q.policy.Window,
		Used:         q.used,
		Reserved:     q.reserved,
		FreeLimit:    q.policy.FreeLimit,
		HardCap:      hc,
		RemainingPct: rem,
		Warning:      rem <= 25 && !tripped,
		Tripped:      tripped,
		Tripped429:   q.tripped429,
	}
}
