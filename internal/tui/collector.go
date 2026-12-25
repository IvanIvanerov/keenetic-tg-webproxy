package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"keenetic-tg-webproxy/internal/monitor"
)

// Options configures the dashboard and its data collector.
type Options struct {
	IngressBase string
	TProxyBase  string
	ConfigPath  string
	Refresh     time.Duration
	Once        bool
	JSON        bool
	NoColor     bool
	Version     string
}

// RelayLimits is the subset of the tproxy-server config shown in the System
// tab. Zero values mean "not configured / unknown" and hide the denominator.
type RelayLimits struct {
	MaxSessionsGlobal       int   `json:"max_sessions_global"`
	MaxStreamsGlobal        int   `json:"max_streams_global"`
	MaxSessionsPerIP        int   `json:"max_sessions_per_ip"`
	MaxBackendDialsInFlight int   `json:"max_backend_dials_in_flight"`
	MaxPendingGlobal        int64 `json:"max_pending_global"`
	MaxPendingItemsGlobal   int64 `json:"max_pending_items_global"`
	MaxStreamsPerSession    int   `json:"max_streams_per_session"`
	NewSessionsPerMinute    int   `json:"new_sessions_per_minute"`
}

// SystemInfo is collected locally from /proc and /etc/os-release.
type SystemInfo struct {
	Hostname      string  `json:"hostname"`
	OS            string  `json:"os"`
	Kernel        string  `json:"kernel"`
	UptimeSeconds float64 `json:"uptime_seconds"`
	Load1         float64 `json:"load_1"`
	Load5         float64 `json:"load_5"`
	Load15        float64 `json:"load_15"`
	CPUs          int     `json:"cpus"`
	MemTotal      uint64  `json:"mem_total"`
	MemAvailable  uint64  `json:"mem_available"`
}

// Data is one collected dashboard snapshot, combining ingress stats, relay
// Prometheus metrics, backend health, config limits, and local system info.
type Data struct {
	CollectedAt  time.Time             `json:"collected_at"`
	Ingress      *monitor.Snapshot     `json:"ingress,omitempty"`
	IngressError string                `json:"ingress_error,omitempty"`
	IngressStale bool                  `json:"ingress_stale,omitempty"`
	Relay        *monitor.RelayMetrics `json:"relay,omitempty"`
	RelayError   string                `json:"relay_error,omitempty"`
	RelayStale   bool                  `json:"relay_stale,omitempty"`
	Ready        bool                  `json:"ready"`
	ReadyStatus  int                   `json:"ready_status,omitempty"`
	ReadyError   string                `json:"ready_error,omitempty"`
	Limits       *RelayLimits          `json:"limits,omitempty"`
	LimitsSource string                `json:"limits_source,omitempty"`
	LimitsError  string                `json:"limits_error,omitempty"`
	System       SystemInfo            `json:"system"`
}

// Collector fetches monitoring data from the local admin endpoints.
type Collector struct {
	ingressBase string
	tproxyBase  string
	configPath  string
	client      *http.Client
}

// NewCollector normalizes endpoints and prepares an HTTP client with a short
// timeout suitable for an interactive refresh loop.
func NewCollector(opts Options) *Collector {
	return &Collector{
		ingressBase: normalizeBase(opts.IngressBase, "http://127.0.0.1:8084"),
		tproxyBase:  normalizeBase(opts.TProxyBase, "http://127.0.0.1:8083"),
		configPath:  opts.ConfigPath,
		client: &http.Client{
			Timeout: 2 * time.Second,
			Transport: &http.Transport{
				Proxy:       nil,
				DialContext: (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
			},
		},
	}
}

func normalizeBase(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = fallback
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	return strings.TrimRight(value, "/")
}

// IngressURL returns the normalized ingress admin base URL.
func (c *Collector) IngressURL() string { return c.ingressBase }

// TProxyURL returns the normalized tproxy admin base URL.
func (c *Collector) TProxyURL() string { return c.tproxyBase }

// Fetch collects all monitoring sources once. Individual failures are recorded
// in the corresponding *Error fields; Fetch itself always returns.
func (c *Collector) Fetch(ctx context.Context) Data {
	data := Data{
		CollectedAt:  time.Now().UTC(),
		LimitsSource: c.configPath,
	}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		data.Ingress, data.IngressError = c.fetchSnapshot(ctx)
	}()
	go func() {
		defer wg.Done()
		data.Ready, data.ReadyStatus, data.ReadyError = c.fetchReady(ctx)
	}()
	go func() {
		defer wg.Done()
		data.Relay, data.RelayError = c.fetchRelay(ctx)
	}()
	wg.Wait()

	if c.configPath != "" {
		limits, err := LoadRelayLimits(c.configPath)
		switch {
		case err == nil:
			data.Limits = limits
		case errors.Is(err, os.ErrNotExist):
			// Config is optional (for example when running the TUI against a
			// non-standard installation).
		default:
			data.LimitsError = err.Error()
		}
	}
	data.System = CollectSystemInfo()
	return data
}

func (c *Collector) fetchSnapshot(ctx context.Context) (*monitor.Snapshot, string) {
	body, err := c.get(ctx, c.ingressBase+"/stats")
	if err != nil {
		return nil, err.Error()
	}
	var snapshot monitor.Snapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		return nil, "invalid JSON from ingress /stats: " + err.Error()
	}
	if snapshot.SchemaVersion != monitor.SchemaVersion {
		return nil, fmt.Sprintf("unsupported /stats schema %d (want %d)", snapshot.SchemaVersion, monitor.SchemaVersion)
	}
	return &snapshot, ""
}

func (c *Collector) fetchReady(ctx context.Context) (bool, int, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ingressBase+"/readyz", nil)
	if err != nil {
		return false, 0, err.Error()
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false, 0, err.Error()
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode == http.StatusOK, resp.StatusCode, ""
}

func (c *Collector) fetchRelay(ctx context.Context) (*monitor.RelayMetrics, string) {
	body, err := c.get(ctx, c.tproxyBase+"/metrics")
	if err != nil {
		return nil, err.Error()
	}
	metrics, err := monitor.ParseRelayMetrics(string(body))
	if err != nil {
		return nil, err.Error()
	}
	return &metrics, ""
}

func (c *Collector) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, req.URL.Path)
	}
	return body, nil
}

// LoadRelayLimits reads the limits block from a tproxy-server config.json.
func LoadRelayLimits(path string) (*RelayLimits, error) {
	content, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Limits RelayLimits `json:"limits"`
	}
	if err := json.Unmarshal(content, &parsed); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &parsed.Limits, nil
}

// CollectSystemInfo gathers local host statistics for the System tab. Missing
// proc files simply produce zero values, which keeps the dashboard usable.
func CollectSystemInfo() SystemInfo {
	info := SystemInfo{CPUs: runtime.NumCPU()}
	info.Hostname, _ = os.Hostname()
	info.OS = readOSName()
	if value, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		info.Kernel = strings.TrimSpace(string(value))
	}
	if value, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(value))
		if len(fields) > 0 {
			info.UptimeSeconds, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if value, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(value))
		if len(fields) >= 3 {
			info.Load1, _ = strconv.ParseFloat(fields[0], 64)
			info.Load5, _ = strconv.ParseFloat(fields[1], 64)
			info.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}
	if value, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(value), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			amount, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				continue
			}
			switch fields[0] {
			case "MemTotal:":
				info.MemTotal = amount * 1024
			case "MemAvailable:":
				info.MemAvailable = amount * 1024
			}
		}
	}
	return info
}

func readOSName() string {
	content, err := os.ReadFile("/etc/os-release")
	if err == nil {
		for _, line := range strings.Split(string(content), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				name := strings.TrimPrefix(line, "PRETTY_NAME=")
				name = strings.Trim(name, `"'`)
				if name != "" {
					return name
				}
			}
		}
	}
	return "Linux"
}
