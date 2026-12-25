package ingress

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"keenetic-tg-webproxy/internal/monitor"
)

func adminGet(t *testing.T, url string) (int, []byte) {
	t.Helper()
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func fetchSnapshot(t *testing.T, adminAddr string) monitor.Snapshot {
	t.Helper()
	status, body := adminGet(t, "http://"+adminAddr+"/stats")
	if status != http.StatusOK {
		t.Fatalf("GET /stats = %d: %s", status, body)
	}
	var snapshot monitor.Snapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		t.Fatalf("decode /stats: %v\n%s", err, body)
	}
	if snapshot.SchemaVersion != monitor.SchemaVersion {
		t.Fatalf("schema_version = %d, want %d", snapshot.SchemaVersion, monitor.SchemaVersion)
	}
	return snapshot
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if condition() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("condition was not met before timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStatsEndpointsTrackHTTP(t *testing.T) {
	var backendSawHost string
	var backendSawCapability bool
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "bridge=") {
			backendSawCapability = true
		}
		if r.URL.Path == "/api/v1/session" && r.Method == http.MethodPost {
			w.Header().Set("X-Session-Token", "must-not-be-logged")
			_, _ = io.WriteString(w, "session-ok")
			return
		}
		backendSawHost = r.Host
		_, _ = io.WriteString(w, "site-body")
	}))
	defer backend.Close()
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()

	cfg := DefaultConfig()
	cfg.HTTPBackend = backend.Listener.Addr().String()
	cfg.RawBackend = rawLn.Addr().String()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = freeAddr(t)
	cfg.Version = "test-version"
	_, addr, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	do := func(method, url, body string) int {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "192.168.1.50"
		req.Header.Set("User-Agent", "StatsTestAgent/1.0")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	if code := do(http.MethodGet, "http://"+addr+"/", ""); code != http.StatusOK {
		t.Fatalf("GET / = %d", code)
	}
	if code := do(http.MethodGet, "http://"+addr+"/?bridge=SECRET_CAPABILITY_VALUE", ""); code != http.StatusOK {
		t.Fatalf("GET bridge = %d", code)
	}
	if code := do(http.MethodPost, "http://"+addr+"/api/v1/session", "hello"); code != http.StatusOK {
		t.Fatalf("POST session = %d", code)
	}
	if !backendSawCapability || backendSawHost != "proxy.example.com" {
		t.Fatalf("backend saw capability=%v host=%q", backendSawCapability, backendSawHost)
	}

	waitFor(t, 2*time.Second, func() bool {
		return fetchSnapshot(t, cfg.AdminListen).Counters.HTTPActive == 0
	})
	snapshot := fetchSnapshot(t, cfg.AdminListen)
	c := snapshot.Counters
	if c.SiteRequestsTotal != 1 || c.BridgeRequestsTotal != 1 || c.SessionRequestsTotal != 1 {
		t.Fatalf("route counters = %+v", c)
	}
	if c.SessionIssuedTotal != 1 {
		t.Fatalf("session issued = %d, want 1", c.SessionIssuedTotal)
	}
	if c.HTTPResponses2xx != 3 {
		t.Fatalf("2xx responses = %d, want 3", c.HTTPResponses2xx)
	}
	if c.HTTPRequestsTotal != 3 || c.HTTPBytesOutTotal == 0 {
		t.Fatalf("http counters = %+v", c)
	}
	if snapshot.Version != "test-version" || snapshot.PublicHost != "proxy.example.com" {
		t.Fatalf("snapshot metadata = %q %q", snapshot.Version, snapshot.PublicHost)
	}
	if len(snapshot.Clients) != 1 {
		t.Fatalf("clients = %+v", snapshot.Clients)
	}
	clientRow := snapshot.Clients[0]
	if clientRow.IP != "127.0.0.1" || clientRow.UserAgent != "StatsTestAgent/1.0" ||
		clientRow.HTTPRequests != 3 || clientRow.BridgeRequests != 1 ||
		clientRow.SessionRequests != 1 || clientRow.SessionsIssued != 1 {
		t.Fatalf("client row = %+v", clientRow)
	}
	if len(snapshot.Events) == 0 || snapshot.Events[0].Kind != "session_issued" {
		t.Fatalf("events = %+v", snapshot.Events)
	}

	status, metrics := adminGet(t, "http://"+cfg.AdminListen+"/metrics")
	if status != http.StatusOK {
		t.Fatalf("GET /metrics = %d", status)
	}
	metricsText := string(metrics)
	for _, want := range []string{
		"tgwebproxy_ingress_http_requests_total 3",
		"tgwebproxy_ingress_session_issued_total 1",
		"tgwebproxy_ingress_bridge_requests_total 1",
	} {
		if !strings.Contains(metricsText, want) {
			t.Errorf("metrics missing %q:\n%s", want, metricsText)
		}
	}

	status, body := adminGet(t, "http://"+cfg.AdminListen+"/stats")
	if status != http.StatusOK {
		t.Fatal(status)
	}
	for _, secret := range []string{"SECRET_CAPABILITY_VALUE", "must-not-be-logged"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("/stats leaked %q", secret)
		}
	}
	if req, _ := http.NewRequest(http.MethodPost, "http://"+cfg.AdminListen+"/stats", nil); req != nil {
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("POST /stats = %d, want 405", resp.StatusCode)
		}
	}
}

func TestStatsWebSocketSessionLifecycle(t *testing.T) {
	echoBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ws" {
			http.NotFound(w, r)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijacker", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\n" +
			"Upgrade: websocket\r\nConnection: Upgrade\r\n" +
			"Sec-WebSocket-Protocol: " + r.Header.Get("Sec-WebSocket-Protocol") + "\r\n\r\n")
		_ = rw.Flush()
		_, _ = io.Copy(conn, rw.Reader)
	}))
	defer echoBackend.Close()
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()

	cfg := DefaultConfig()
	cfg.HTTPBackend = echoBackend.Listener.Addr().String()
	cfg.RawBackend = rawLn.Addr().String()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = freeAddr(t)
	_, addr, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	const sessionToken = "SECRET_SESSION_TOKEN_1234567890"
	clientConn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = clientConn.SetDeadline(time.Now().Add(5 * time.Second))
	request := "GET /api/v1/ws HTTP/1.1\r\n" +
		"Host: 192.168.1.50\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"User-Agent: TestAgent/1.0 (\xc3\xa9)\r\n" +
		"Sec-WebSocket-Protocol: tproxy-v1." + sessionToken + "\r\n\r\n"
	if _, err := io.WriteString(clientConn, request); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(clientConn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statusLine, "101") {
		t.Fatalf("upgrade status = %q", statusLine)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	if _, err := clientConn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(reader, echo); err != nil {
		t.Fatal(err)
	}
	if string(echo) != "ping" {
		t.Fatalf("echo = %q", echo)
	}

	wantID := wsSessionHash("tproxy-v1." + sessionToken)
	if len(wantID) != 8 {
		t.Fatalf("hash id = %q", wantID)
	}
	var snapshot monitor.Snapshot
	waitFor(t, 2*time.Second, func() bool {
		snapshot = fetchSnapshot(t, cfg.AdminListen)
		return snapshot.Counters.WSActive == 1 && len(snapshot.ActiveSessions) == 1 &&
			snapshot.ActiveSessions[0].BytesUp >= 4 && snapshot.ActiveSessions[0].BytesDown >= 4
	})
	if snapshot.ActiveSessions[0].ID != wantID {
		t.Fatalf("session ID = %q, want %q", snapshot.ActiveSessions[0].ID, wantID)
	}
	if snapshot.ActiveSessions[0].ClientIP != "127.0.0.1" || snapshot.ActiveSessions[0].Carrier != "websocket" {
		t.Fatalf("session = %+v", snapshot.ActiveSessions[0])
	}
	if snapshot.ActiveSessions[0].UserAgent != "TestAgent/1.0 (?)" {
		t.Fatalf("sanitized User-Agent = %q", snapshot.ActiveSessions[0].UserAgent)
	}
	if snapshot.Counters.WSOpenedTotal != 1 || snapshot.Counters.HTTPResponses1xx != 1 || snapshot.Counters.HTTPActive != 0 {
		t.Fatalf("counters after upgrade = %+v", snapshot.Counters)
	}
	if len(snapshot.Clients) != 1 || snapshot.Clients[0].ActiveWS != 1 || snapshot.Clients[0].WSOpened != 1 {
		t.Fatalf("clients = %+v", snapshot.Clients)
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), sessionToken) {
		t.Fatalf("/stats leaked the WebSocket session token: %s", raw)
	}

	_ = clientConn.Close()
	waitFor(t, 3*time.Second, func() bool {
		snapshot = fetchSnapshot(t, cfg.AdminListen)
		return snapshot.Counters.WSActive == 0 && len(snapshot.RecentSessions) == 1 &&
			snapshot.Counters.ConnectionsActive == 0
	})
	closed := snapshot.RecentSessions[0]
	if closed.ID != wantID || closed.BytesUp < 4 || closed.BytesDown < 4 {
		t.Fatalf("closed session = %+v", closed)
	}
	if snapshot.Counters.WSClosedTotal != 1 || snapshot.Counters.WSOpenedTotal != 1 {
		t.Fatalf("ws counters = %+v", snapshot.Counters)
	}
	if len(snapshot.Clients) != 1 || snapshot.Clients[0].ActiveWS != 0 || snapshot.Clients[0].BytesUp < 4 {
		t.Fatalf("client after close = %+v", snapshot.Clients)
	}
	var sawOpen, sawClose bool
	for _, event := range snapshot.Events {
		if event.Kind == "ws_open" {
			sawOpen = true
		}
		if event.Kind == "ws_close" && event.SessionID == wantID {
			sawClose = true
		}
	}
	if !sawOpen || !sawClose {
		t.Fatalf("events = %+v", snapshot.Events)
	}
	_, metrics := adminGet(t, "http://"+cfg.AdminListen+"/metrics")
	if !strings.Contains(string(metrics), "tgwebproxy_ingress_ws_opened_total 1") ||
		!strings.Contains(string(metrics), "tgwebproxy_ingress_ws_closed_total 1") ||
		!strings.Contains(string(metrics), "tgwebproxy_ingress_ws_active 0") {
		t.Fatalf("metrics = %s", metrics)
	}
}

func TestStatsRawConnections(t *testing.T) {
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()
	go func() {
		for {
			conn, err := rawLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						_, _ = c.Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer backend.Close()

	cfg := DefaultConfig()
	cfg.HTTPBackend = backend.Listener.Addr().String()
	cfg.RawBackend = rawLn.Addr().String()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = freeAddr(t)
	_, addr, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte{0x01, 0x02, 0x03, 0x04, 0x05}); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 5)
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatal(err)
	}
	if string(reply) != "\x01\x02\x03\x04\x05" {
		t.Fatalf("reply = %q", reply)
	}

	var snapshot monitor.Snapshot
	waitFor(t, 2*time.Second, func() bool {
		snapshot = fetchSnapshot(t, cfg.AdminListen)
		return snapshot.Counters.RawActive == 1 && snapshot.Counters.RawBytesUpTotal >= 5 && snapshot.Counters.RawBytesDownTotal >= 5
	})
	if snapshot.Counters.ConnectionsActive != 1 || snapshot.Counters.RawConnectionsTotal != 1 {
		t.Fatalf("connection counters = %+v", snapshot.Counters)
	}
	if len(snapshot.Clients) != 1 || snapshot.Clients[0].ActiveRaw != 1 || snapshot.Clients[0].RawConnections != 1 {
		t.Fatalf("clients = %+v", snapshot.Clients)
	}
	_ = conn.Close()
	waitFor(t, 2*time.Second, func() bool {
		snapshot = fetchSnapshot(t, cfg.AdminListen)
		return snapshot.Counters.RawActive == 0 && snapshot.Counters.ConnectionsActive == 0
	})
	if snapshot.Clients[0].ActiveRaw != 0 {
		t.Fatalf("client active raw = %d", snapshot.Clients[0].ActiveRaw)
	}
}

func TestStatsHelpers(t *testing.T) {
	if got := sanitizeLabel("a\x1b[31mb\nc\x00d", 100); got != "a?[31mb c?d" {
		t.Fatalf("sanitizeLabel = %q", got)
	}
	if got := sanitizeLabel("abcdefgh", 4); got != "abcd" {
		t.Fatalf("sanitizeLabel truncate = %q", got)
	}
	if got := wsSessionHash("foo, tproxy-v1.token-value"); got != wsSessionHash("tproxy-v1.token-value") {
		t.Fatalf("wsSessionHash subprotocol selection = %q", got)
	}
	if got := wsSessionHash("tproxy-v1."); got != "" {
		t.Fatalf("empty token hash = %q", got)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://example.test/?bridge=x", nil)
	if got := classifyRoute(req); got != "bridge" {
		t.Fatalf("classifyRoute bridge = %q", got)
	}
	req, _ = http.NewRequest(http.MethodPost, "http://example.test/api/v1/session", nil)
	if got := classifyRoute(req); got != "session" {
		t.Fatalf("classifyRoute session = %q", got)
	}
	req, _ = http.NewRequest(http.MethodGet, "http://example.test/api/v1/ws", nil)
	if got := classifyRoute(req); got != "ws" {
		t.Fatalf("classifyRoute ws = %q", got)
	}
	if got := fmt.Sprint(wsSessionHash("tproxy-v1.secret")); len(got) != 8 {
		t.Fatalf("hash length = %d", len(got))
	}
}
