package ingress

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"keenetic-tg-webproxy/internal/monitor"
)

// httpRequestTrack follows one proxied HTTP request (or an upgraded
// WebSocket connection) through the stats collector.
type httpRequestTrack struct {
	stats     *statsCollector
	ip        string
	ua        string
	method    string
	route     string
	clientKey string
	done      bool
}

func (t *httpRequestTrack) finish(status int, respBytes int64) {
	s := t.stats
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.done {
		return
	}
	t.done = true
	if s.httpActive > 0 {
		s.httpActive--
	}
	switch {
	case status >= 100 && status < 200:
		s.resp1xx++
	case status >= 200 && status < 300:
		s.resp2xx++
	case status >= 300 && status < 400:
		s.resp3xx++
	case status >= 400 && status < 500:
		s.resp4xx++
	case status >= 500:
		s.resp5xx++
	default:
		s.resp2xx++
	}
	if respBytes > 0 {
		s.httpBytesOut += uint64(respBytes)
	}
	if t.route == "session" && t.method == http.MethodPost && status >= 200 && status < 300 {
		s.sessionIssued++
		if client := s.clients[t.clientKey]; client != nil {
			client.snapshot.SessionsIssued++
		}
		s.addEventLocked("info", "session_issued", t.ip, "", "relay session issued")
	}
}

// onHijack marks the HTTP request as upgraded and registers a tracked
// WebSocket session. The protocol header is hashed, never stored or logged.
func (t *httpRequestTrack) onHijack(protocolHeader string) (key, id string) {
	s := t.stats
	id = wsSessionHash(protocolHeader)
	now := time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	if !t.done {
		t.done = true
		if s.httpActive > 0 {
			s.httpActive--
		}
		s.resp1xx++
	}
	s.seq++
	if id == "" {
		id = fmt.Sprintf("ws-%06d", s.seq)
	}
	key = fmt.Sprintf("%s#%d", id, s.seq)
	session := &activeSession{
		session: monitor.Session{
			ID:             id,
			ClientIP:       t.ip,
			UserAgent:      t.ua,
			OpenedAt:       now,
			LastActivityAt: now,
			Carrier:        "websocket",
		},
		clientKey: t.clientKey,
	}
	s.active[key] = session
	s.wsOpenedTotal++
	if client := s.clients[t.clientKey]; client != nil {
		client.snapshot.ActiveWS++
		client.snapshot.WSOpened++
		client.snapshot.LastSeen = now
	}
	s.addEventLocked("info", "ws_open", t.ip, id, "carrier=websocket")
	return key, id
}

// statsResponseWriter captures response status and body size for /stats and
// preserves the optional interfaces required by httputil.ReverseProxy
// (flushing and WebSocket hijacking).
type statsResponseWriter struct {
	http.ResponseWriter
	track          *httpRequestTrack
	protocolHeader string
	status         int
	bytes          int64
	hijacked       bool
}

func (w *statsResponseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statsResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func (w *statsResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *statsResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statsResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijacking not supported")
	}
	conn, brw, err := hijacker.Hijack()
	if err != nil {
		return nil, brw, err
	}
	w.hijacked = true

	// Preserve any WebSocket frame bytes that net/http already buffered after
	// the HTTP upgrade request before switching to the tracked connection.
	var pending []byte
	if brw != nil && brw.Reader != nil {
		if n := brw.Reader.Buffered(); n > 0 {
			pending = make([]byte, n)
			if _, readErr := io.ReadFull(brw.Reader, pending); readErr != nil {
				pending = pending[:0]
			}
		}
	}
	key, id := w.track.onHijack(w.protocolHeader)
	tracked := &wsTrackedConn{
		Conn:      conn,
		stats:     w.track.stats,
		key:       key,
		id:        id,
		clientKey: w.track.clientKey,
		pending:   pending,
	}
	wrappedRW := bufio.NewReadWriter(bufio.NewReader(tracked), bufio.NewWriter(tracked))
	return tracked, wrappedRW, nil
}

// wsTrackedConn counts bidirectional WebSocket bytes and deregisters the
// session when the connection closes.
type wsTrackedConn struct {
	net.Conn
	stats     *statsCollector
	key       string
	id        string
	clientKey string
	pending   []byte
	once      sync.Once
}

func (c *wsTrackedConn) Read(p []byte) (int, error) {
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		if n > 0 {
			c.stats.wsBytes(c.key, c.clientKey, uint64(n), 0)
		}
		return n, nil
	}
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.stats.wsBytes(c.key, c.clientKey, uint64(n), 0)
	}
	return n, err
}

func (c *wsTrackedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.stats.wsBytes(c.key, c.clientKey, 0, uint64(n))
	}
	return n, err
}

func (c *wsTrackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.stats.wsClosed(c.key, c.clientKey) })
	return err
}

func (c *wsTrackedConn) CloseWrite() error {
	if closeWriter, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return closeWriter.CloseWrite()
	}
	return nil
}

type countingWriter struct {
	w   io.Writer
	add func(uint64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 {
		c.add(uint64(n))
	}
	return n, err
}
