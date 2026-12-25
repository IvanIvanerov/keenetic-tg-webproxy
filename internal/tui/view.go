package tui

import (
	"fmt"
	"strings"
	"time"

	"keenetic-tg-webproxy/internal/monitor"
)

const (
	ansiReset = "\x1b[0m"

	codeBoldCyan   = "1;36"
	codeBoldWhite  = "1;37"
	codeBoldGreen  = "1;32"
	codeBoldYellow = "1;33"
	codeBoldRed    = "1;31"
	codeBoldBlue   = "1;34"
	codeDim        = "2"
	codeRed        = "31"
	codeGreen      = "32"
	codeYellow     = "33"
	codeBlue       = "34"
	codeMagenta    = "35"
	codeCyan       = "36"
	codeWhite      = "37"
	codeInverse    = "7"
	codeInvBold    = "1;7"
)

var sparkBlocks = []rune("▁▂▃▄▅▆▇█")

// Renderer formats the dashboard for one terminal size.
type Renderer struct {
	noColor       bool
	width         int
	height        int
	inner         int
	contentHeight int
	model         *Model
}

// Render returns a complete ANSI frame (or a plain frame when colors are
// disabled) for the current model state.
func (m *Model) Render() string {
	r := &Renderer{
		noColor:       m.noColor,
		width:         m.width,
		height:        m.height,
		inner:         m.width - 2,
		contentHeight: m.height - 4,
		model:         m,
	}
	if r.width < 58 || r.height < 14 || r.inner < 30 || r.contentHeight < 4 {
		return r.renderTooSmall()
	}

	lines := make([]string, 0, m.height)
	lines = append(lines, r.header())
	lines = append(lines, r.tabs())
	lines = append(lines, r.paint(strings.Repeat("─", r.inner), codeDim))
	content := r.renderTab()
	for i := 0; i < r.contentHeight; i++ {
		if i < len(content) {
			lines = append(lines, content[i])
		} else {
			lines = append(lines, strings.Repeat(" ", r.inner))
		}
	}
	lines = append(lines, r.footer())

	var b strings.Builder
	b.WriteString("\x1b[H")
	for i, line := range lines {
		b.WriteByte(' ')
		b.WriteString(line)
		b.WriteString(" \x1b[0m")
		if i < len(lines)-1 {
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\x1b[J")
	return b.String()
}

func (r *Renderer) renderTooSmall() string {
	message1 := "Terminal too small"
	message2 := fmt.Sprintf("need at least 58x14, current %dx%d", r.width, r.height)
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	b.WriteString(padRight(truncateWidth(message1, r.width), r.width))
	if r.height > 1 {
		b.WriteString("\r\n")
		b.WriteString(padRight(truncateWidth(message2, r.width), r.width))
	}
	return b.String()
}

func (r *Renderer) paint(text, code string) string {
	if r.noColor || code == "" || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + ansiReset
}

// cell truncates/pads plain text to width and applies one style to it.
func (r *Renderer) cell(text string, width int, code string) string {
	if width <= 0 {
		return ""
	}
	return r.paint(padRight(truncateWidth(text, width), width), code)
}

func (r *Renderer) header() string {
	wide := r.inner >= 80
	titleW := 22
	statusW := 12
	rightW := 20
	if !wide {
		titleW = 16
		statusW = 10
		rightW = 14
	}
	hostW := r.inner - titleW - statusW - rightW
	if hostW < 8 {
		hostW = 8
	}

	label, color := r.model.StatusLabel()
	statusColor := codeBoldGreen
	switch color {
	case "yellow":
		statusColor = codeBoldYellow
	case "red":
		statusColor = codeBoldRed
	}

	host := ""
	if r.model.data.Ingress != nil {
		host = r.model.data.Ingress.PublicHost
	}
	if host == "" {
		host = r.model.opts.IngressBase
	}
	updated := "--:--:--"
	if !r.model.refreshedAt.IsZero() {
		updated = r.model.refreshedAt.Local().Format("15:04:05")
	}
	if r.model.paused {
		updated = "PAUSED"
	}

	parts := []string{
		r.cell(" "+titleName, titleW, codeBoldCyan),
		r.cell(" ● "+label, statusW, statusColor),
		r.cell(" "+host, hostW, codeBoldWhite),
		r.cell(" "+updated, rightW, codeDim),
	}
	return strings.Join(parts, "")
}

const titleName = "keenetic-tg-webproxy"

func (r *Renderer) tabs() string {
	labels := make([]string, numTabs)
	used := 0
	if r.inner >= 72 {
		for i, name := range tabNames {
			labels[i] = fmt.Sprintf(" %d %s ", i+1, name)
			used += displayWidth(labels[i])
		}
		used += numTabs - 1
	}
	if used == 0 || used > r.inner {
		shortNames := []string{"Overv", "Sess", "Client", "Traffic", "Events", "System"}
		used = 0
		for i := range tabNames {
			labels[i] = fmt.Sprintf("%d %s", i+1, shortNames[i])
			used += displayWidth(labels[i])
		}
		used += numTabs - 1
	}

	var b strings.Builder
	for i, label := range labels {
		if i > 0 {
			b.WriteString(r.paint("│", codeDim))
		}
		code := codeDim
		if i == r.model.tab {
			code = codeInvBold
		}
		b.WriteString(r.paint(label, code))
	}
	if used < r.inner {
		b.WriteString(strings.Repeat(" ", r.inner-used))
	}
	return b.String()
}

func (r *Renderer) footer() string {
	keys := "1-6 tabs · Tab switch · ↑↓ select/scroll · PgUp/PgDn · p pause · r refresh · q quit"
	if r.inner < 86 {
		keys = "1-6 tabs · ↑↓ scroll · p pause · r refresh · q quit"
	}
	right := fmt.Sprintf("refresh %s", r.model.opts.Refresh)
	rightColor := codeDim
	errors := 0
	if r.model.data.IngressError != "" || r.model.data.IngressStale {
		errors++
	}
	if r.model.data.RelayError != "" || r.model.data.RelayStale {
		errors++
	}
	if r.model.data.ReadyError != "" || r.model.data.ReadyStatus == 503 {
		errors++
	}
	if r.model.paused {
		right = "PAUSED · refresh " + r.model.opts.Refresh.String()
		rightColor = codeYellow
	} else if errors > 0 {
		right = fmt.Sprintf("%d source issue(s) · %s", errors, r.model.opts.Refresh)
		rightColor = codeYellow
	}
	rightW := displayWidth(right) + 2
	if rightW > r.inner/2 {
		rightW = r.inner / 2
	}
	leftW := r.inner - rightW
	return r.cell(keys, leftW, codeDim) + r.cell(" "+right, rightW, rightColor)
}

func (r *Renderer) renderTab() []string {
	switch r.model.tab {
	case tabOverview:
		return r.overviewLines()
	case tabSessions:
		return r.sessionLines()
	case tabClients:
		return r.clientLines()
	case tabTraffic:
		return r.trafficLines()
	case tabEvents:
		return r.eventLines()
	case tabSystem:
		return r.systemLines()
	default:
		return nil
	}
}

func (r *Renderer) section(title string) string {
	text := truncateWidth("▍ "+title, r.inner)
	return r.paint(text, codeBoldCyan) + strings.Repeat(" ", maxInt(0, r.inner-displayWidth(text)))
}

func (r *Renderer) textLine(text, code string) string {
	return r.cell(text, r.inner, code)
}

func (r *Renderer) kv(label, value, valueCode string) string {
	labelW := 22
	if r.inner < 72 {
		labelW = 16
	}
	if labelW > r.inner-8 {
		labelW = maxInt(8, r.inner-8)
	}
	valueW := r.inner - labelW
	return r.cell(label, labelW, codeDim) + r.cell(value, valueW, valueCode)
}

func (r *Renderer) scrollable(lines []string, tab int) []string {
	height := r.contentHeight
	maxOffset := len(lines) - height
	if maxOffset < 0 {
		maxOffset = 0
	}
	r.model.maxOffset[tab] = maxOffset
	if r.model.offset[tab] > maxOffset {
		r.model.offset[tab] = maxOffset
	}
	if r.model.offset[tab] < 0 {
		r.model.offset[tab] = 0
	}
	start := r.model.offset[tab]
	end := start + height
	if end > len(lines) {
		end = len(lines)
	}
	return lines[start:end]
}

func (r *Renderer) now() time.Time {
	if r.model.data.Ingress != nil && !r.model.data.Ingress.GeneratedAt.IsZero() {
		return r.model.data.Ingress.GeneratedAt
	}
	if !r.model.refreshedAt.IsZero() {
		return r.model.refreshedAt
	}
	return time.Now().UTC()
}

// --- Overview ---------------------------------------------------------------

func (r *Renderer) overviewLines() []string {
	m := r.model
	d := m.data
	var lines []string

	lines = append(lines, r.section("Services"))
	ingressState := "offline"
	if d.Ingress != nil && !d.IngressStale {
		ingressState = "healthy"
	} else if d.Ingress != nil {
		ingressState = "stale (last known values)"
	}
	ingressLine := "ingress: " + ingressState
	if d.Ingress != nil {
		ingressLine += fmt.Sprintf(" · uptime %s · v%s", monitor.HumanDuration(d.Ingress.UptimeSeconds), d.Ingress.Version)
	}
	lines = append(lines, r.kv("ingress", ingressLine, statusColorFor(ingressState == "healthy" || d.Ingress != nil && d.IngressStale)))

	relayState := "offline"
	if d.Relay != nil && !d.RelayStale {
		relayState = "healthy"
	} else if d.Relay != nil {
		relayState = "stale"
	}
	relayLine := "relay: " + relayState
	if d.Relay != nil {
		relayLine += fmt.Sprintf(" · created %d · closed %d · dial failures %d",
			d.Relay.SessionsCreated, d.Relay.SessionsClosed, d.Relay.BackendDialFailures)
	}
	lines = append(lines, r.kv("tproxy-server", relayLine, statusColorFor(relayState == "healthy" || relayState == "stale")))

	readyText := "unknown"
	if d.ReadyError != "" {
		readyText = "unreachable: " + d.ReadyError
	} else if d.ReadyStatus != 0 {
		if d.Ready {
			readyText = "ready (HTTP 200)"
		} else {
			readyText = fmt.Sprintf("not ready (HTTP %d)", d.ReadyStatus)
		}
	}
	lines = append(lines, r.kv("backends", readyText, statusColorFor(d.Ready && d.ReadyError == "")))

	if d.IngressError != "" {
		lines = append(lines, r.textLine("ingress error: "+d.IngressError, codeYellow))
	}
	if d.RelayError != "" {
		lines = append(lines, r.textLine("relay error: "+d.RelayError, codeYellow))
	}
	if d.ReadyError != "" {
		lines = append(lines, r.textLine("readyz error: "+d.ReadyError, codeYellow))
	}

	lines = append(lines, r.section("Live now"))
	var relaySessions, relayStreams int64
	if d.Relay != nil {
		relaySessions = d.Relay.SessionsLive
		relayStreams = d.Relay.StreamsLive
	}
	sessionLimit := ""
	if d.Limits != nil && d.Limits.MaxSessionsGlobal > 0 {
		sessionLimit = fmt.Sprintf(" / %d", d.Limits.MaxSessionsGlobal)
	}
	streamLimit := ""
	if d.Limits != nil && d.Limits.MaxStreamsGlobal > 0 {
		streamLimit = fmt.Sprintf(" / %d", d.Limits.MaxStreamsGlobal)
	}
	var wsActive, rawActive, connectionsActive int64
	var httpActive int64
	if d.Ingress != nil {
		wsActive = d.Ingress.Counters.WSActive
		rawActive = d.Ingress.Counters.RawActive
		connectionsActive = d.Ingress.Counters.ConnectionsActive
		httpActive = d.Ingress.Counters.HTTPActive
	}
	lines = append(lines, r.kv("relay sessions", fmt.Sprintf("%d%s · streams %d%s",
		relaySessions, sessionLimit, relayStreams, streamLimit), ""))
	liveLine := fmt.Sprintf("ws active %d · raw LAN %d · http in flight %d · connections %d",
		wsActive, rawActive, httpActive, connectionsActive)
	if d.Relay != nil {
		liveLine += fmt.Sprintf(" · pending %s", monitor.HumanBytesU(uint64(maxInt64(0, d.Relay.PendingBytes))))
	}
	lines = append(lines, r.kv("ingress", liveLine, ""))

	lines = append(lines, r.section("Traffic"))
	var relayUpRate, relayDownRate, ingressUpRate, ingressDownRate float64
	if n := len(m.history); n > 0 {
		last := m.history[n-1]
		relayUpRate, relayDownRate = last.RelayUpRate, last.RelayDownRate
		ingressUpRate, ingressDownRate = last.IngressUpRate, last.IngressDownRate
	}
	var relayUpTotal, relayDownTotal, wsUp, wsDown, rawUp, rawDown uint64
	if d.Relay != nil {
		relayUpTotal, relayDownTotal = d.Relay.BytesUp, d.Relay.BytesDown
	}
	var httpTotal uint64
	var siteReqs, bridgeReqs, sessionIssued, wsOpened, rawConns uint64
	var resp2xx, resp4xx, resp5xx, proxyErrs, limitHits, dialFailures uint64
	if d.Ingress != nil {
		c := d.Ingress.Counters
		wsUp, wsDown = c.WSBytesUpTotal, c.WSBytesDownTotal
		rawUp, rawDown = c.RawBytesUpTotal, c.RawBytesDownTotal
		httpTotal = c.HTTPRequestsTotal
		siteReqs, bridgeReqs, sessionIssued, wsOpened, rawConns = c.SiteRequestsTotal, c.BridgeRequestsTotal, c.SessionIssuedTotal, c.WSOpenedTotal, c.RawConnectionsTotal
		resp2xx, resp4xx, resp5xx = c.HTTPResponses2xx, c.HTTPResponses4xx, c.HTTPResponses5xx
		proxyErrs = c.ProxyErrorsTotal
	}
	if d.Relay != nil {
		limitHits, dialFailures = d.Relay.LimitHits, d.Relay.BackendDialFailures
	}
	lines = append(lines, r.kv("relay", fmt.Sprintf("↑ %s (%s)   ↓ %s (%s)",
		monitor.HumanRate(relayUpRate), monitor.HumanBytesU(relayUpTotal),
		monitor.HumanRate(relayDownRate), monitor.HumanBytesU(relayDownTotal)), ""))
	lines = append(lines, r.kv("ingress", fmt.Sprintf("↑ %s (%s)   ↓ %s (%s)",
		monitor.HumanRate(ingressUpRate), monitor.HumanBytesU(wsUp+rawUp),
		monitor.HumanRate(ingressDownRate), monitor.HumanBytesU(wsDown+rawDown)), ""))

	lines = append(lines, r.section("Activity"))
	lines = append(lines, r.kv("requests", fmt.Sprintf("site %d · bridge %d · session %d · ws %d · raw %d",
		siteReqs, bridgeReqs, sessionIssued, wsOpened, rawConns), ""))
	lines = append(lines, r.kv("health", fmt.Sprintf("http %d total · 2xx %d · 4xx %d · 5xx %d · proxy errors %d",
		httpTotal, resp2xx, resp4xx, resp5xx, proxyErrs), ""))
	lines = append(lines, r.kv("limits/errors", fmt.Sprintf("limit hits %d · dial failures %d", limitHits, dialFailures), ""))

	lines = append(lines, r.section("Last 2m trend"))
	trendSessions := sampleInt(m.history, func(s Sample) int64 { return s.RelaySessions })
	trendWS := sampleInt(m.history, func(s Sample) int64 { return s.WSActive })
	trendDown := sampleFloat(m.history, func(s Sample) float64 { return s.RelayDownRate })
	lines = append(lines,
		r.chartRow("relay sessions", trendSessions,
			fmt.Sprintf("%.0f", lastValue(trendSessions)), fmt.Sprintf("peak %.0f", peakValue(trendSessions)), codeCyan),
		r.chartRow("ws sessions", trendWS,
			fmt.Sprintf("%.0f", lastValue(trendWS)), fmt.Sprintf("peak %.0f", peakValue(trendWS)), codeGreen),
		r.chartRow("relay down", trendDown,
			monitor.HumanRate(lastValue(trendDown)), "peak "+monitor.HumanRate(peakValue(trendDown)), codeBlue),
	)
	return r.scrollable(lines, tabOverview)
}

func statusColorFor(healthy bool) string {
	if healthy {
		return codeGreen
	}
	return codeYellow
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func sampleInt(history []Sample, get func(Sample) int64) []float64 {
	values := make([]float64, len(history))
	for i, sample := range history {
		values[i] = float64(get(sample))
	}
	return values
}

func sampleFloat(history []Sample, get func(Sample) float64) []float64 {
	values := make([]float64, len(history))
	for i, sample := range history {
		values[i] = get(sample)
	}
	return values
}

func lastValue(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	return values[len(values)-1]
}

func peakValue(values []float64) float64 {
	peak := 0.0
	for _, v := range values {
		if v > peak {
			peak = v
		}
	}
	return peak
}

func sparkline(values []float64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	peak := peakValue(values)
	var b strings.Builder
	for i := 0; i < width-len(values); i++ {
		b.WriteByte(' ')
	}
	for _, v := range values {
		if v < 0 {
			v = 0
		}
		index := 0
		if peak > 0 {
			index = int(v/peak*float64(len(sparkBlocks)-1) + 0.5)
			if index < 0 {
				index = 0
			}
			if index >= len(sparkBlocks) {
				index = len(sparkBlocks) - 1
			}
		}
		b.WriteRune(sparkBlocks[index])
	}
	return b.String()
}

// --- table helpers ----------------------------------------------------------

type tableCol struct {
	title string
	width int
	right bool
}

func renderTableHeader(cols []tableCol, style *Renderer) string {
	var b strings.Builder
	for _, col := range cols {
		b.WriteString(style.cell(col.title, col.width, codeBoldCyan))
	}
	return b.String()
}

func renderTableRow(cells []string, cols []tableCol, style *Renderer, selected bool, rowCode string) string {
	var b strings.Builder
	for i, col := range cols {
		text := ""
		if i < len(cells) {
			text = cells[i]
		}
		innerWidth := maxInt(0, col.width-1)
		if col.right {
			b.WriteString(padLeft(truncateWidth(text, innerWidth), innerWidth) + " ")
		} else {
			b.WriteString(padRight(truncateWidth(text, innerWidth), innerWidth) + " ")
		}
	}
	line := b.String()
	if displayWidth(line) < style.inner {
		line += strings.Repeat(" ", style.inner-displayWidth(line))
	}
	line = padRight(truncateWidth(line, style.inner), style.inner)
	if selected {
		return style.paint(line, codeInvBold)
	}
	if rowCode != "" {
		return style.paint(line, rowCode)
	}
	return line
}

// --- Sessions ---------------------------------------------------------------

func sessionColumns(inner int) (cols []tableCol) {
	if inner < 74 {
		clientW := inner - (2 + 9 + 7 + 6 + 8 + 8)
		if clientW < 10 {
			clientW = 10
		}
		return []tableCol{
			{title: "", width: 2},
			{title: "ID", width: 9},
			{title: "CLIENT", width: clientW},
			{title: "AGE", width: 7, right: true},
			{title: "IDLE", width: 6, right: true},
			{title: "UP", width: 8, right: true},
			{title: "DOWN", width: 8, right: true},
		}
	}
	if inner < 92 {
		return []tableCol{
			{title: "", width: 2},
			{title: "ID", width: 9},
			{title: "CLIENT", width: 17},
			{title: "AGE", width: 7, right: true},
			{title: "IDLE", width: 6, right: true},
			{title: "UP", width: 9, right: true},
			{title: "DOWN", width: 9, right: true},
			{title: "USER-AGENT", width: inner - 59},
		}
	}
	return []tableCol{
		{title: "", width: 2},
		{title: "ID", width: 9},
		{title: "CLIENT", width: 17},
		{title: "AGE", width: 7, right: true},
		{title: "IDLE", width: 6, right: true},
		{title: "UP", width: 9, right: true},
		{title: "DOWN", width: 9, right: true},
		{title: "TOTAL", width: 9, right: true},
		{title: "USER-AGENT", width: inner - 68},
	}
}

func (r *Renderer) sessionLines() []string {
	m := r.model
	d := m.data
	H := r.contentHeight
	var lines []string
	if d.Ingress == nil {
		lines = append(lines, r.section("Sessions"))
		lines = append(lines, r.textLine("Ingress stats are unavailable. Check that tg-webproxy-ingress is running", codeYellow))
		lines = append(lines, r.textLine("and that --ingress points to its admin listener (default 127.0.0.1:8084).", codeDim))
		return lines
	}
	snapshot := d.Ingress
	active := snapshot.ActiveSessions
	closed := snapshot.RecentSessions
	now := r.now()

	showDetail := H >= 14
	showRecent := H >= 18
	recentRows := 0
	if showRecent {
		recentRows = 2
		if H >= 24 {
			recentRows = 3
		}
	}
	reserve := 2 // title + table header
	if showDetail {
		reserve += 2
	}
	if showRecent {
		reserve += 2 + recentRows
	}
	activeVisible := H - reserve
	if activeVisible < 1 {
		activeVisible = 1
	}

	relayInfo := ""
	if d.Relay != nil {
		relayInfo = fmt.Sprintf("   ·   relay live: %d", d.Relay.SessionsLive)
	}
	lines = append(lines, r.textLine(fmt.Sprintf("▍ Active WebSocket sessions: %d%s", len(active), relayInfo), codeBoldCyan))

	cols := sessionColumns(r.inner)
	lines = append(lines, renderTableHeader(cols, r))

	selected := m.selected[tabSessions]
	if len(active) == 0 {
		lines = append(lines, r.textLine("  No active WebSocket sessions. Connect a Telegram client through the WEB proxy.", codeDim))
	} else {
		offset := m.offset[tabSessions]
		if selected < offset {
			offset = selected
		}
		if selected >= offset+activeVisible {
			offset = selected - activeVisible + 1
		}
		if offset > len(active)-activeVisible {
			offset = len(active) - activeVisible
		}
		if offset < 0 {
			offset = 0
		}
		m.offset[tabSessions] = offset
		end := offset + activeVisible
		if end > len(active) {
			end = len(active)
		}
		for i := offset; i < end; i++ {
			s := active[i]
			age := now.Sub(s.OpenedAt).Seconds()
			idle := now.Sub(s.LastActivityAt).Seconds()
			if age < 0 {
				age = 0
			}
			if idle < 0 {
				idle = 0
			}
			marker := ""
			if i == selected {
				marker = "▸"
			}
			cells := []string{
				marker,
				s.ID,
				s.ClientIP,
				monitor.HumanDuration(age),
				monitor.HumanDuration(idle),
				monitor.HumanBytesU(s.BytesUp),
				monitor.HumanBytesU(s.BytesDown),
			}
			if r.inner >= 92 {
				cells = append(cells, monitor.HumanBytesU(s.BytesUp+s.BytesDown), s.UserAgent)
			} else if r.inner >= 74 {
				cells = append(cells, s.UserAgent)
			}
			lines = append(lines, renderTableRow(cells, cols, r, i == selected, ""))
		}
	}

	if showRecent {
		lines = append(lines, r.textLine(fmt.Sprintf("▍ Recently closed: %d", len(closed)), codeBoldCyan))
		recentCols := []tableCol{
			{title: "ID", width: 9},
			{title: "CLIENT", width: 17},
			{title: "DURATION", width: 10, right: true},
			{title: "UP", width: 9, right: true},
			{title: "DOWN", width: 9, right: true},
			{title: "CLOSED", width: 9},
		}
		if r.inner < 74 {
			recentCols = []tableCol{
				{title: "ID", width: 9},
				{title: "CLIENT", width: maxInt(12, r.inner-9-9-8-8)},
				{title: "DURATION", width: 9, right: true},
				{title: "UP", width: 8, right: true},
				{title: "DOWN", width: 8, right: true},
			}
		}
		// Fit the last column to the exact remaining width.
		fixed := 0
		for i := 0; i < len(recentCols)-1; i++ {
			fixed += recentCols[i].width
		}
		if fixed < r.inner {
			last := &recentCols[len(recentCols)-1]
			if r.inner >= 74 {
				last.width = r.inner - fixed
			} else {
				last.width = r.inner - fixed
			}
		}
		lines = append(lines, renderTableHeader(recentCols, r))
		if len(closed) == 0 {
			lines = append(lines, r.textLine("  No closed sessions recorded yet.", codeDim))
		} else {
			limit := recentRows
			if limit > len(closed) {
				limit = len(closed)
			}
			for i := 0; i < limit; i++ {
				c := closed[i]
				cells := []string{
					c.ID,
					c.ClientIP,
					monitor.HumanDuration(c.DurationSeconds),
					monitor.HumanBytesU(c.BytesUp),
					monitor.HumanBytesU(c.BytesDown),
				}
				if r.inner >= 74 {
					cells = append(cells, c.ClosedAt.Local().Format("15:04:05"))
				}
				lines = append(lines, renderTableRow(cells, recentCols, r, false, codeDim))
			}
		}
	}

	if showDetail {
		if len(active) > 0 {
			s := active[selected]
			line1 := fmt.Sprintf("Selected: id=%s client=%s opened=%s age=%s idle=%s up=%s down=%s carrier=%s",
				s.ID, s.ClientIP, s.OpenedAt.Local().Format("15:04:05"),
				monitor.HumanDuration(now.Sub(s.OpenedAt).Seconds()),
				monitor.HumanDuration(now.Sub(s.LastActivityAt).Seconds()),
				monitor.HumanBytesU(s.BytesUp), monitor.HumanBytesU(s.BytesDown), s.Carrier)
			ua := s.UserAgent
			if ua == "" {
				ua = "(none)"
			}
			lines = append(lines, r.textLine(line1, codeBoldWhite))
			lines = append(lines, r.textLine("UA: "+ua, codeDim))
		} else {
			relayLive := int64(0)
			if d.Relay != nil {
				relayLive = d.Relay.SessionsLive
			}
			lines = append(lines, r.textLine(fmt.Sprintf("Relay reports %d live session(s); WebSocket session details appear here once a client connects.", relayLive), codeDim))
			lines = append(lines, r.textLine("Session IDs are short hashes of the WebSocket subprotocol token, never the token itself.", codeDim))
		}
	}
	return lines
}

// --- Clients ----------------------------------------------------------------

func clientColumns(inner int) []tableCol {
	if inner >= 88 {
		return []tableCol{
			{title: "CLIENT IP", width: 17},
			{title: "USER-AGENT", width: inner - 70},
			{title: "WS", width: 4, right: true},
			{title: "RAW", width: 4, right: true},
			{title: "HTTP", width: 7, right: true},
			{title: "BRIDGE", width: 7, right: true},
			{title: "SESS", width: 6, right: true},
			{title: "UP", width: 9, right: true},
			{title: "DOWN", width: 9, right: true},
			{title: "LAST", width: 7, right: true},
		}
	}
	if inner >= 70 {
		lastW := inner - 61
		return []tableCol{
			{title: "CLIENT IP", width: 17},
			{title: "WS", width: 4, right: true},
			{title: "RAW", width: 4, right: true},
			{title: "HTTP", width: 7, right: true},
			{title: "BRIDGE", width: 7, right: true},
			{title: "SESS", width: 6, right: true},
			{title: "UP", width: 8, right: true},
			{title: "DOWN", width: 8, right: true},
			{title: "LAST", width: lastW, right: true},
		}
	}
	lastW := inner - 46
	return []tableCol{
		{title: "CLIENT IP", width: 15},
		{title: "WS", width: 3, right: true},
		{title: "RAW", width: 3, right: true},
		{title: "HTTP", width: 6, right: true},
		{title: "SESS", width: 5, right: true},
		{title: "UP", width: 7, right: true},
		{title: "DOWN", width: 7, right: true},
		{title: "LAST", width: lastW, right: true},
	}
}

func (r *Renderer) clientLines() []string {
	m := r.model
	d := m.data
	H := r.contentHeight
	var lines []string
	if d.Ingress == nil {
		lines = append(lines, r.section("Clients"))
		lines = append(lines, r.textLine("Ingress stats are unavailable; client activity cannot be shown.", codeYellow))
		return lines
	}
	clients := d.Ingress.Clients
	now := r.now()
	showDetail := H >= 14
	showNote := H >= 10
	reserve := 2
	if showDetail {
		reserve += 2
	}
	if showNote {
		reserve++
	}
	visible := H - reserve
	if visible < 1 {
		visible = 1
	}
	lines = append(lines, r.textLine(fmt.Sprintf("▍ Clients: %d tracked (grouped by remote address and User-Agent)", len(clients)), codeBoldCyan))
	cols := clientColumns(r.inner)
	lines = append(lines, renderTableHeader(cols, r))

	selected := m.selected[tabClients]
	if len(clients) == 0 {
		lines = append(lines, r.textLine("  No client activity recorded yet.", codeDim))
	} else {
		offset := m.offset[tabClients]
		if selected < offset {
			offset = selected
		}
		if selected >= offset+visible {
			offset = selected - visible + 1
		}
		if offset > len(clients)-visible {
			offset = len(clients) - visible
		}
		if offset < 0 {
			offset = 0
		}
		m.offset[tabClients] = offset
		end := offset + visible
		if end > len(clients) {
			end = len(clients)
		}
		for i := offset; i < end; i++ {
			c := clients[i]
			last := now.Sub(c.LastSeen).Seconds()
			if last < 0 {
				last = 0
			}
			marker := "  "
			if i == selected {
				marker = "▸ "
			}
			cells := []string{marker + c.IP}
			if r.inner >= 88 {
				cells = append(cells, c.UserAgent)
			}
			cells = append(cells,
				fmt.Sprintf("%d", c.ActiveWS),
				fmt.Sprintf("%d", c.ActiveRaw),
				fmt.Sprintf("%d", c.HTTPRequests),
			)
			if r.inner >= 70 {
				cells = append(cells, fmt.Sprintf("%d", c.BridgeRequests))
			}
			cells = append(cells,
				fmt.Sprintf("%d", c.SessionsIssued),
				monitor.HumanBytesU(c.BytesUp),
				monitor.HumanBytesU(c.BytesDown),
				monitor.HumanDuration(last),
			)
			lines = append(lines, renderTableRow(cells, cols, r, i == selected, ""))
		}
	}

	if showDetail && len(clients) > 0 {
		c := clients[selected]
		line1 := fmt.Sprintf("Selected: ip=%s ws=%d raw=%d http=%d bridge=%d sessions=%d issued=%d",
			c.IP, c.ActiveWS, c.ActiveRaw, c.HTTPRequests, c.BridgeRequests, c.SessionRequests, c.SessionsIssued)
		ua := c.UserAgent
		if ua == "" {
			ua = "(none)"
		}
		line2 := fmt.Sprintf("UA: %s · up=%s down=%s · first=%s last=%s",
			ua, monitor.HumanBytesU(c.BytesUp), monitor.HumanBytesU(c.BytesDown),
			c.FirstSeen.Local().Format("15:04:05"), c.LastSeen.Local().Format("15:04:05"))
		lines = append(lines, r.textLine(line1, codeBoldWhite))
		lines = append(lines, r.textLine(line2, codeDim))
	}
	if showNote {
		lines = append(lines, r.textLine("Note: KeenDNS masks external client IPs (all external traffic arrives from the router).", codeDim))
	}
	return lines
}

// --- Traffic ----------------------------------------------------------------

func (r *Renderer) chartRow(label string, values []float64, currentText, peakText, color string) string {
	labelW := 18
	if r.inner < 76 {
		labelW = 14
	}
	curW := 12
	if r.inner < 72 {
		curW = 10
	}
	peakW := 0
	if r.inner >= 84 {
		peakW = 18
	}
	chartW := r.inner - labelW - 1 - curW - peakW
	if chartW < 6 {
		peakW = 0
		chartW = r.inner - labelW - 1 - curW
	}
	if chartW < 4 {
		curW = maxInt(0, r.inner-labelW-5)
		chartW = maxInt(0, r.inner-labelW-curW-1)
	}
	parts := []string{
		r.cell(label, labelW, codeDim),
		r.cell(sparkline(values, chartW), chartW, color),
	}
	if curW > 0 {
		parts = append(parts, r.cell(" "+currentText, curW+1, codeBoldWhite))
	}
	if peakW > 0 {
		parts = append(parts, r.cell(" "+peakText, peakW, codeDim))
	}
	line := strings.Join(parts, "")
	if displayWidth(line) < r.inner {
		line += strings.Repeat(" ", r.inner-displayWidth(line))
	}
	return line
}

func (r *Renderer) trafficLines() []string {
	m := r.model
	d := m.data
	var lines []string
	history := m.history
	period := "no samples yet"
	if len(history) > 0 {
		span := history[len(history)-1].Time.Sub(history[0].Time).Seconds()
		period = fmt.Sprintf("%d samples / %s", len(history), monitor.HumanDuration(span))
	}
	lines = append(lines, r.section("Throughput history ("+period+")"))
	relayUpVals := sampleFloat(history, func(s Sample) float64 { return s.RelayUpRate })
	relayDownVals := sampleFloat(history, func(s Sample) float64 { return s.RelayDownRate })
	ingressUpVals := sampleFloat(history, func(s Sample) float64 { return s.IngressUpRate })
	ingressDownVals := sampleFloat(history, func(s Sample) float64 { return s.IngressDownRate })
	httpRateVals := sampleFloat(history, func(s Sample) float64 { return s.HTTPRate })
	lines = append(lines,
		r.chartRow("relay download", relayDownVals, monitor.HumanRate(lastValue(relayDownVals)), "peak "+monitor.HumanRate(peakValue(relayDownVals)), codeCyan),
		r.chartRow("relay upload", relayUpVals, monitor.HumanRate(lastValue(relayUpVals)), "peak "+monitor.HumanRate(peakValue(relayUpVals)), codeBlue),
		r.chartRow("ingress→client", ingressDownVals, monitor.HumanRate(lastValue(ingressDownVals)), "peak "+monitor.HumanRate(peakValue(ingressDownVals)), codeGreen),
		r.chartRow("client→ingress", ingressUpVals, monitor.HumanRate(lastValue(ingressUpVals)), "peak "+monitor.HumanRate(peakValue(ingressUpVals)), codeMagenta),
		r.chartRow("http requests/s", httpRateVals, fmt.Sprintf("%.1f/s", lastValue(httpRateVals)), fmt.Sprintf("peak %.1f/s", peakValue(httpRateVals)), codeYellow),
	)

	lines = append(lines, r.section("Sessions history"))
	relaySessions := sampleInt(history, func(s Sample) int64 { return s.RelaySessions })
	relayStreams := sampleInt(history, func(s Sample) int64 { return s.RelayStreams })
	wsSessions := sampleInt(history, func(s Sample) int64 { return s.WSActive })
	rawSessions := sampleInt(history, func(s Sample) int64 { return s.RawActive })
	lines = append(lines,
		r.chartRow("relay sessions", relaySessions, fmt.Sprintf("%.0f", lastValue(relaySessions)), fmt.Sprintf("peak %.0f", peakValue(relaySessions)), codeCyan),
		r.chartRow("relay streams", relayStreams, fmt.Sprintf("%.0f", lastValue(relayStreams)), fmt.Sprintf("peak %.0f", peakValue(relayStreams)), codeBlue),
		r.chartRow("websocket active", wsSessions, fmt.Sprintf("%.0f", lastValue(wsSessions)), fmt.Sprintf("peak %.0f", peakValue(wsSessions)), codeGreen),
		r.chartRow("raw LAN active", rawSessions, fmt.Sprintf("%.0f", lastValue(rawSessions)), fmt.Sprintf("peak %.0f", peakValue(rawSessions)), codeYellow),
	)

	lines = append(lines, r.section("Cumulative counters"))
	var relayUp, relayDown, wsUp, wsDown, rawUp, rawDown uint64
	var httpReq, r2xx, r4xx, r5xx uint64
	if d.Relay != nil {
		relayUp, relayDown = d.Relay.BytesUp, d.Relay.BytesDown
	}
	if d.Ingress != nil {
		c := d.Ingress.Counters
		wsUp, wsDown = c.WSBytesUpTotal, c.WSBytesDownTotal
		rawUp, rawDown = c.RawBytesUpTotal, c.RawBytesDownTotal
		httpReq, r2xx, r4xx, r5xx = c.HTTPRequestsTotal, c.HTTPResponses2xx, c.HTTPResponses4xx, c.HTTPResponses5xx
	}
	lines = append(lines,
		r.kv("relay traffic", fmt.Sprintf("↑ %s   ↓ %s", monitor.HumanBytesU(relayUp), monitor.HumanBytesU(relayDown)), ""),
		r.kv("ingress traffic", fmt.Sprintf("ws %s/%s · raw %s/%s · total %s", monitor.HumanBytesU(wsUp), monitor.HumanBytesU(wsDown), monitor.HumanBytesU(rawUp), monitor.HumanBytesU(rawDown), monitor.HumanBytesU(wsUp+wsDown+rawUp+rawDown)), ""),
		r.kv("http", fmt.Sprintf("%d requests · 2xx %d · 4xx %d · 5xx %d", httpReq, r2xx, r4xx, r5xx), ""),
	)
	return r.scrollable(lines, tabTraffic)
}

// --- Events -----------------------------------------------------------------

func eventColumns(inner int) []tableCol {
	if inner >= 78 {
		return []tableCol{
			{title: "TIME", width: 9},
			{title: "LEVEL", width: 6},
			{title: "KIND", width: 20},
			{title: "CLIENT", width: 17},
			{title: "SESSION", width: 10},
			{title: "DETAIL", width: inner - 62},
		}
	}
	if inner >= 70 {
		return []tableCol{
			{title: "TIME", width: 9},
			{title: "LEVEL", width: 6},
			{title: "KIND", width: 18},
			{title: "CLIENT", width: 15},
			{title: "DETAIL", width: inner - 48},
		}
	}
	return []tableCol{
		{title: "TIME", width: 9},
		{title: "LEVEL", width: 6},
		{title: "KIND", width: 20},
		{title: "DETAIL", width: inner - 35},
	}
}

func (r *Renderer) eventLines() []string {
	m := r.model
	d := m.data
	H := r.contentHeight
	var lines []string
	if d.Ingress == nil {
		lines = append(lines, r.section("Events"))
		lines = append(lines, r.textLine("Ingress stats are unavailable; events cannot be shown.", codeYellow))
		return lines
	}
	events := d.Ingress.Events
	showDetail := H >= 12
	reserve := 2 // title + header
	if showDetail {
		reserve += 2
	}
	visible := H - reserve
	if visible < 1 {
		visible = 1
	}
	lines = append(lines, r.textLine(fmt.Sprintf("▍ Events: %d (newest first)", len(events)), codeBoldCyan))
	cols := eventColumns(r.inner)
	lines = append(lines, renderTableHeader(cols, r))

	selected := m.selected[tabEvents]
	if len(events) == 0 {
		lines = append(lines, r.textLine("  No events recorded yet.", codeDim))
	} else {
		offset := m.offset[tabEvents]
		if selected < offset {
			offset = selected
		}
		if selected >= offset+visible {
			offset = selected - visible + 1
		}
		if offset > len(events)-visible {
			offset = len(events) - visible
		}
		if offset < 0 {
			offset = 0
		}
		m.offset[tabEvents] = offset
		end := offset + visible
		if end > len(events) {
			end = len(events)
		}
		for i := offset; i < end; i++ {
			ev := events[i]
			client := ev.ClientIP
			if client == "" {
				client = "-"
			}
			session := ev.SessionID
			if session == "" {
				session = "-"
			}
			detail := ev.Detail
			if detail == "" {
				detail = "-"
			}
			cells := []string{ev.Time.Local().Format("15:04:05"), ev.Level, ev.Kind}
			if r.inner >= 78 {
				cells = append(cells, client, session, detail)
			} else if r.inner >= 70 {
				cells = append(cells, client, detail)
			} else {
				cells = append(cells, detail)
			}
			rowCode := ""
			switch ev.Level {
			case "error":
				rowCode = codeRed
			case "warn":
				rowCode = codeYellow
			default:
				rowCode = ""
			}
			lines = append(lines, renderTableRow(cells, cols, r, i == selected, rowCode))
		}
	}
	if showDetail {
		if len(events) > 0 && selected < len(events) {
			ev := events[selected]
			line1 := fmt.Sprintf("Selected: %s %s %s", ev.Time.Local().Format("2006-01-02 15:04:05"), ev.Level, ev.Kind)
			if ev.ClientIP != "" {
				line1 += " · client=" + ev.ClientIP
			}
			if ev.SessionID != "" {
				line1 += " · session=" + ev.SessionID
			}
			lines = append(lines, r.textLine(line1, codeBoldWhite))
			detail := ev.Detail
			if detail == "" {
				detail = "(no additional detail)"
			}
			lines = append(lines, r.textLine("Detail: "+detail, codeDim))
		} else {
			lines = append(lines, r.textLine("Events are sanitized: no request paths, query strings, capabilities, or tokens are stored.", codeDim))
			lines = append(lines, "")
		}
	}
	return lines
}

// --- System -----------------------------------------------------------------

func (r *Renderer) systemLines() []string {
	m := r.model
	d := m.data
	var lines []string
	s := d.System
	lines = append(lines, r.section("Host"))
	lines = append(lines,
		r.kv("hostname", s.Hostname, ""),
		r.kv("os", s.OS, ""),
		r.kv("kernel", s.Kernel, ""),
		r.kv("uptime", monitor.HumanDuration(s.UptimeSeconds), ""),
		r.kv("load average", fmt.Sprintf("%.2f  %.2f  %.2f", s.Load1, s.Load5, s.Load15), ""),
		r.kv("cpu", fmt.Sprintf("%d logical CPUs", s.CPUs), ""),
	)
	if s.MemTotal > 0 {
		used := uint64(0)
		if s.MemTotal > s.MemAvailable {
			used = s.MemTotal - s.MemAvailable
		}
		pct := float64(used) / float64(s.MemTotal) * 100
		lines = append(lines, r.kv("memory", fmt.Sprintf("%s / %s used (%.0f%%), %s available",
			monitor.HumanBytesU(used), monitor.HumanBytesU(s.MemTotal), pct, monitor.HumanBytesU(s.MemAvailable)), ""))
	}

	lines = append(lines, r.section("Ingress service"))
	if d.Ingress != nil {
		lines = append(lines,
			r.kv("public host", d.Ingress.PublicHost, ""),
			r.kv("listen", d.Ingress.Listen, ""),
			r.kv("http backend", d.Ingress.HTTPBackend, ""),
			r.kv("raw backend", d.Ingress.RawBackend, ""),
			r.kv("version", d.Ingress.Version, ""),
			r.kv("uptime", monitor.HumanDuration(d.Ingress.UptimeSeconds), ""),
		)
	} else {
		lines = append(lines, r.kv("stats", "unavailable", codeYellow))
		if d.IngressError != "" {
			lines = append(lines, r.kv("error", d.IngressError, codeYellow))
		}
	}
	lines = append(lines,
		r.kv("stats endpoint", m.opts.IngressBase+"/stats", ""),
		r.kv("metrics endpoint", m.opts.IngressBase+"/metrics", ""),
	)

	lines = append(lines, r.section("Relay service (tproxy-server)"))
	lines = append(lines, r.kv("metrics endpoint", m.opts.TProxyBase+"/metrics", ""))
	if d.Relay != nil {
		lines = append(lines,
			r.kv("live sessions", fmt.Sprintf("%d", d.Relay.SessionsLive), ""),
			r.kv("live streams", fmt.Sprintf("%d", d.Relay.StreamsLive), ""),
			r.kv("pending", fmt.Sprintf("%s / %d items", monitor.HumanBytesU(uint64(maxInt64(0, d.Relay.PendingBytes))), d.Relay.PendingItems), ""),
			r.kv("backend dials", fmt.Sprintf("%d in flight · %d failures total", d.Relay.BackendDialsInFlight, d.Relay.BackendDialFailures), ""),
			r.kv("sessions total", fmt.Sprintf("%d created · %d closed", d.Relay.SessionsCreated, d.Relay.SessionsClosed), ""),
			r.kv("streams total", fmt.Sprintf("%d opened · %d rejected", d.Relay.StreamsOpened, d.Relay.StreamsRejected), ""),
			r.kv("limit hits", fmt.Sprintf("%d", d.Relay.LimitHits), ""),
		)
	} else {
		lines = append(lines, r.kv("metrics", "unavailable", codeYellow))
		if d.RelayError != "" {
			lines = append(lines, r.kv("error", d.RelayError, codeYellow))
		}
	}

	lines = append(lines, r.section("Configuration limits (tproxy-server config.json)"))
	if d.Limits != nil {
		lines = append(lines,
			r.kv("max sessions global", fmt.Sprintf("%d", d.Limits.MaxSessionsGlobal), ""),
			r.kv("max streams global", fmt.Sprintf("%d", d.Limits.MaxStreamsGlobal), ""),
			r.kv("max streams/session", fmt.Sprintf("%d", d.Limits.MaxStreamsPerSession), ""),
			r.kv("max sessions per IP", fmt.Sprintf("%d%s", d.Limits.MaxSessionsPerIP, unlimitedSuffix(d.Limits.MaxSessionsPerIP)), ""),
			r.kv("max backend dials", fmt.Sprintf("%d", d.Limits.MaxBackendDialsInFlight), ""),
			r.kv("new sessions/min", fmt.Sprintf("%d", d.Limits.NewSessionsPerMinute), ""),
			r.kv("max pending global", fmt.Sprintf("%s / %d items", monitor.HumanBytesU(uint64(maxInt64(0, d.Limits.MaxPendingGlobal))), d.Limits.MaxPendingItemsGlobal), ""),
		)
	} else if d.LimitsError != "" {
		lines = append(lines, r.kv("config", d.LimitsError, codeYellow))
	} else {
		lines = append(lines, r.kv("config", "not loaded (use --config PATH to show limits)", codeDim))
	}
	if d.LimitsSource != "" {
		lines = append(lines, r.kv("config path", d.LimitsSource, codeDim))
	}

	lines = append(lines, r.section("Dashboard"))
	lines = append(lines,
		r.kv("version", m.opts.Version, ""),
		r.kv("refresh", m.opts.Refresh.String(), ""),
		r.kv("history", fmt.Sprintf("%d / %d samples", len(m.history), maxHistory), ""),
		r.kv("backend health", readySummary(d), ""),
	)
	if d.ReadyError != "" {
		lines = append(lines, r.kv("readyz error", d.ReadyError, codeYellow))
	}
	return r.scrollable(lines, tabSystem)
}

func unlimitedSuffix(value int) string {
	if value == 0 {
		return " (unlimited)"
	}
	return ""
}

func readySummary(d Data) string {
	if d.ReadyError != "" {
		return "unreachable: " + d.ReadyError
	}
	if d.ReadyStatus == 200 && d.Ready {
		return "ready"
	}
	if d.ReadyStatus != 0 {
		return fmt.Sprintf("not ready (HTTP %d)", d.ReadyStatus)
	}
	return "unknown"
}
