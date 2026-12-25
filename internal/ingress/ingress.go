// Package ingress implements the port-sharing ingress used between KeenDNS
// (or any HTTP/WebSocket reverse proxy) and the Telegram WEB proxy relay.
//
// One TCP port serves two protocols:
//
//   - HTTP requests, including WebSocket upgrades, are reverse-proxied to the
//     tproxy-server relay. The Host header is rewritten to the public hostname
//     because KeenDNS replaces it with the upstream IP address.
//   - Every other connection is passed through byte-for-byte to the raw
//     MTProto backend (tg-ws-proxy-rs), preserving direct LAN access.
package ingress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"
)

// Config describes one ingress instance.
type Config struct {
	Listen                string
	HTTPBackend           string
	RawBackend            string
	PublicHost            string
	AdminListen           string
	Version               string
	MaxConns              int
	PeekTimeout           time.Duration
	DialTimeout           time.Duration
	ShutdownTimeout       time.Duration
	ReadHeaderTimeout     time.Duration
	IdleTimeout           time.Duration
	ResponseHeaderTimeout time.Duration
}

// DefaultConfig returns the defaults used by the installer and systemd unit.
func DefaultConfig() Config {
	return Config{
		Listen:                "0.0.0.0:8004",
		HTTPBackend:           "127.0.0.1:8082",
		RawBackend:            "127.0.0.1:18004",
		AdminListen:           "127.0.0.1:8084",
		Version:               "dev",
		MaxConns:              4096,
		PeekTimeout:           5 * time.Second,
		DialTimeout:           5 * time.Second,
		ShutdownTimeout:       15 * time.Second,
		ReadHeaderTimeout:     10 * time.Second,
		IdleTimeout:           75 * time.Second,
		ResponseHeaderTimeout: 40 * time.Second,
	}
}

// Validate checks configuration values before any listener is opened.
func (c Config) Validate() error {
	if err := validateListenAddr("listen", c.Listen, true); err != nil {
		return err
	}
	if err := validateBackendAddr("http-backend", c.HTTPBackend); err != nil {
		return err
	}
	if err := validateBackendAddr("raw-backend", c.RawBackend); err != nil {
		return err
	}
	if c.AdminListen != "" {
		if err := validateListenAddr("admin-listen", c.AdminListen, false); err != nil {
			return err
		}
		if err := validateLoopbackAddr("admin-listen", c.AdminListen); err != nil {
			return err
		}
	}
	if err := ValidatePublicHost(c.PublicHost); err != nil {
		return fmt.Errorf("public-host: %w", err)
	}
	if c.MaxConns <= 0 {
		return errors.New("max-conns must be positive")
	}
	for _, item := range []struct {
		name  string
		value time.Duration
	}{
		{"peek-timeout", c.PeekTimeout},
		{"dial-timeout", c.DialTimeout},
		{"shutdown-timeout", c.ShutdownTimeout},
		{"read-header-timeout", c.ReadHeaderTimeout},
		{"idle-timeout", c.IdleTimeout},
		{"response-header-timeout", c.ResponseHeaderTimeout},
	} {
		if item.value <= 0 {
			return fmt.Errorf("%s must be positive", item.name)
		}
	}
	return nil
}

// ValidatePublicHost accepts a canonical lowercase ASCII/IDNA hostname.
func ValidatePublicHost(host string) error {
	if host == "" || len(host) > 253 || strings.HasSuffix(host, ".") ||
		strings.ContainsAny(host, ":/@?#[]") {
		return errors.New("must be a DNS hostname without scheme, port, path, query, fragment, or trailing dot")
	}
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return errors.New("IP addresses and single-label names are not allowed")
	}
	for _, r := range host {
		if r > 127 {
			return errors.New("use the lowercase ASCII IDNA A-label form")
		}
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return errors.New("invalid DNS label")
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return errors.New("hostname must be lowercase ASCII/IDNA")
			}
		}
	}
	return nil
}

func validateListenAddr(name, addr string, allowEmptyHost bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if !allowEmptyHost && host == "" {
		return fmt.Errorf("%s: host is required", name)
	}
	if port == "" {
		return fmt.Errorf("%s: port is required", name)
	}
	if _, err := net.LookupPort("tcp", port); err != nil {
		return fmt.Errorf("%s: invalid port: %w", name, err)
	}
	return nil
}

func validateLoopbackAddr(name, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%s: must be a loopback address", name)
	}
	return nil
}

func validateBackendAddr(name, addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if host == "" || port == "" {
		return fmt.Errorf("%s: host and port are required", name)
	}
	if _, err := net.LookupPort("tcp", port); err != nil {
		return fmt.Errorf("%s: invalid port: %w", name, err)
	}
	return nil
}

// Server is a running ingress instance.
type Server struct {
	cfg    Config
	logger *log.Logger

	baseLn    net.Listener
	adminLn   net.Listener
	httpLn    *chanListener
	httpSrv   *http.Server
	adminSrv  *http.Server
	proxy     *httputil.ReverseProxy
	transport *http.Transport
	stats     *statsCollector

	slots   chan struct{}
	tracker *connTracker
	rawWG   sync.WaitGroup
}

// New validates cfg and prepares a Server without opening listeners.
func New(cfg Config, logger *log.Logger) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	s := &Server{
		cfg:     cfg,
		logger:  logger,
		stats:   newStatsCollector(cfg),
		slots:   make(chan struct{}, cfg.MaxConns),
		tracker: newConnTracker(),
	}
	s.transport = &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   cfg.DialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: cfg.ResponseHeaderTimeout,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
	s.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = cfg.HTTPBackend
			pr.Out.Host = cfg.PublicHost
			pr.Out.Header.Set("X-Forwarded-For", remoteIP(pr.In.RemoteAddr))
			pr.Out.Header.Set("X-Forwarded-Host", cfg.PublicHost)
			pr.Out.Header.Set("X-Forwarded-Proto", "https")
		},
		Transport:     s.transport,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			// Never log the raw error: net/http transport errors include the
			// request URL, which can carry bridge capabilities and session
			// tokens in the query string or path.
			class := classifyProxyError(err)
			s.logger.Printf("event=http_proxy_error class=%s", class)
			s.stats.proxyError(class, remoteIP(req.RemoteAddr))
			http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		},
	}
	s.httpSrv = &http.Server{
		Handler:           http.HandlerFunc(s.handleHTTP),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          logger,
		ConnState: func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				s.stats.connOpened()
			case http.StateClosed, http.StateHijacked:
				s.stats.connClosed()
			}
		},
	}
	if cfg.AdminListen != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", s.handleHealthz)
		mux.HandleFunc("/readyz", s.handleReadyz)
		mux.HandleFunc("/stats", s.handleStats)
		mux.HandleFunc("/metrics", s.handleMetrics)
		s.adminSrv = &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       30 * time.Second,
			MaxHeaderBytes:    4096,
			ErrorLog:          logger,
		}
	}
	return s, nil
}

// Run opens listeners and serves until ctx is cancelled or a listener fails.
func (s *Server) Run(ctx context.Context) error {
	baseLn, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.Listen, err)
	}
	s.baseLn = baseLn
	s.httpLn = newChanListener(baseLn.Addr())

	if s.adminSrv != nil {
		adminLn, err := net.Listen("tcp", s.cfg.AdminListen)
		if err != nil {
			_ = baseLn.Close()
			return fmt.Errorf("admin listen %s: %w", s.cfg.AdminListen, err)
		}
		s.adminLn = adminLn
		go func() {
			if err := s.adminSrv.Serve(adminLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.logger.Printf("event=admin_serve_error error=%q", err.Error())
			}
		}()
	}

	serveErr := make(chan error, 1)
	go func() {
		err := s.httpSrv.Serve(s.httpLn)
		if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
			err = nil
		}
		serveErr <- err
	}()

	acceptErr := make(chan error, 1)
	go func() {
		acceptErr <- s.acceptLoop(ctx)
	}()

	s.stats.serviceStarted()
	s.logger.Printf("event=started listen=%s public_host=%s http_backend=%s raw_backend=%s admin_listen=%s",
		s.cfg.Listen, s.cfg.PublicHost, s.cfg.HTTPBackend, s.cfg.RawBackend, s.cfg.AdminListen)

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-acceptErr:
		if err != nil {
			runErr = err
		}
	case err := <-serveErr:
		if err != nil {
			runErr = err
		}
	}

	// Stop accepting new connections and let in-flight HTTP requests finish.
	_ = s.baseLn.Close()
	_ = s.httpLn.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer cancel()
	var shutdownWG sync.WaitGroup
	shutdownWG.Add(1)
	go func() {
		defer shutdownWG.Done()
		_ = s.httpSrv.Shutdown(shutdownCtx)
	}()
	if s.adminSrv != nil {
		shutdownWG.Add(1)
		go func() {
			defer shutdownWG.Done()
			_ = s.adminSrv.Shutdown(shutdownCtx)
		}()
	}
	shutdownWG.Wait()
	// http.Server.Shutdown only waits for active requests and keeps connections
	// in StateNew for up to five seconds. Force-close whatever is left once the
	// graceful budget is spent.
	_ = s.httpSrv.Close()
	if s.adminSrv != nil {
		_ = s.adminSrv.Close()
	}
	// Hijacked WebSocket connections and raw MTProto connections are not
	// tracked by http.Server.Shutdown; close everything that remains.
	s.tracker.closeAll()
	s.transport.CloseIdleConnections()

	rawDone := make(chan struct{})
	go func() {
		s.rawWG.Wait()
		close(rawDone)
	}()
	select {
	case <-rawDone:
	case <-shutdownCtx.Done():
	}
	s.stats.serviceStopped()
	s.logger.Printf("event=stopped")
	return runErr
}

func (s *Server) acceptLoop(ctx context.Context) error {
	for {
		conn, err := s.baseLn.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept: %w", err)
		}
		select {
		case s.slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	released := false
	release := func() {
		if !released {
			released = true
			<-s.slots
		}
	}

	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}

	prefix, err := readPrefix(conn, s.cfg.PeekTimeout)
	if err != nil {
		release()
		_ = conn.Close()
		return
	}
	tracked := s.tracker.track(conn)
	if looksLikeHTTP(prefix) {
		pc := &prefixConn{Conn: tracked, buf: prefix}
		rc := &releaseConn{Conn: pc, release: release}
		select {
		case s.httpLn.ch <- rc:
		case <-s.httpLn.done:
			release()
			_ = rc.Close()
		}
		return
	}

	s.rawWG.Add(1)
	defer s.rawWG.Done()
	defer release()
	s.handleRaw(tracked, prefix)
}

func (s *Server) handleRaw(client net.Conn, prefix []byte) {
	s.stats.connOpened()
	defer s.stats.connClosed()

	clientIP := remoteIP(client.RemoteAddr().String())
	backend, err := net.DialTimeout("tcp", s.cfg.RawBackend, s.cfg.DialTimeout)
	if err != nil {
		s.logger.Printf("event=raw_dial_error error=%q", err.Error())
		s.stats.rawDialError(clientIP)
		_ = client.Close()
		return
	}
	if tc, ok := backend.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}
	backend = s.tracker.track(backend)
	defer client.Close()
	defer backend.Close()

	raw := s.stats.rawOpened(clientIP)
	defer raw.close()

	if len(prefix) > 0 {
		n, err := backend.Write(prefix)
		if n > 0 {
			raw.addUp(uint64(n))
		}
		if err != nil {
			return
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&countingWriter{w: backend, add: raw.addUp}, client)
		closeWrite(backend)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&countingWriter{w: client, add: raw.addDown}, backend)
		closeWrite(client)
	}()
	wg.Wait()
}

func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	track := s.stats.beginHTTP(remoteIP(r.RemoteAddr), r.UserAgent(), r.Method, classifyRoute(r))
	sw := &statsResponseWriter{
		ResponseWriter: w,
		track:          track,
		protocolHeader: r.Header.Get("Sec-WebSocket-Protocol"),
	}
	s.proxy.ServeHTTP(sw, r)
	if !sw.hijacked {
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		track.finish(status, sw.bytes)
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	for _, addr := range []string{s.cfg.HTTPBackend, s.cfg.RawBackend} {
		conn, err := net.DialTimeout("tcp", addr, s.cfg.DialTimeout)
		if err != nil {
			http.Error(w, "backend unavailable", http.StatusServiceUnavailable)
			return
		}
		_ = conn.Close()
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ready\n")
}

func readPrefix(conn net.Conn, timeout time.Duration) ([]byte, error) {
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, 8)
	n := 0
	for n < 4 {
		read, err := conn.Read(buf[n:])
		if read > 0 {
			n += read
			if n >= 4 {
				break
			}
		}
		if err != nil {
			if n > 0 && errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	return buf[:n], nil
}

var httpMethods = [][]byte{
	[]byte("GET "), []byte("HEAD "), []byte("POST "), []byte("PUT "),
	[]byte("DELETE "), []byte("OPTIONS "), []byte("PATCH "),
	[]byte("CONNECT "), []byte("TRACE "), []byte("PRI "),
}

func looksLikeHTTP(prefix []byte) bool {
	for _, method := range httpMethods {
		if len(prefix) >= len(method) && string(prefix[:len(method)]) == string(method) {
			return true
		}
	}
	return false
}

func remoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	if index := strings.LastIndexByte(host, '%'); index >= 0 {
		host = host[:index]
	}
	return host
}

func classifyProxyError(err error) string {
	if err == nil {
		return "unknown"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "transport"
	}
}

func closeWrite(conn net.Conn) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

type prefixConn struct {
	net.Conn
	buf []byte
}

func (c *prefixConn) Read(p []byte) (int, error) {
	if len(c.buf) > 0 {
		n := copy(p, c.buf)
		c.buf = c.buf[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

type releaseConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *releaseConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

type chanListener struct {
	addr net.Addr
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newChanListener(addr net.Addr) *chanListener {
	return &chanListener{
		addr: addr,
		ch:   make(chan net.Conn, 128),
		done: make(chan struct{}),
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.ch:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *chanListener) Addr() net.Addr { return l.addr }

type connTracker struct {
	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

func newConnTracker() *connTracker {
	return &connTracker{conns: make(map[net.Conn]struct{})}
}

func (t *connTracker) track(conn net.Conn) net.Conn {
	tc := &trackedConn{Conn: conn, tracker: t}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		_ = conn.Close()
		return tc
	}
	t.conns[conn] = struct{}{}
	t.mu.Unlock()
	return tc
}

func (t *connTracker) remove(conn net.Conn) {
	t.mu.Lock()
	delete(t.conns, conn)
	t.mu.Unlock()
}

func (t *connTracker) closeAll() {
	t.mu.Lock()
	t.closed = true
	conns := make([]net.Conn, 0, len(t.conns))
	for conn := range t.conns {
		conns = append(conns, conn)
	}
	t.conns = make(map[net.Conn]struct{})
	t.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

type trackedConn struct {
	net.Conn
	tracker *connTracker
	once    sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.tracker.remove(c.Conn) })
	return err
}

func (c *trackedConn) CloseWrite() error {
	if closeWriter, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return closeWriter.CloseWrite()
	}
	return nil
}
