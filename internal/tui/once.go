package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"keenetic-tg-webproxy/internal/monitor"
)

// RunOnce collects one snapshot and writes it as JSON or a plain-text report.
func RunOnce(ctx context.Context, opts Options) error {
	data, err := BuildOnce(ctx, opts)
	if err != nil {
		return err
	}
	if opts.JSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		return encoder.Encode(data)
	}
	return WritePlainReport(os.Stdout, data, opts)
}

func overallStatusText(data Data) string {
	if data.Ingress == nil && data.Relay == nil {
		return "offline"
	}
	healthy := data.Ingress != nil && !data.IngressStale && data.IngressError == "" &&
		data.Relay != nil && !data.RelayStale && data.RelayError == "" &&
		data.Ready && data.ReadyError == ""
	if healthy {
		return "online"
	}
	return "degraded"
}

// WritePlainReport renders a human-readable non-interactive snapshot.
func WritePlainReport(out io.Writer, data Data, opts Options) error {
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	collected := data.CollectedAt.Local().Format("2006-01-02 15:04:05 MST")
	fmt.Fprintf(out, "keenetic-tg-webproxy %s — monitoring snapshot (%s)\n", version, collected)
	fmt.Fprintf(out, "status: %s\n", overallStatusText(data))
	if data.IngressError != "" {
		fmt.Fprintf(out, "ingress error: %s\n", sanitizeText(data.IngressError))
	}
	if data.RelayError != "" {
		fmt.Fprintf(out, "relay error: %s\n", sanitizeText(data.RelayError))
	}
	if data.ReadyError != "" {
		fmt.Fprintf(out, "readyz error: %s\n", sanitizeText(data.ReadyError))
	}

	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	printKV := func(label, value string) {
		fmt.Fprintf(tw, "%s\t%s\n", sanitizeText(label), sanitizeText(value))
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, "Services:")
	if data.Ingress != nil {
		state := "healthy"
		if data.IngressStale || data.IngressError != "" {
			state = "stale"
		}
		printKV("  ingress", fmt.Sprintf("%s · %s · listen %s · uptime %s · version %s",
			state, data.Ingress.PublicHost, data.Ingress.Listen,
			monitor.HumanDuration(data.Ingress.UptimeSeconds), data.Ingress.Version))
	} else {
		printKV("  ingress", "offline")
	}
	if data.Relay != nil {
		state := "healthy"
		if data.RelayStale || data.RelayError != "" {
			state = "stale"
		}
		printKV("  tproxy-server", fmt.Sprintf("%s · sessions %d · streams %d · version upstream", state, data.Relay.SessionsLive, data.Relay.StreamsLive))
	} else {
		printKV("  tproxy-server", "offline")
	}
	ready := "unknown"
	if data.ReadyError != "" {
		ready = "unreachable: " + data.ReadyError
	} else if data.ReadyStatus != 0 {
		if data.Ready {
			ready = "ready (HTTP 200)"
		} else {
			ready = fmt.Sprintf("not ready (HTTP %d)", data.ReadyStatus)
		}
	}
	printKV("  backends", ready)
	_ = tw.Flush()

	if data.Ingress != nil || data.Relay != nil {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Live:")
		tw = tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		if data.Ingress != nil {
			c := data.Ingress.Counters
			printKV("  ingress connections", fmt.Sprintf("%d active · %d total", c.ConnectionsActive, c.ConnectionsTotal))
			printKV("  ingress HTTP", fmt.Sprintf("%d in flight · %d total · 2xx %d · 4xx %d · 5xx %d",
				c.HTTPActive, c.HTTPRequestsTotal, c.HTTPResponses2xx, c.HTTPResponses4xx, c.HTTPResponses5xx))
			printKV("  bridge/session", fmt.Sprintf("bridge %d · sessions %d · issued %d · ws opened %d · raw %d",
				c.BridgeRequestsTotal, c.SessionRequestsTotal, c.SessionIssuedTotal, c.WSOpenedTotal, c.RawConnectionsTotal))
			printKV("  ws active", fmt.Sprintf("%d (up %s, down %s)", c.WSActive,
				monitor.HumanBytesU(c.WSBytesUpTotal), monitor.HumanBytesU(c.WSBytesDownTotal)))
			printKV("  raw active", fmt.Sprintf("%d LAN (up %s, down %s)", c.RawActive,
				monitor.HumanBytesU(c.RawBytesUpTotal), monitor.HumanBytesU(c.RawBytesDownTotal)))
		}
		if data.Relay != nil {
			printKV("  relay sessions", fmt.Sprintf("%d live · %d created · %d closed",
				data.Relay.SessionsLive, data.Relay.SessionsCreated, data.Relay.SessionsClosed))
			printKV("  relay streams", fmt.Sprintf("%d live · %d opened · %d rejected",
				data.Relay.StreamsLive, data.Relay.StreamsOpened, data.Relay.StreamsRejected))
			printKV("  relay traffic", fmt.Sprintf("up %s · down %s",
				monitor.HumanBytesU(data.Relay.BytesUp), monitor.HumanBytesU(data.Relay.BytesDown)))
			printKV("  relay errors", fmt.Sprintf("dial failures %d · limit hits %d",
				data.Relay.BackendDialFailures, data.Relay.LimitHits))
		}
		_ = tw.Flush()
	}

	if data.Ingress != nil {
		snapshot := data.Ingress
		fmt.Fprintln(out)
		fmt.Fprintf(out, "Active WebSocket sessions (%d):\n", len(snapshot.ActiveSessions))
		if len(snapshot.ActiveSessions) == 0 {
			fmt.Fprintln(out, "  (none)")
		} else {
			tw = tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "  ID\tCLIENT\tAGE\tIDLE\tUP\tDOWN\tUSER-AGENT")
			now := snapshot.GeneratedAt
			for _, s := range snapshot.ActiveSessions {
				age := now.Sub(s.OpenedAt).Seconds()
				idle := now.Sub(s.LastActivityAt).Seconds()
				if age < 0 {
					age = 0
				}
				if idle < 0 {
					idle = 0
				}
				ua := s.UserAgent
				if ua == "" {
					ua = "-"
				}
				fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					sanitizeText(s.ID), sanitizeText(s.ClientIP),
					monitor.HumanDuration(age), monitor.HumanDuration(idle),
					monitor.HumanBytesU(s.BytesUp), monitor.HumanBytesU(s.BytesDown),
					truncateWidth(ua, 70))
			}
			_ = tw.Flush()
		}

		fmt.Fprintln(out)
		fmt.Fprintf(out, "Recently closed sessions (%d):\n", len(snapshot.RecentSessions))
		if len(snapshot.RecentSessions) == 0 {
			fmt.Fprintln(out, "  (none)")
		} else {
			tw = tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "  ID\tCLIENT\tDURATION\tUP\tDOWN\tCLOSED")
			limit := len(snapshot.RecentSessions)
			if limit > 10 {
				limit = 10
			}
			for _, c := range snapshot.RecentSessions[:limit] {
				fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n",
					sanitizeText(c.ID), sanitizeText(c.ClientIP),
					monitor.HumanDuration(c.DurationSeconds),
					monitor.HumanBytesU(c.BytesUp), monitor.HumanBytesU(c.BytesDown),
					c.ClosedAt.Local().Format("15:04:05"))
			}
			_ = tw.Flush()
			if len(snapshot.RecentSessions) > limit {
				fmt.Fprintf(out, "  ... %d more\n", len(snapshot.RecentSessions)-limit)
			}
		}

		fmt.Fprintln(out)
		fmt.Fprintf(out, "Clients (%d):\n", len(snapshot.Clients))
		if len(snapshot.Clients) == 0 {
			fmt.Fprintln(out, "  (none)")
		} else {
			tw = tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "  CLIENT IP\tWS\tRAW\tHTTP\tBRIDGE\tSESS\tUP\tDOWN\tLAST\tUSER-AGENT")
			now := snapshot.GeneratedAt
			limit := len(snapshot.Clients)
			if limit > 30 {
				limit = 30
			}
			for _, c := range snapshot.Clients[:limit] {
				last := now.Sub(c.LastSeen).Seconds()
				if last < 0 {
					last = 0
				}
				ua := c.UserAgent
				if ua == "" {
					ua = "-"
				}
				fmt.Fprintf(tw, "  %s\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%s\t%s\n",
					sanitizeText(c.IP), c.ActiveWS, c.ActiveRaw, c.HTTPRequests, c.BridgeRequests, c.SessionsIssued,
					monitor.HumanBytesU(c.BytesUp), monitor.HumanBytesU(c.BytesDown),
					monitor.HumanDuration(last), truncateWidth(ua, 60))
			}
			_ = tw.Flush()
			if len(snapshot.Clients) > limit {
				fmt.Fprintf(out, "  ... %d more\n", len(snapshot.Clients)-limit)
			}
		}

		fmt.Fprintln(out)
		fmt.Fprintf(out, "Events (%d, newest first):\n", len(snapshot.Events))
		if len(snapshot.Events) == 0 {
			fmt.Fprintln(out, "  (none)")
		} else {
			limit := len(snapshot.Events)
			if limit > 20 {
				limit = 20
			}
			for _, ev := range snapshot.Events[:limit] {
				line := fmt.Sprintf("  %s  %-5s  %-18s", ev.Time.Local().Format("15:04:05"), sanitizeText(ev.Level), sanitizeText(ev.Kind))
				if ev.ClientIP != "" {
					line += "  client=" + sanitizeText(ev.ClientIP)
				}
				if ev.SessionID != "" {
					line += "  session=" + sanitizeText(ev.SessionID)
				}
				if ev.Detail != "" {
					line += "  " + sanitizeText(ev.Detail)
				}
				fmt.Fprintln(out, line)
			}
			if len(snapshot.Events) > limit {
				fmt.Fprintf(out, "  ... %d more\n", len(snapshot.Events)-limit)
			}
		}
	}

	sys := data.System
	fmt.Fprintln(out)
	fmt.Fprintln(out, "System:")
	tw = tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	printKV("  host", sys.Hostname)
	printKV("  os", sys.OS)
	printKV("  kernel", sys.Kernel)
	printKV("  uptime", monitor.HumanDuration(sys.UptimeSeconds))
	printKV("  load", fmt.Sprintf("%.2f %.2f %.2f", sys.Load1, sys.Load5, sys.Load15))
	if sys.MemTotal > 0 {
		used := uint64(0)
		if sys.MemTotal > sys.MemAvailable {
			used = sys.MemTotal - sys.MemAvailable
		}
		printKV("  memory", fmt.Sprintf("%s / %s used", monitor.HumanBytesU(used), monitor.HumanBytesU(sys.MemTotal)))
	}
	_ = tw.Flush()
	if data.Limits != nil {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Relay limits:")
		tw = tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		printKV("  max sessions", fmt.Sprintf("%d global · %d per IP", data.Limits.MaxSessionsGlobal, data.Limits.MaxSessionsPerIP))
		printKV("  max streams", fmt.Sprintf("%d global · %d per session", data.Limits.MaxStreamsGlobal, data.Limits.MaxStreamsPerSession))
		printKV("  max pending", fmt.Sprintf("%s / %d items", monitor.HumanBytesU(uint64(maxInt64(0, data.Limits.MaxPendingGlobal))), data.Limits.MaxPendingItemsGlobal))
		printKV("  backend dials", fmt.Sprintf("%d in flight", data.Limits.MaxBackendDialsInFlight))
		_ = tw.Flush()
	}
	return nil
}
