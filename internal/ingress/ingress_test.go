package ingress

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func startServer(t *testing.T, cfg Config) (*Server, string, context.CancelFunc, <-chan error) {
	t.Helper()
	if cfg.Listen == "" || cfg.Listen == DefaultConfig().Listen {
		cfg.Listen = freeAddr(t)
	}
	srv, err := New(cfg, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", cfg.Listen, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server did not start on %s: %v", cfg.Listen, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return srv, cfg.Listen, cancel, done
}

func stopServer(t *testing.T, cancel context.CancelFunc, done <-chan error) {
	t.Helper()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

// getStatus performs a single one-shot HTTP GET without reusing connections.
// Shared keep-alive pools can carry stale connections across test iterations
// when an ephemeral port is reused, which makes shutdown tests flaky.
func getStatus(t *testing.T, url string) int {
	t.Helper()
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestLooksLikeHTTP(t *testing.T) {
	cases := []struct {
		prefix string
		want   bool
	}{
		{"GET ", true},
		{"POST ", true},
		{"HEAD ", true},
		{"OPTIONS ", true},
		{"PRI ", true},
		{"GET", false},
		{"get ", false},
		{"\x01\x02\x03\x04", false},
		{"GETX", false},
	}
	for _, tc := range cases {
		if got := looksLikeHTTP([]byte(tc.prefix)); got != tc.want {
			t.Errorf("looksLikeHTTP(%q) = %v, want %v", tc.prefix, got, tc.want)
		}
	}
}

func TestValidatePublicHost(t *testing.T) {
	valid := []string{"proxy.example.com", "proxy.example.com", "a-b.c0.example"}
	for _, host := range valid {
		if err := ValidatePublicHost(host); err != nil {
			t.Errorf("ValidatePublicHost(%q) unexpected error: %v", host, err)
		}
	}
	invalid := []string{"", "Proxy.Example.com", "https://proxy.example.com", "proxy.example.com:443",
		"proxy.example.com/path", "127.0.0.1", "localhost", "-bad.example.com", "bad-.example.com"}
	for _, host := range invalid {
		if err := ValidatePublicHost(host); err == nil {
			t.Errorf("ValidatePublicHost(%q) expected error", host)
		}
	}
}

func TestConfigValidate(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PublicHost = "proxy.example.com"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	cfg.PublicHost = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for empty public host")
	}
	cfg = DefaultConfig()
	cfg.PublicHost = "proxy.example.com"
	cfg.MaxConns = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for zero max-conns")
	}
	cfg = DefaultConfig()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = "0.0.0.0:8084"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for non-loopback admin listener")
	}
	cfg.AdminListen = "[::1]:8084"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("IPv6 loopback admin listener rejected: %v", err)
	}
}

func TestRemoteIPStripsIPv6Zone(t *testing.T) {
	if got := remoteIP("[fe80::1%eth0]:443"); got != "fe80::1" {
		t.Fatalf("remoteIP = %q, want fe80::1", got)
	}
	if got := remoteIP("192.0.2.10:12345"); got != "192.0.2.10" {
		t.Fatalf("remoteIP = %q, want 192.0.2.10", got)
	}
}

func TestHTTPProxyRewritesHostAndPreservesRequest(t *testing.T) {
	type seen struct {
		host, uri, xff, xfh, xfp, body string
	}
	got := make(chan seen, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- seen{
			host: r.Host,
			uri:  r.URL.RequestURI(),
			xff:  r.Header.Get("X-Forwarded-For"),
			xfh:  r.Header.Get("X-Forwarded-Host"),
			xfp:  r.Header.Get("X-Forwarded-Proto"),
			body: string(body),
		}
		_, _ = io.WriteString(w, "backend-ok")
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
	cfg.AdminListen = ""
	_, addr, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/some/path?x=1", strings.NewReader("hello-body"))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "192.168.1.50"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "backend-ok" {
		t.Fatalf("unexpected response: %d %q", resp.StatusCode, body)
	}
	select {
	case s := <-got:
		if s.host != "proxy.example.com" {
			t.Errorf("Host = %q, want proxy.example.com", s.host)
		}
		if s.uri != "/some/path?x=1" {
			t.Errorf("RequestURI = %q", s.uri)
		}
		if s.xff != "127.0.0.1" {
			t.Errorf("X-Forwarded-For = %q, want single client IP", s.xff)
		}
		if s.xfh != "proxy.example.com" || s.xfp != "https" {
			t.Errorf("forwarded headers = %q %q", s.xfh, s.xfp)
		}
		if s.body != "hello-body" {
			t.Errorf("body = %q", s.body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backend did not receive request")
	}
}

func TestWebSocketUpgradeIsProxied(t *testing.T) {
	backendHost := make(chan string, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "not an upgrade", http.StatusBadRequest)
			return
		}
		backendHost <- r.Host
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijacker", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		buf := make([]byte, 4)
		if _, err := io.ReadFull(rw, buf); err != nil {
			return
		}
		_, _ = rw.Write(buf)
		_ = rw.Flush()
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
	cfg.AdminListen = ""
	_, addr, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "GET /api/v1/ws HTTP/1.1\r\n"+
		"Host: 192.168.1.50\r\n"+
		"Upgrade: websocket\r\n"+
		"Connection: Upgrade\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"+
		"Sec-WebSocket-Version: 13\r\n"+
		"Sec-WebSocket-Protocol: tproxy-v1.test\r\n\r\n")
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "101") {
		t.Fatalf("status = %q", status)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	select {
	case host := <-backendHost:
		if host != "proxy.example.com" {
			t.Errorf("backend Host = %q", host)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backend did not see upgrade")
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(br, echo); err != nil {
		t.Fatal(err)
	}
	if string(echo) != "ping" {
		t.Fatalf("echo = %q", echo)
	}
}

func TestProxyErrorDoesNotLogRequestSecrets(t *testing.T) {
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()

	cfg := DefaultConfig()
	cfg.HTTPBackend = freeAddr(t) // nothing is listening there
	cfg.RawBackend = rawLn.Addr().String()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = ""
	cfg.Listen = freeAddr(t)

	var logs bytes.Buffer
	srv, err := New(cfg, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	defer stopServer(t, cancel, done)
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, dialErr := net.DialTimeout("tcp", cfg.Listen, 100*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", dialErr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if status := getStatus(t, "http://"+cfg.Listen+"/?bridge=SUPER_SECRET_CAPABILITY"); status != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", status)
	}
	logged := logs.String()
	if strings.Contains(logged, "SUPER_SECRET_CAPABILITY") {
		t.Fatalf("log leaked request query: %q", logged)
	}
	if !strings.Contains(logged, "event=http_proxy_error") {
		t.Fatalf("expected proxy error log, got %q", logged)
	}
}

func TestRawTCPPassthrough(t *testing.T) {
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()
	go func() {
		conn, err := rawLn.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 4)
		if _, err := io.ReadFull(conn, buf); err != nil {
			return
		}
		_, _ = conn.Write(append([]byte("echo:"), buf...))
	}()

	var httpHits atomic.Int64
	httpBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpHits.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer httpBackend.Close()

	cfg := DefaultConfig()
	cfg.HTTPBackend = httpBackend.Listener.Addr().String()
	cfg.RawBackend = rawLn.Addr().String()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = ""
	_, addr, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte{0x01, 0x02, 0x03, 0x04}); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 9)
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatal(err)
	}
	if string(reply) != "echo:\x01\x02\x03\x04" {
		t.Fatalf("reply = %q", reply)
	}
	if httpHits.Load() != 0 {
		t.Fatalf("HTTP backend received %d hits", httpHits.Load())
	}
}

func TestAdminHealthAndReady(t *testing.T) {
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()
	httpBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer httpBackend.Close()

	cfg := DefaultConfig()
	cfg.HTTPBackend = httpBackend.Listener.Addr().String()
	cfg.RawBackend = rawLn.Addr().String()
	cfg.PublicHost = "proxy.example.com"
	cfg.AdminListen = freeAddr(t)
	_, _, cancel, done := startServer(t, cfg)
	defer stopServer(t, cancel, done)

	if status := getStatus(t, "http://"+cfg.AdminListen+"/healthz"); status != http.StatusOK {
		t.Fatalf("healthz = %d", status)
	}
	if status := getStatus(t, "http://"+cfg.AdminListen+"/readyz"); status != http.StatusOK {
		t.Fatalf("readyz = %d", status)
	}
	_ = rawLn.Close()
	if status := getStatus(t, "http://"+cfg.AdminListen+"/readyz"); status != http.StatusServiceUnavailable {
		t.Fatalf("readyz after backend close = %d", status)
	}
}
