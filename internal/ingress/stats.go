package ingress

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"keenetic-tg-webproxy/internal/monitor"
)

const (
	maxTrackedClients = 512
	maxClosedSessions = 50
	maxStatsEvents    = 200
	maxUserAgentLen   = 96
	maxIPLen          = 64
	maxDetailLen      = 240
)

type activeSession struct {
	session   monitor.Session
	clientKey string
}

type clientState struct {
	snapshot monitor.Client
}

// statsCollector tracks connection, request, session, and client aggregates
// for the local monitoring endpoints. It never stores request paths, query
// strings, bridge capabilities, tokens, or raw User-Agent control characters.
type statsCollector struct {
	mu      sync.Mutex
	cfg     Config
	started time.Time

	connActive int64
	connTotal  uint64

	httpActive        int64
	httpRequestsTotal uint64
	resp1xx           uint64
	resp2xx           uint64
	resp3xx           uint64
	resp4xx           uint64
	resp5xx           uint64
	httpBytesOut      uint64
	siteReqs          uint64
	bridgeReqs        uint64
	sessionReqs       uint64
	sessionIssued     uint64
	carrierReqs       uint64
	wsReqs            uint64
	otherReqs         uint64

	wsOpenedTotal uint64
	wsClosedTotal uint64
	wsUp          uint64
	wsDown        uint64

	rawConns  uint64
	rawActive int64
	rawUp     uint64
	rawDown   uint64

	proxyErrors uint64
	seq         uint64

	active  map[string]*activeSession
	clients map[string]*clientState
	closed  []monitor.ClosedSession
	events  []monitor.Event
}

func newStatsCollector(cfg Config) *statsCollector {
	return &statsCollector{
		cfg:     cfg,
		started: time.Now().UTC(),
		active:  make(map[string]*activeSession),
		clients: make(map[string]*clientState),
	}
}

func (s *statsCollector) connOpened() {
	s.mu.Lock()
	s.connActive++
	s.connTotal++
	s.mu.Unlock()
}

func (s *statsCollector) connClosed() {
	s.mu.Lock()
	if s.connActive > 0 {
		s.connActive--
	}
	s.mu.Unlock()
}

func (s *statsCollector) serviceStarted() {
	s.mu.Lock()
	s.addEventLocked("info", "service_started", "", "", "listen="+sanitizeLabel(s.cfg.Listen, maxDetailLen))
	s.mu.Unlock()
}

func (s *statsCollector) serviceStopped() {
	s.mu.Lock()
	s.addEventLocked("info", "service_stopped", "", "", "")
	s.mu.Unlock()
}

// sanitizeLabel converts arbitrary text into printable ASCII and truncates it
// to max characters. This keeps JSON snapshots single-line and prevents ANSI
// escape sequences from reaching a terminal.
func sanitizeLabel(value string, max int) string {
	if max <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(minInt(len(value), max))
	for _, r := range value {
		if b.Len() >= max {
			break
		}
		switch {
		case r >= 0x20 && r <= 0x7e:
			b.WriteByte(byte(r))
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteByte(' ')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (s *statsCollector) getClientLocked(ip, ua string) *clientState {
	key := ip + "\x00" + ua
	now := time.Now().UTC()
	if existing, ok := s.clients[key]; ok {
		existing.snapshot.LastSeen = now
		return existing
	}
	if len(s.clients) >= maxTrackedClients {
		var oldestKey string
		var oldest time.Time
		for k, c := range s.clients {
			if c.snapshot.ActiveWS != 0 || c.snapshot.ActiveRaw != 0 {
				continue
			}
			if oldestKey == "" || c.snapshot.LastSeen.Before(oldest) {
				oldestKey = k
				oldest = c.snapshot.LastSeen
			}
		}
		if oldestKey == "" {
			return nil
		}
		delete(s.clients, oldestKey)
	}
	client := &clientState{snapshot: monitor.Client{
		IP:        ip,
		UserAgent: ua,
		FirstSeen: now,
		LastSeen:  now,
	}}
	s.clients[key] = client
	return client
}

func (s *statsCollector) beginHTTP(ip, ua, method, route string) *httpRequestTrack {
	ip = sanitizeLabel(ip, maxIPLen)
	ua = sanitizeLabel(ua, maxUserAgentLen)
	now := time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.httpActive++
	s.httpRequestsTotal++
	client := s.getClientLocked(ip, ua)
	if client != nil {
		client.snapshot.HTTPRequests++
		client.snapshot.LastSeen = now
	}
	switch route {
	case "site":
		s.siteReqs++
		if client != nil {
			client.snapshot.SiteRequests++
		}
	case "bridge":
		s.bridgeReqs++
		if client != nil {
			client.snapshot.BridgeRequests++
		}
	case "session":
		s.sessionReqs++
		if client != nil {
			client.snapshot.SessionRequests++
		}
	case "carrier":
		s.carrierReqs++
	case "ws":
		s.wsReqs++
	default:
		route = "other"
		s.otherReqs++
	}
	return &httpRequestTrack{
		stats:     s,
		ip:        ip,
		ua:        ua,
		method:    method,
		route:     route,
		clientKey: ip + "\x00" + ua,
	}
}

func (s *statsCollector) addEventLocked(level, kind, ip, sessionID, detail string) {
	event := monitor.Event{
		Time:      time.Now().UTC(),
		Level:     level,
		Kind:      kind,
		ClientIP:  sanitizeLabel(ip, maxIPLen),
		SessionID: sanitizeLabel(sessionID, 32),
		Detail:    sanitizeLabel(detail, maxDetailLen),
	}
	s.events = append(s.events, event)
	if len(s.events) > maxStatsEvents {
		tail := append([]monitor.Event(nil), s.events[len(s.events)-maxStatsEvents:]...)
		s.events = tail
	}
}

func (s *statsCollector) addEvent(level, kind, ip, sessionID, detail string) {
	s.mu.Lock()
	s.addEventLocked(level, kind, ip, sessionID, detail)
	s.mu.Unlock()
}

func (s *statsCollector) proxyError(class, ip string) {
	s.mu.Lock()
	s.proxyErrors++
	s.addEventLocked("warn", "http_proxy_error", ip, "", "class="+sanitizeLabel(class, 32))
	s.mu.Unlock()
}

func (s *statsCollector) rawDialError(ip string) {
	s.mu.Lock()
	s.addEventLocked("warn", "raw_dial_error", ip, "", "backend dial failed")
	s.mu.Unlock()
}

type rawTracker struct {
	stats     *statsCollector
	clientKey string
	once      sync.Once
}

func (s *statsCollector) rawOpened(ip string) *rawTracker {
	ip = sanitizeLabel(ip, maxIPLen)
	now := time.Now().UTC()
	s.mu.Lock()
	s.rawConns++
	s.rawActive++
	clientKey := ip + "\x00"
	if client := s.getClientLocked(ip, ""); client != nil {
		client.snapshot.ActiveRaw++
		client.snapshot.RawConnections++
		client.snapshot.LastSeen = now
	}
	s.mu.Unlock()
	return &rawTracker{stats: s, clientKey: clientKey}
}

func (t *rawTracker) addUp(n uint64) {
	if n == 0 {
		return
	}
	t.stats.mu.Lock()
	t.stats.rawUp += n
	if client := t.stats.clients[t.clientKey]; client != nil {
		client.snapshot.BytesUp += n
		client.snapshot.LastSeen = time.Now().UTC()
	}
	t.stats.mu.Unlock()
}

func (t *rawTracker) addDown(n uint64) {
	if n == 0 {
		return
	}
	t.stats.mu.Lock()
	t.stats.rawDown += n
	if client := t.stats.clients[t.clientKey]; client != nil {
		client.snapshot.BytesDown += n
		client.snapshot.LastSeen = time.Now().UTC()
	}
	t.stats.mu.Unlock()
}

func (t *rawTracker) close() {
	t.once.Do(func() {
		t.stats.mu.Lock()
		if t.stats.rawActive > 0 {
			t.stats.rawActive--
		}
		if client := t.stats.clients[t.clientKey]; client != nil {
			if client.snapshot.ActiveRaw > 0 {
				client.snapshot.ActiveRaw--
			}
			client.snapshot.LastSeen = time.Now().UTC()
		}
		t.stats.mu.Unlock()
	})
}

func (s *statsCollector) wsBytes(key, clientKey string, up, down uint64) {
	if up == 0 && down == 0 {
		return
	}
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if session, ok := s.active[key]; ok {
		session.session.BytesUp += up
		session.session.BytesDown += down
		session.session.LastActivityAt = now
	}
	s.wsUp += up
	s.wsDown += down
	if client := s.clients[clientKey]; client != nil {
		client.snapshot.BytesUp += up
		client.snapshot.BytesDown += down
		client.snapshot.LastSeen = now
	}
}

func (s *statsCollector) wsClosed(key, clientKey string) {
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.active[key]
	if !ok {
		return
	}
	delete(s.active, key)
	s.wsClosedTotal++
	if client := s.clients[clientKey]; client != nil {
		if client.snapshot.ActiveWS > 0 {
			client.snapshot.ActiveWS--
		}
		client.snapshot.LastSeen = now
	}
	closed := monitor.ClosedSession{
		ID:              session.session.ID,
		ClientIP:        session.session.ClientIP,
		UserAgent:       session.session.UserAgent,
		OpenedAt:        session.session.OpenedAt,
		ClosedAt:        now,
		DurationSeconds: now.Sub(session.session.OpenedAt).Seconds(),
		BytesUp:         session.session.BytesUp,
		BytesDown:       session.session.BytesDown,
	}
	s.closed = append(s.closed, closed)
	if len(s.closed) > maxClosedSessions {
		s.closed = append([]monitor.ClosedSession(nil), s.closed[len(s.closed)-maxClosedSessions:]...)
	}
	s.addEventLocked("info", "ws_close", session.session.ClientIP, session.session.ID,
		fmt.Sprintf("dur=%s up=%s down=%s",
			monitor.HumanDuration(closed.DurationSeconds),
			monitor.HumanBytesU(closed.BytesUp),
			monitor.HumanBytesU(closed.BytesDown)))
}

func wsSessionHash(protocolHeader string) string {
	for _, part := range strings.Split(protocolHeader, ",") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "tproxy-v1.") {
			continue
		}
		token := strings.TrimPrefix(part, "tproxy-v1.")
		if token == "" {
			continue
		}
		sum := sha256.Sum256([]byte(token))
		return hex.EncodeToString(sum[:4])
	}
	return ""
}

func classifyRoute(r *http.Request) string {
	if r == nil || r.URL == nil {
		return "other"
	}
	switch r.URL.Path {
	case "/api/v1/ws":
		return "ws"
	case "/api/v1/session":
		return "session"
	case "/api/v1/up", "/api/v1/down":
		return "carrier"
	}
	if r.URL.Path == "/" && strings.Contains(r.URL.RawQuery, "bridge=") {
		return "bridge"
	}
	return "site"
}

func (s *statsCollector) snapshot() monitor.Snapshot {
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := monitor.Snapshot{
		SchemaVersion: monitor.SchemaVersion,
		GeneratedAt:   now,
		StartedAt:     s.started,
		UptimeSeconds: now.Sub(s.started).Seconds(),
		Version:       sanitizeLabel(s.cfg.Version, 32),
		PublicHost:    s.cfg.PublicHost,
		Listen:        s.cfg.Listen,
		HTTPBackend:   s.cfg.HTTPBackend,
		RawBackend:    s.cfg.RawBackend,
		Counters: monitor.Counters{
			ConnectionsActive:    s.connActive,
			ConnectionsTotal:     s.connTotal,
			HTTPActive:           s.httpActive,
			HTTPRequestsTotal:    s.httpRequestsTotal,
			HTTPResponses1xx:     s.resp1xx,
			HTTPResponses2xx:     s.resp2xx,
			HTTPResponses3xx:     s.resp3xx,
			HTTPResponses4xx:     s.resp4xx,
			HTTPResponses5xx:     s.resp5xx,
			HTTPBytesOutTotal:    s.httpBytesOut,
			SiteRequestsTotal:    s.siteReqs,
			BridgeRequestsTotal:  s.bridgeReqs,
			SessionRequestsTotal: s.sessionReqs,
			SessionIssuedTotal:   s.sessionIssued,
			CarrierRequestsTotal: s.carrierReqs,
			WSRequestsTotal:      s.wsReqs,
			OtherRequestsTotal:   s.otherReqs,
			WSOpenedTotal:        s.wsOpenedTotal,
			WSClosedTotal:        s.wsClosedTotal,
			WSActive:             int64(len(s.active)),
			WSBytesUpTotal:       s.wsUp,
			WSBytesDownTotal:     s.wsDown,
			RawConnectionsTotal:  s.rawConns,
			RawActive:            s.rawActive,
			RawBytesUpTotal:      s.rawUp,
			RawBytesDownTotal:    s.rawDown,
			ProxyErrorsTotal:     s.proxyErrors,
			ClientCount:          len(s.clients),
		},
	}

	snapshot.ActiveSessions = make([]monitor.Session, 0, len(s.active))
	for _, session := range s.active {
		snapshot.ActiveSessions = append(snapshot.ActiveSessions, session.session)
	}
	sort.Slice(snapshot.ActiveSessions, func(i, j int) bool {
		a, b := snapshot.ActiveSessions[i], snapshot.ActiveSessions[j]
		if !a.OpenedAt.Equal(b.OpenedAt) {
			return a.OpenedAt.Before(b.OpenedAt)
		}
		return a.ID < b.ID
	})

	snapshot.RecentSessions = make([]monitor.ClosedSession, 0, len(s.closed))
	for i := len(s.closed) - 1; i >= 0; i-- {
		snapshot.RecentSessions = append(snapshot.RecentSessions, s.closed[i])
	}

	snapshot.Clients = make([]monitor.Client, 0, len(s.clients))
	for _, client := range s.clients {
		snapshot.Clients = append(snapshot.Clients, client.snapshot)
	}
	sort.Slice(snapshot.Clients, func(i, j int) bool {
		a, b := snapshot.Clients[i], snapshot.Clients[j]
		if !a.LastSeen.Equal(b.LastSeen) {
			return a.LastSeen.After(b.LastSeen)
		}
		if a.IP != b.IP {
			return a.IP < b.IP
		}
		return a.UserAgent < b.UserAgent
	})

	snapshot.Events = make([]monitor.Event, 0, len(s.events))
	for i := len(s.events) - 1; i >= 0; i-- {
		snapshot.Events = append(snapshot.Events, s.events[i])
	}
	return snapshot
}

func (s *statsCollector) metricsText() string {
	c := s.snapshot().Counters
	var b strings.Builder
	fmt.Fprintf(&b,
		"# TYPE tgwebproxy_ingress_connections_active gauge\n"+
			"tgwebproxy_ingress_connections_active %d\n"+
			"tgwebproxy_ingress_connections_total %d\n"+
			"# TYPE tgwebproxy_ingress_http_active gauge\n"+
			"tgwebproxy_ingress_http_active %d\n"+
			"tgwebproxy_ingress_http_requests_total %d\n"+
			"tgwebproxy_ingress_http_responses_1xx_total %d\n"+
			"tgwebproxy_ingress_http_responses_2xx_total %d\n"+
			"tgwebproxy_ingress_http_responses_3xx_total %d\n"+
			"tgwebproxy_ingress_http_responses_4xx_total %d\n"+
			"tgwebproxy_ingress_http_responses_5xx_total %d\n"+
			"tgwebproxy_ingress_http_bytes_out_total %d\n"+
			"tgwebproxy_ingress_site_requests_total %d\n"+
			"tgwebproxy_ingress_bridge_requests_total %d\n"+
			"tgwebproxy_ingress_session_requests_total %d\n"+
			"tgwebproxy_ingress_session_issued_total %d\n"+
			"tgwebproxy_ingress_carrier_requests_total %d\n"+
			"tgwebproxy_ingress_ws_requests_total %d\n"+
			"tgwebproxy_ingress_ws_active %d\n"+
			"tgwebproxy_ingress_ws_opened_total %d\n"+
			"tgwebproxy_ingress_ws_closed_total %d\n"+
			"tgwebproxy_ingress_ws_bytes_up_total %d\n"+
			"tgwebproxy_ingress_ws_bytes_down_total %d\n"+
			"tgwebproxy_ingress_raw_active %d\n"+
			"tgwebproxy_ingress_raw_connections_total %d\n"+
			"tgwebproxy_ingress_raw_bytes_up_total %d\n"+
			"tgwebproxy_ingress_raw_bytes_down_total %d\n"+
			"tgwebproxy_ingress_bytes_up_total %d\n"+
			"tgwebproxy_ingress_bytes_down_total %d\n"+
			"tgwebproxy_ingress_proxy_errors_total %d\n"+
			"tgwebproxy_ingress_clients_tracked %d\n",
		c.ConnectionsActive, c.ConnectionsTotal,
		c.HTTPActive, c.HTTPRequestsTotal,
		c.HTTPResponses1xx, c.HTTPResponses2xx, c.HTTPResponses3xx, c.HTTPResponses4xx, c.HTTPResponses5xx,
		c.HTTPBytesOutTotal,
		c.SiteRequestsTotal, c.BridgeRequestsTotal, c.SessionRequestsTotal, c.SessionIssuedTotal,
		c.CarrierRequestsTotal, c.WSRequestsTotal,
		c.WSActive, c.WSOpenedTotal, c.WSClosedTotal, c.WSBytesUpTotal, c.WSBytesDownTotal,
		c.RawActive, c.RawConnectionsTotal, c.RawBytesUpTotal, c.RawBytesDownTotal,
		c.WSBytesUpTotal+c.RawBytesUpTotal, c.WSBytesDownTotal+c.RawBytesDownTotal,
		c.ProxyErrorsTotal, c.ClientCount,
	)
	return b.String()
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	body, err := json.Marshal(s.stats.snapshot())
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(body, '\n'))
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(s.stats.metricsText()))
}
