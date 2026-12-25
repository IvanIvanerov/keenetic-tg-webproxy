// Package monitor defines the JSON snapshot and metrics types shared by the
// ingress monitor endpoints and the terminal dashboard.
//
// The snapshot deliberately contains no request paths, query strings, bridge
// capabilities, bootstrap tokens, or relay session tokens. WebSocket sessions
// are identified by a short SHA-256 fingerprint so the dashboard can follow a
// connection without ever seeing its secret token.
package monitor

import "time"

// SchemaVersion is the version of the Snapshot JSON schema.
const SchemaVersion = 1

// Snapshot is returned by the ingress admin /stats endpoint.
type Snapshot struct {
	SchemaVersion  int             `json:"schema_version"`
	GeneratedAt    time.Time       `json:"generated_at"`
	StartedAt      time.Time       `json:"started_at"`
	UptimeSeconds  float64         `json:"uptime_seconds"`
	Version        string          `json:"version,omitempty"`
	PublicHost     string          `json:"public_host"`
	Listen         string          `json:"listen"`
	HTTPBackend    string          `json:"http_backend"`
	RawBackend     string          `json:"raw_backend"`
	Counters       Counters        `json:"counters"`
	ActiveSessions []Session       `json:"active_sessions"`
	RecentSessions []ClosedSession `json:"recent_sessions"`
	Clients        []Client        `json:"clients"`
	Events         []Event         `json:"events"`
}

// Counters are monotonic ingress counters except for the live gauges.
type Counters struct {
	ConnectionsActive int64  `json:"connections_active"`
	ConnectionsTotal  uint64 `json:"connections_total"`

	HTTPActive        int64  `json:"http_active"`
	HTTPRequestsTotal uint64 `json:"http_requests_total"`
	HTTPResponses1xx  uint64 `json:"http_responses_1xx"`
	HTTPResponses2xx  uint64 `json:"http_responses_2xx"`
	HTTPResponses3xx  uint64 `json:"http_responses_3xx"`
	HTTPResponses4xx  uint64 `json:"http_responses_4xx"`
	HTTPResponses5xx  uint64 `json:"http_responses_5xx"`
	HTTPBytesOutTotal uint64 `json:"http_bytes_out_total"`

	SiteRequestsTotal    uint64 `json:"site_requests_total"`
	BridgeRequestsTotal  uint64 `json:"bridge_requests_total"`
	SessionRequestsTotal uint64 `json:"session_requests_total"`
	SessionIssuedTotal   uint64 `json:"session_issued_total"`
	CarrierRequestsTotal uint64 `json:"carrier_requests_total"`
	WSRequestsTotal      uint64 `json:"ws_requests_total"`
	OtherRequestsTotal   uint64 `json:"other_requests_total"`

	WSOpenedTotal    uint64 `json:"ws_opened_total"`
	WSClosedTotal    uint64 `json:"ws_closed_total"`
	WSActive         int64  `json:"ws_active"`
	WSBytesUpTotal   uint64 `json:"ws_bytes_up_total"`
	WSBytesDownTotal uint64 `json:"ws_bytes_down_total"`

	RawConnectionsTotal uint64 `json:"raw_connections_total"`
	RawActive           int64  `json:"raw_active"`
	RawBytesUpTotal     uint64 `json:"raw_bytes_up_total"`
	RawBytesDownTotal   uint64 `json:"raw_bytes_down_total"`

	ProxyErrorsTotal uint64 `json:"proxy_errors_total"`
	ClientCount      int    `json:"client_count"`
}

// Session describes one active WebSocket relay session tracked by the ingress.
type Session struct {
	ID             string    `json:"id"`
	ClientIP       string    `json:"client_ip"`
	UserAgent      string    `json:"user_agent,omitempty"`
	OpenedAt       time.Time `json:"opened_at"`
	LastActivityAt time.Time `json:"last_activity_at"`
	BytesUp        uint64    `json:"bytes_up"`
	BytesDown      uint64    `json:"bytes_down"`
	Carrier        string    `json:"carrier"`
}

// ClosedSession is a recently finished WebSocket session.
type ClosedSession struct {
	ID              string    `json:"id"`
	ClientIP        string    `json:"client_ip"`
	UserAgent       string    `json:"user_agent,omitempty"`
	OpenedAt        time.Time `json:"opened_at"`
	ClosedAt        time.Time `json:"closed_at"`
	DurationSeconds float64   `json:"duration_seconds"`
	BytesUp         uint64    `json:"bytes_up"`
	BytesDown       uint64    `json:"bytes_down"`
}

// Client aggregates ingress activity for one remote address and User-Agent.
type Client struct {
	IP              string    `json:"ip"`
	UserAgent       string    `json:"user_agent,omitempty"`
	ActiveWS        int       `json:"active_ws"`
	ActiveRaw       int       `json:"active_raw"`
	HTTPRequests    uint64    `json:"http_requests"`
	SiteRequests    uint64    `json:"site_requests"`
	BridgeRequests  uint64    `json:"bridge_requests"`
	SessionRequests uint64    `json:"session_requests"`
	SessionsIssued  uint64    `json:"sessions_issued"`
	WSOpened        uint64    `json:"ws_opened"`
	RawConnections  uint64    `json:"raw_connections"`
	BytesUp         uint64    `json:"bytes_up"`
	BytesDown       uint64    `json:"bytes_down"`
	FirstSeen       time.Time `json:"first_seen"`
	LastSeen        time.Time `json:"last_seen"`
}

// Event is a sanitized, human-readable monitoring event.
type Event struct {
	Time      time.Time `json:"time"`
	Level     string    `json:"level"`
	Kind      string    `json:"kind"`
	ClientIP  string    `json:"client_ip,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	Detail    string    `json:"detail,omitempty"`
}
