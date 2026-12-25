package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testSnapshot() string {
	now := time.Now().UTC().Truncate(time.Second)
	snapshot := map[string]any{
		"schema_version": 1,
		"generated_at":   now.Format(time.RFC3339),
		"started_at":     now.Add(-time.Hour).Format(time.RFC3339),
		"uptime_seconds": 3600,
		"version":        "0.2.0-test",
		"public_host":    "proxy.example.com",
		"listen":         "0.0.0.0:8004",
		"http_backend":   "127.0.0.1:8082",
		"raw_backend":    "127.0.0.1:18004",
		"counters": map[string]any{
			"connections_active":  2,
			"http_requests_total": 5,
			"ws_active":           1,
		},
		"active_sessions": []map[string]any{
			{
				"id":               "a1b2c3d4",
				"client_ip":        "192.0.2.10",
				"user_agent":       "TestAgent/1.0",
				"opened_at":        now.Add(-time.Minute).Format(time.RFC3339),
				"last_activity_at": now.Format(time.RFC3339),
				"bytes_up":         1024,
				"bytes_down":       4096,
				"carrier":          "websocket",
			},
		},
		"recent_sessions": []any{},
		"clients": []map[string]any{
			{"ip": "192.0.2.10", "active_ws": 1, "http_requests": 5},
		},
		"events": []map[string]any{
			{"time": now.Format(time.RFC3339), "level": "info", "kind": "ws_open", "client_ip": "192.0.2.10", "session_id": "a1b2c3d4"},
		},
	}
	body, _ := json.Marshal(snapshot)
	return string(body)
}

func TestCollectorFetchSuccess(t *testing.T) {
	metricsText := `tproxy_sessions_live 2
tproxy_streams_live 7
tproxy_pending_bytes 2048
tproxy_sessions_created_total 10
tproxy_sessions_closed_total 8
tproxy_bytes_up_total 1000
tproxy_bytes_down_total 5000
`
	ingress := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stats":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(testSnapshot()))
		case "/readyz":
			_, _ = w.Write([]byte("ready\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ingress.Close()
	tproxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(metricsText))
	}))
	defer tproxy.Close()

	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"limits":{"max_sessions_global":128,"max_streams_global":4096,"max_pending_global":536870912}}`), 0600); err != nil {
		t.Fatal(err)
	}
	collector := NewCollector(Options{
		IngressBase: ingress.URL + "/",
		TProxyBase:  tproxy.URL,
		ConfigPath:  configPath,
	})
	data := collector.Fetch(context.Background())
	if data.Ingress == nil || data.IngressError != "" {
		t.Fatalf("ingress fetch failed: err=%q", data.IngressError)
	}
	if data.Ingress.PublicHost != "proxy.example.com" || len(data.Ingress.ActiveSessions) != 1 {
		t.Fatalf("snapshot = %+v", data.Ingress)
	}
	if data.Relay == nil || data.RelayError != "" || data.Relay.SessionsLive != 2 || data.Relay.BytesDown != 5000 {
		t.Fatalf("relay = %+v err=%q", data.Relay, data.RelayError)
	}
	if !data.Ready || data.ReadyStatus != 200 || data.ReadyError != "" {
		t.Fatalf("ready = %v status=%d err=%q", data.Ready, data.ReadyStatus, data.ReadyError)
	}
	if data.Limits == nil || data.Limits.MaxSessionsGlobal != 128 || data.Limits.MaxPendingGlobal != 536870912 {
		t.Fatalf("limits = %+v err=%q", data.Limits, data.LimitsError)
	}
	if data.System.CPUs == 0 || data.System.OS == "" {
		t.Fatalf("system info = %+v", data.System)
	}
}

func TestCollectorFetchFailures(t *testing.T) {
	ingress := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stats":
			http.Error(w, "nope", http.StatusInternalServerError)
		case "/readyz":
			http.Error(w, "backend unavailable", http.StatusServiceUnavailable)
		}
	}))
	defer ingress.Close()
	tproxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not prometheus</html>"))
	}))
	defer tproxy.Close()

	collector := NewCollector(Options{
		IngressBase: ingress.URL,
		TProxyBase:  tproxy.URL,
		ConfigPath:  filepath.Join(t.TempDir(), "missing.json"),
	})
	data := collector.Fetch(context.Background())
	if data.Ingress != nil || !strings.Contains(data.IngressError, "HTTP 500") {
		t.Fatalf("ingress error = %q", data.IngressError)
	}
	if data.Ready || data.ReadyStatus != 503 {
		t.Fatalf("ready = %v status=%d err=%q", data.Ready, data.ReadyStatus, data.ReadyError)
	}
	if data.Relay != nil || data.RelayError == "" {
		t.Fatalf("relay error = %q", data.RelayError)
	}
	if data.Limits != nil || data.LimitsError != "" {
		t.Fatalf("missing config should be ignored: limits=%+v err=%q", data.Limits, data.LimitsError)
	}
}

func TestCollectorRejectsUnsupportedSchema(t *testing.T) {
	ingress := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stats":
			_, _ = w.Write([]byte(`{"schema_version":999}`))
		case "/readyz":
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ingress.Close()
	collector := NewCollector(Options{IngressBase: ingress.URL, TProxyBase: ingress.URL})
	data := collector.Fetch(context.Background())
	if data.Ingress != nil || !strings.Contains(data.IngressError, "unsupported /stats schema") {
		t.Fatalf("schema error = %q", data.IngressError)
	}
}

func TestNormalizeBase(t *testing.T) {
	cases := []struct {
		in, fallback, want string
	}{
		{"", "http://127.0.0.1:8084", "http://127.0.0.1:8084"},
		{"127.0.0.1:8084/", "http://fallback", "http://127.0.0.1:8084"},
		{"http://127.0.0.1:8084/", "x", "http://127.0.0.1:8084"},
		{" https://example.test/base/ ", "x", "https://example.test/base"},
	}
	for _, tc := range cases {
		if got := normalizeBase(tc.in, tc.fallback); got != tc.want {
			t.Errorf("normalizeBase(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWritePlainReport(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	data := sampleData(now, 1)
	var out bytes.Buffer
	if err := WritePlainReport(&out, data, Options{Version: "0.2.0"}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"keenetic-tg-webproxy 0.2.0",
		"status: online",
		"Active WebSocket sessions (2)",
		"a1b2c3d4",
		"Recently closed sessions (2)",
		"Clients (2)",
		"Events (3",
		"ws_open",
		"Relay limits:",
		"Debian GNU/Linux 12",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("plain report missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\x1b") {
		t.Fatalf("plain report contains escape sequences:\n%q", text)
	}
}
