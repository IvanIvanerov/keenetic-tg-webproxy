package monitor

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// RelayMetrics is the subset of the upstream tproxy-server /metrics output
// that the dashboard understands.
type RelayMetrics struct {
	SessionsLive         int64  `json:"sessions_live"`
	StreamsLive          int64  `json:"streams_live"`
	BackendDialsInFlight int64  `json:"backend_dials_in_flight"`
	PendingBytes         int64  `json:"pending_bytes"`
	PendingItems         int64  `json:"pending_items"`
	SessionsCreated      uint64 `json:"sessions_created"`
	SessionsClosed       uint64 `json:"sessions_closed"`
	StreamsOpened        uint64 `json:"streams_opened"`
	StreamsRejected      uint64 `json:"streams_rejected"`
	BackendDialFailures  uint64 `json:"backend_dial_failures"`
	BytesUp              uint64 `json:"bytes_up"`
	BytesDown            uint64 `json:"bytes_down"`
	LimitHits            uint64 `json:"limit_hits"`
}

// ParseRelayMetrics parses the Prometheus text exposition served by upstream
// tproxy-server at /metrics. Unknown metric lines are ignored; at least one
// known tproxy metric must be present.
func ParseRelayMetrics(text string) (RelayMetrics, error) {
	var result RelayMetrics
	known := 0
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		if i := strings.IndexByte(name, '{'); i >= 0 {
			name = name[:i]
		}
		value := fields[1]
		var err error
		switch name {
		case "tproxy_sessions_live":
			result.SessionsLive, err = parseInt(value)
		case "tproxy_streams_live":
			result.StreamsLive, err = parseInt(value)
		case "tproxy_backend_dials_in_flight":
			result.BackendDialsInFlight, err = parseInt(value)
		case "tproxy_pending_bytes":
			result.PendingBytes, err = parseInt(value)
		case "tproxy_pending_items":
			result.PendingItems, err = parseInt(value)
		case "tproxy_sessions_created_total":
			result.SessionsCreated, err = parseUint(value)
		case "tproxy_sessions_closed_total":
			result.SessionsClosed, err = parseUint(value)
		case "tproxy_streams_opened_total":
			result.StreamsOpened, err = parseUint(value)
		case "tproxy_streams_rejected_total":
			result.StreamsRejected, err = parseUint(value)
		case "tproxy_backend_dial_failures_total":
			result.BackendDialFailures, err = parseUint(value)
		case "tproxy_bytes_up_total":
			result.BytesUp, err = parseUint(value)
		case "tproxy_bytes_down_total":
			result.BytesDown, err = parseUint(value)
		case "tproxy_limit_hits_total":
			result.LimitHits, err = parseUint(value)
		default:
			continue
		}
		if err != nil {
			return RelayMetrics{}, fmt.Errorf("metric %s: %w", name, err)
		}
		known++
	}
	if known == 0 {
		return RelayMetrics{}, errors.New("no tproxy metrics found in response")
	}
	return result, nil
}

func parseInt(value string) (int64, error) {
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}
	if parsed < 0 {
		return 0, errors.New("negative value")
	}
	return parsed, nil
}

func parseUint(value string) (uint64, error) {
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, err
	}
	return parsed, nil
}
