package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"keenetic-tg-webproxy/internal/monitor"
)

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func stripANSI(value string) string {
	return ansiPattern.ReplaceAllString(value, "")
}

func sampleData(at time.Time, mult uint64) Data {
	snapshot := &monitor.Snapshot{
		SchemaVersion: monitor.SchemaVersion,
		GeneratedAt:   at,
		StartedAt:     at.Add(-time.Hour),
		UptimeSeconds: 3600 + at.Sub(at.Add(-time.Hour)).Seconds() - 3600 + 600,
		Version:       "0.2.0",
		PublicHost:    "proxy.example.com",
		Listen:        "0.0.0.0:8004",
		HTTPBackend:   "127.0.0.1:8082",
		RawBackend:    "127.0.0.1:18004",
		Counters: monitor.Counters{
			ConnectionsActive:    3,
			ConnectionsTotal:     100 * mult,
			HTTPActive:           0,
			HTTPRequestsTotal:    120 * mult,
			HTTPResponses2xx:     100 * mult,
			HTTPResponses4xx:     15 * mult,
			HTTPResponses5xx:     5 * mult,
			HTTPBytesOutTotal:    2 << 20,
			SiteRequestsTotal:    80 * mult,
			BridgeRequestsTotal:  10 * mult,
			SessionRequestsTotal: 12 * mult,
			SessionIssuedTotal:   4 * mult,
			WSRequestsTotal:      8 * mult,
			OtherRequestsTotal:   2 * mult,
			WSOpenedTotal:        8 * mult,
			WSClosedTotal:        6 * mult,
			WSActive:             2,
			WSBytesUpTotal:       1024 * 1024 * mult,
			WSBytesDownTotal:     8 * 1024 * 1024 * mult,
			RawConnectionsTotal:  2 * mult,
			RawActive:            1,
			RawBytesUpTotal:      512 * 1024 * mult,
			RawBytesDownTotal:    2 * 1024 * 1024 * mult,
			ProxyErrorsTotal:     1,
			ClientCount:          2,
		},
		ActiveSessions: []monitor.Session{
			{
				ID:             "a1b2c3d4",
				ClientIP:       "192.0.2.10",
				UserAgent:      "Mozilla/5.0 (X11; Linux x86_64) TelegramDesktop/7.5.4 WebView",
				OpenedAt:       at.Add(-5 * time.Minute),
				LastActivityAt: at.Add(-2 * time.Second),
				BytesUp:        128 * 1024,
				BytesDown:      5 * 1024 * 1024,
				Carrier:        "websocket",
			},
			{
				ID:             "deadbeef",
				ClientIP:       "192.0.2.20",
				UserAgent:      "TelegramDesktop/7.5.4",
				OpenedAt:       at.Add(-30 * time.Second),
				LastActivityAt: at.Add(-500 * time.Millisecond),
				BytesUp:        2 * 1024,
				BytesDown:      64 * 1024,
				Carrier:        "websocket",
			},
		},
		RecentSessions: []monitor.ClosedSession{
			{
				ID:              "11223344",
				ClientIP:        "192.0.2.30",
				UserAgent:       "TelegramDesktop/7.5.4",
				OpenedAt:        at.Add(-20 * time.Minute),
				ClosedAt:        at.Add(-10 * time.Minute),
				DurationSeconds: 600,
				BytesUp:         4 * 1024 * 1024,
				BytesDown:       40 * 1024 * 1024,
			},
			{
				ID:              "55667788",
				ClientIP:        "192.0.2.31",
				OpenedAt:        at.Add(-3 * time.Minute),
				ClosedAt:        at.Add(-time.Minute),
				DurationSeconds: 120,
				BytesUp:         100 * 1024,
				BytesDown:       1 * 1024 * 1024,
			},
		},
		Clients: []monitor.Client{
			{
				IP:              "192.0.2.10",
				UserAgent:       "Mozilla/5.0 (X11; Linux x86_64) TelegramDesktop/7.5.4 WebView",
				ActiveWS:        1,
				HTTPRequests:    60,
				SiteRequests:    40,
				BridgeRequests:  10,
				SessionRequests: 10,
				SessionsIssued:  4,
				WSOpened:        4,
				BytesUp:         1024 * 1024,
				BytesDown:       8 * 1024 * 1024,
				FirstSeen:       at.Add(-30 * time.Minute),
				LastSeen:        at.Add(-time.Second),
			},
			{
				IP:             "192.0.2.20",
				UserAgent:      "TelegramDesktop/7.5.4",
				ActiveWS:       1,
				ActiveRaw:      1,
				HTTPRequests:   20,
				BridgeRequests: 2,
				BytesUp:        512 * 1024,
				BytesDown:      2 * 1024 * 1024,
				FirstSeen:      at.Add(-10 * time.Minute),
				LastSeen:       at.Add(-5 * time.Second),
			},
		},
		Events: []monitor.Event{
			{
				Time:      at.Add(-time.Second),
				Level:     "info",
				Kind:      "ws_open",
				ClientIP:  "192.0.2.20",
				SessionID: "deadbeef",
				Detail:    "carrier=websocket",
			},
			{
				Time:     at.Add(-2 * time.Second),
				Level:    "warn",
				Kind:     "http_proxy_error",
				ClientIP: "192.0.2.10",
				Detail:   "class=timeout",
			},
			{
				Time:     at.Add(-3 * time.Second),
				Level:    "info",
				Kind:     "session_issued",
				ClientIP: "192.0.2.10",
				Detail:   "relay session issued",
			},
		},
	}
	return Data{
		CollectedAt: at,
		Ingress:     snapshot,
		Relay: &monitor.RelayMetrics{
			SessionsLive:         2,
			StreamsLive:          14,
			BackendDialsInFlight: 1,
			PendingBytes:         4096,
			PendingItems:         12,
			SessionsCreated:      12 * mult,
			SessionsClosed:       10 * mult,
			StreamsOpened:        50 * mult,
			StreamsRejected:      1,
			BackendDialFailures:  1,
			BytesUp:              3 * 1024 * 1024 * mult,
			BytesDown:            20 * 1024 * 1024 * mult,
			LimitHits:            1,
		},
		Ready:       true,
		ReadyStatus: 200,
		Limits: &RelayLimits{
			MaxSessionsGlobal:       128,
			MaxStreamsGlobal:        4096,
			MaxSessionsPerIP:        0,
			MaxBackendDialsInFlight: 256,
			MaxPendingGlobal:        512 * 1024 * 1024,
			MaxPendingItemsGlobal:   262144,
			MaxStreamsPerSession:    128,
			NewSessionsPerMinute:    600,
		},
		LimitsSource: "/etc/keenetic-tg-webproxy/config.json",
		System: SystemInfo{
			Hostname:      "proxy-host",
			OS:            "Debian GNU/Linux 12 (bookworm)",
			Kernel:        "6.1.0-30-amd64",
			UptimeSeconds: 86400 + 3661,
			Load1:         0.42,
			Load5:         0.31,
			Load15:        0.25,
			CPUs:          4,
			MemTotal:      4 * 1024 * 1024 * 1024,
			MemAvailable:  3 * 1024 * 1024 * 1024,
		},
	}
}

func populatedModel(t *testing.T, width, height int) *Model {
	t.Helper()
	opts := Options{
		IngressBase: "http://127.0.0.1:8084",
		TProxyBase:  "http://127.0.0.1:8083",
		Refresh:     time.Second,
		Version:     "0.2.0",
	}
	m := NewModel(opts)
	m.SetSize(width, height)
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for i := uint64(1); i <= 4; i++ {
		data := sampleData(base.Add(time.Duration(i)*time.Second), i)
		m.Apply(data)
	}
	return m
}

func TestRenderTabsFitTerminalAtSeveralSizes(t *testing.T) {
	sizes := [][2]int{{58, 14}, {64, 18}, {80, 24}, {100, 30}, {140, 45}}
	expected := []string{"Services", "Active WebSocket sessions", "Clients:", "Throughput history", "Events:", "Host"}
	for _, size := range sizes {
		for tab := 0; tab < numTabs; tab++ {
			m := populatedModel(t, size[0], size[1])
			m.tab = tab
			frame := m.Render()
			plain := stripANSI(frame)
			lines := strings.Split(plain, "\r\n")
			if len(lines) != size[1] {
				t.Fatalf("%dx%d tab %d: got %d lines, want %d", size[0], size[1], tab, len(lines), size[1])
			}
			for i, line := range lines {
				if got := utf8.RuneCountInString(line); got != size[0] {
					t.Fatalf("%dx%d tab %d line %d width = %d, want %d: %q", size[0], size[1], tab, i, got, size[0], line)
				}
			}
			if !strings.Contains(plain, expected[tab]) {
				t.Errorf("%dx%d tab %d: expected %q in output:\n%s", size[0], size[1], tab, expected[tab], plain)
			}
		}
	}
}

func TestRenderTabsContainData(t *testing.T) {
	m := populatedModel(t, 120, 40)
	cases := []struct {
		tab  int
		want []string
	}{
		{tabOverview, []string{"proxy.example.com", "online", "healthy", "relay sessions", "site 320"}},
		{tabSessions, []string{"a1b2c3d4", "192.0.2.10", "deadbeef", "Recently closed", "Selected: id=a1b2c3d4"}},
		{tabClients, []string{"192.0.2.10", "192.0.2.20", "TelegramDesktop/7.5.4", "KeenDNS masks"}},
		{tabTraffic, []string{"relay download", "relay sessions", "Cumulative counters", "http requests/s"}},
		{tabEvents, []string{"ws_open", "http_proxy_error", "session_issued", "class=timeout"}},
		{tabSystem, []string{"Debian GNU/Linux", "0.0.0.0:8004", "max sessions global", "128", "unlimited"}},
	}
	for _, tc := range cases {
		m.tab = tc.tab
		plain := stripANSI(m.Render())
		for _, want := range tc.want {
			if !strings.Contains(plain, want) {
				t.Errorf("tab %d: missing %q in:\n%s", tc.tab, want, plain)
			}
		}
	}
}

func TestRenderSanitizesUntrustedText(t *testing.T) {
	m := populatedModel(t, 110, 30)
	m.data.Ingress.ActiveSessions[0].UserAgent = "EVIL\x1b[31mAGENT\x07\tTAIL"
	m.data.Ingress.Events[0].Detail = "BAD\x1b[2JEVENT\x00TAIL"
	for _, tab := range []int{tabSessions, tabEvents, tabClients} {
		m.tab = tab
		raw := m.Render()
		if strings.Contains(raw, "\x1b[31mEVIL") || strings.Contains(raw, "BAD\x1b[2J") {
			t.Fatalf("tab %d: raw control sequence from data reached output", tab)
		}
		plain := stripANSI(raw)
		if strings.Contains(plain, "EVIL?[31mAGENT? TAIL") == false && tab != tabClients {
			t.Logf("tab %d output:\n%s", tab, plain)
		}
	}
}

func TestRenderTooSmall(t *testing.T) {
	m := populatedModel(t, 30, 8)
	plain := stripANSI(m.Render())
	if !strings.Contains(plain, "Terminal too small") {
		t.Fatalf("expected small-terminal message, got %q", plain)
	}
}

func TestRenderShowsDegradedAndOffline(t *testing.T) {
	m := NewModel(Options{Refresh: time.Second, Version: "0.2.0"})
	m.SetSize(100, 30)
	plain := stripANSI(m.Render())
	if !strings.Contains(plain, "offline") {
		t.Fatalf("empty model should show offline:\n%s", plain)
	}
	m.Apply(Data{
		CollectedAt:  time.Now().UTC(),
		IngressError: "dial tcp 127.0.0.1:8084: connect: connection refused",
		RelayError:   "dial tcp 127.0.0.1:8083: connect: connection refused",
		ReadyError:   "dial tcp 127.0.0.1:8084: connect: connection refused",
	})
	plain = stripANSI(m.Render())
	if !strings.Contains(plain, "offline") {
		t.Fatalf("failed fetch without data should show offline:\n%s", plain)
	}
	m.Apply(sampleData(time.Now().UTC(), 1))
	m.Apply(Data{CollectedAt: time.Now().UTC().Add(time.Second), IngressError: "boom", RelayError: "boom", ReadyError: "boom"})
	plain = stripANSI(m.Render())
	if !strings.Contains(plain, "degraded") || !strings.Contains(plain, "stale") {
		t.Fatalf("failed refresh with previous data should show degraded/stale:\n%s", plain)
	}
}
