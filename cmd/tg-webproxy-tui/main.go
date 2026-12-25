package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"keenetic-tg-webproxy/internal/tui"
)

var version = "dev"

func main() {
	ingressBase := flag.String("ingress", "http://127.0.0.1:8084", "base URL of the ingress admin listener (/stats, /readyz)")
	tproxyBase := flag.String("tproxy", "http://127.0.0.1:8083", "base URL of the tproxy-server admin listener (/metrics)")
	configPath := flag.String("config", "/etc/keenetic-tg-webproxy/config.json", "path to tproxy-server config.json for limit display (empty disables)")
	refresh := flag.Duration("refresh", time.Second, "data refresh interval")
	once := flag.Bool("once", false, "print one snapshot and exit (no TTY required)")
	jsonOut := flag.Bool("json", false, "with --once, print the snapshot as JSON")
	noColor := flag.Bool("no-color", false, "disable ANSI colors")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), `keenetic-tg-webproxy-tui %s — terminal dashboard for keenetic-tg-webproxy

Usage:
  tg-webproxy-tui [options]

Tabs:
  1 Overview    services, live counters, traffic totals, 2m trend
  2 Sessions    active and recently closed WebSocket sessions
  3 Clients     remote address / User-Agent activity grouped together
  4 Traffic     rolling throughput, session history and cumulative counters
  5 Events      sanitized ingress events (no paths, queries, or tokens)
  6 System      host stats, service details, relay limits

Keys:
  1-6 or Tab / ← →   switch tab
  ↑ / ↓, j / k       select a row or scroll tab
  PgUp / PgDn        move by ten rows
  p                  pause / resume automatic updates
  r                  refresh immediately
  q or Ctrl-C        quit

Options:
`, version)
		flag.PrintDefaults()
		fmt.Fprint(flag.CommandLine.Output(), `
Examples:
  tg-webproxy-tui                     # interactive dashboard (loopback defaults)
  tg-webproxy-tui --once              # plain-text snapshot for scripts/logs
  tg-webproxy-tui --once --json       # machine-readable snapshot
`)
	}
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "error: unexpected argument: %s\n", flag.Arg(0))
		flag.Usage()
		os.Exit(2)
	}
	if *refresh < 100*time.Millisecond {
		fmt.Fprintln(os.Stderr, "error: --refresh must be at least 100ms")
		os.Exit(2)
	}

	opts := tui.Options{
		IngressBase: *ingressBase,
		TProxyBase:  *tproxyBase,
		ConfigPath:  *configPath,
		Refresh:     *refresh,
		Once:        *once,
		JSON:        *jsonOut,
		NoColor:     *noColor,
		Version:     version,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := tui.Run(ctx, opts); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
