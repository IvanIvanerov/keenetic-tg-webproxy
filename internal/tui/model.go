package tui

import (
	"os"
	"time"
)

const (
	numTabs    = 6
	maxHistory = 120
)

const (
	tabOverview = iota
	tabSessions
	tabClients
	tabTraffic
	tabEvents
	tabSystem
)

var tabNames = []string{"Overview", "Sessions", "Clients", "Traffic", "Events", "System"}

// Sample is one point in the dashboard's rolling history.
type Sample struct {
	Time          time.Time
	RelaySessions int64
	RelayStreams  int64
	WSActive      int64
	RawActive     int64

	RelayUpRate     float64
	RelayDownRate   float64
	IngressUpRate   float64
	IngressDownRate float64
	HTTPRate        float64
}

type sampleCounters struct {
	at           time.Time
	relayUp      uint64
	relayDown    uint64
	ingressUp    uint64
	ingressDown  uint64
	httpRequests uint64
	hasRelay     bool
	hasIngress   bool
}

// Model holds the complete interactive dashboard state.
type Model struct {
	opts    Options
	noColor bool

	width  int
	height int
	tab    int

	selected  [numTabs]int
	offset    [numTabs]int
	maxOffset [numTabs]int

	paused      bool
	data        Data
	hasData     bool
	refreshedAt time.Time

	history []Sample
	prev    sampleCounters
	hasPrev bool
}

// NewModel creates a dashboard model with sensible defaults.
func NewModel(opts Options) *Model {
	if opts.Refresh <= 0 {
		opts.Refresh = time.Second
	}
	return &Model{
		opts:    opts,
		noColor: opts.NoColor || os.Getenv("NO_COLOR") != "",
		width:   100,
		height:  30,
	}
}

// SetSize updates the terminal dimensions.
func (m *Model) SetSize(width, height int) {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	m.width = width
	m.height = height
}

// Paused reports whether automatic display updates are paused.
func (m *Model) Paused() bool { return m.paused }

// Apply merges a freshly collected Data snapshot into the model. When one of
// the sources fails, the last good values are kept and marked stale.
func (m *Model) Apply(data Data) {
	if data.CollectedAt.IsZero() {
		data.CollectedAt = time.Now().UTC()
	}
	freshIngress := data.Ingress != nil && data.IngressError == ""
	freshRelay := data.Relay != nil && data.RelayError == ""
	if !freshIngress && m.data.Ingress != nil {
		data.Ingress = m.data.Ingress
		data.IngressStale = true
	}
	if !freshRelay && m.data.Relay != nil {
		data.Relay = m.data.Relay
		data.RelayStale = true
	}

	var cur sampleCounters
	if data.Ingress != nil {
		c := data.Ingress.Counters
		cur.ingressUp = c.WSBytesUpTotal + c.RawBytesUpTotal
		cur.ingressDown = c.WSBytesDownTotal + c.RawBytesDownTotal
		cur.httpRequests = c.HTTPRequestsTotal
		cur.hasIngress = true
	}
	if data.Relay != nil {
		cur.relayUp = data.Relay.BytesUp
		cur.relayDown = data.Relay.BytesDown
		cur.hasRelay = true
	}

	if freshIngress || freshRelay {
		sample := Sample{Time: data.CollectedAt}
		if data.Ingress != nil {
			sample.WSActive = data.Ingress.Counters.WSActive
			sample.RawActive = data.Ingress.Counters.RawActive
		}
		if data.Relay != nil {
			sample.RelaySessions = data.Relay.SessionsLive
			sample.RelayStreams = data.Relay.StreamsLive
		}
		if m.hasPrev && data.CollectedAt.After(m.prev.at) {
			dt := data.CollectedAt.Sub(m.prev.at).Seconds()
			if freshRelay && m.prev.hasRelay {
				sample.RelayUpRate = counterRate(cur.relayUp, m.prev.relayUp, dt)
				sample.RelayDownRate = counterRate(cur.relayDown, m.prev.relayDown, dt)
			}
			if freshIngress && m.prev.hasIngress {
				sample.IngressUpRate = counterRate(cur.ingressUp, m.prev.ingressUp, dt)
				sample.IngressDownRate = counterRate(cur.ingressDown, m.prev.ingressDown, dt)
				sample.HTTPRate = counterRate(cur.httpRequests, m.prev.httpRequests, dt)
			}
		}
		if freshRelay {
			m.prev.relayUp = cur.relayUp
			m.prev.relayDown = cur.relayDown
			m.prev.hasRelay = true
		}
		if freshIngress {
			m.prev.ingressUp = cur.ingressUp
			m.prev.ingressDown = cur.ingressDown
			m.prev.httpRequests = cur.httpRequests
			m.prev.hasIngress = true
		}
		m.prev.at = data.CollectedAt
		m.hasPrev = true
		m.history = append(m.history, sample)
		if len(m.history) > maxHistory {
			m.history = append([]Sample(nil), m.history[len(m.history)-maxHistory:]...)
		}
	}

	m.data = data
	m.hasData = true
	m.refreshedAt = data.CollectedAt
	m.clampSelection()
}

func counterRate(current, previous uint64, seconds float64) float64 {
	if seconds <= 0 || current < previous {
		return 0
	}
	return float64(current-previous) / seconds
}

func (m *Model) clampSelection() {
	for tab := 0; tab < numTabs; tab++ {
		rows := m.selectableRows(tab)
		if rows <= 0 {
			m.selected[tab] = 0
			continue
		}
		if m.selected[tab] >= rows {
			m.selected[tab] = rows - 1
		}
		if m.selected[tab] < 0 {
			m.selected[tab] = 0
		}
	}
}

func (m *Model) selectableRows(tab int) int {
	switch tab {
	case tabSessions:
		if m.data.Ingress != nil {
			return len(m.data.Ingress.ActiveSessions)
		}
	case tabClients:
		if m.data.Ingress != nil {
			return len(m.data.Ingress.Clients)
		}
	case tabEvents:
		if m.data.Ingress != nil {
			return len(m.data.Ingress.Events)
		}
	}
	return 0
}

func (m *Model) moveSelection(delta int) {
	tab := m.tab
	if rows := m.selectableRows(tab); rows > 0 {
		next := m.selected[tab] + delta
		if next < 0 {
			next = 0
		}
		if next >= rows {
			next = rows - 1
		}
		m.selected[tab] = next
		return
	}
	m.scrollOffset(delta)
}

func (m *Model) scrollOffset(delta int) {
	tab := m.tab
	next := m.offset[tab] + delta
	if next < 0 {
		next = 0
	}
	if max := m.maxOffset[tab]; next > max {
		next = max
	}
	m.offset[tab] = next
}

func (m *Model) jump(edge int) {
	tab := m.tab
	if rows := m.selectableRows(tab); rows > 0 {
		if edge == 0 {
			m.selected[tab] = 0
		} else {
			m.selected[tab] = rows - 1
		}
		return
	}
	if edge == 0 {
		m.offset[tab] = 0
	} else {
		m.offset[tab] = m.maxOffset[tab]
	}
}

// HandleKey processes one decoded key name. It returns whether the program
// should quit and whether an immediate data refresh was requested.
func (m *Model) HandleKey(name string) (quit bool, refresh bool) {
	switch name {
	case "q", "ctrl+c":
		return true, false
	case "p":
		m.paused = !m.paused
		return false, false
	case "r":
		return false, true
	case "1", "2", "3", "4", "5", "6":
		m.tab = int(name[0] - '1')
		m.clampSelection()
	case "tab", "right", "l":
		m.tab = (m.tab + 1) % numTabs
		m.clampSelection()
	case "backtab", "left", "h":
		m.tab = (m.tab + numTabs - 1) % numTabs
		m.clampSelection()
	case "up", "k":
		m.moveSelection(-1)
	case "down", "j":
		m.moveSelection(1)
	case "pgup":
		m.moveSelection(-10)
	case "pgdn":
		m.moveSelection(10)
	case "home":
		m.jump(0)
	case "end":
		m.jump(1)
	}
	return false, false
}

// IsHealthy reports whether all data sources are fresh and healthy.
func (m *Model) IsHealthy() bool {
	d := m.data
	return d.Ingress != nil && !d.IngressStale && d.IngressError == "" &&
		d.Relay != nil && !d.RelayStale && d.RelayError == "" &&
		d.Ready && d.ReadyError == ""
}

// StatusLabel returns the overall status shown in the header.
func (m *Model) StatusLabel() (label, color string) {
	if m.data.Ingress == nil && m.data.Relay == nil {
		return "offline", "red"
	}
	if m.IsHealthy() {
		return "online", "green"
	}
	return "degraded", "yellow"
}

// relaySessionsLimit returns the configured relay session limit or 0.
func (m *Model) relaySessionsLimit() int {
	if m.data.Limits != nil {
		return m.data.Limits.MaxSessionsGlobal
	}
	return 0
}
