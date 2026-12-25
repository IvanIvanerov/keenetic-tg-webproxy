package monitor

import (
	"testing"
)

func TestParseRelayMetrics(t *testing.T) {
	input := `# HELP tproxy_sessions_live live sessions
# TYPE tproxy_sessions_live gauge
tproxy_sessions_live 3
tproxy_streams_live 17
tproxy_backend_dials_in_flight 2
tproxy_pending_bytes 4096
tproxy_pending_items 12
tproxy_sessions_created_total 42
tproxy_sessions_closed_total 39
tproxy_streams_opened_total 1000
tproxy_streams_rejected_total 5
tproxy_backend_dial_failures_total 1
tproxy_bytes_up_total 123456
tproxy_bytes_down_total 987654
tproxy_limit_hits_total 7
some_unrelated_metric 99
`
	got, err := ParseRelayMetrics(input)
	if err != nil {
		t.Fatalf("ParseRelayMetrics: %v", err)
	}
	want := RelayMetrics{
		SessionsLive:         3,
		StreamsLive:          17,
		BackendDialsInFlight: 2,
		PendingBytes:         4096,
		PendingItems:         12,
		SessionsCreated:      42,
		SessionsClosed:       39,
		StreamsOpened:        1000,
		StreamsRejected:      5,
		BackendDialFailures:  1,
		BytesUp:              123456,
		BytesDown:            987654,
		LimitHits:            7,
	}
	if got != want {
		t.Fatalf("ParseRelayMetrics = %+v, want %+v", got, want)
	}
}

func TestParseRelayMetricsErrors(t *testing.T) {
	if _, err := ParseRelayMetrics("<html>not metrics</html>"); err == nil {
		t.Fatal("expected error for non-metrics body")
	}
	if _, err := ParseRelayMetrics("tproxy_sessions_live nope"); err == nil {
		t.Fatal("expected error for invalid integer")
	}
	if _, err := ParseRelayMetrics("tproxy_bytes_up_total -1"); err == nil {
		t.Fatal("expected error for negative counter")
	}
}

func TestParseRelayMetricsPartial(t *testing.T) {
	got, err := ParseRelayMetrics("tproxy_sessions_live 1\n")
	if err != nil {
		t.Fatalf("ParseRelayMetrics: %v", err)
	}
	if got.SessionsLive != 1 {
		t.Fatalf("SessionsLive = %d, want 1", got.SessionsLive)
	}
}
