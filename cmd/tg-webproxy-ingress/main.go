package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"keenetic-tg-webproxy/internal/ingress"
)

var version = "dev"

func main() {
	defaults := ingress.DefaultConfig()
	listen := flag.String("listen", defaults.Listen, "address to listen on for HTTP/WebSocket and raw MTProto")
	httpBackend := flag.String("http-backend", defaults.HTTPBackend, "tproxy-server HTTP backend address")
	rawBackend := flag.String("raw-backend", defaults.RawBackend, "raw MTProto backend address (tg-ws-proxy-rs)")
	publicHost := flag.String("public-host", "", "public hostname rewritten into the Host header (required)")
	adminListen := flag.String("admin-listen", defaults.AdminListen, "loopback address for /healthz and /readyz (empty disables)")
	maxConns := flag.Int("max-conns", defaults.MaxConns, "maximum concurrent client connections")
	peekTimeout := flag.Duration("peek-timeout", defaults.PeekTimeout, "timeout for reading the first bytes of a connection")
	dialTimeout := flag.Duration("dial-timeout", defaults.DialTimeout, "timeout for dialing backends")
	shutdownTimeout := flag.Duration("shutdown-timeout", defaults.ShutdownTimeout, "graceful shutdown timeout")
	readHeaderTimeout := flag.Duration("read-header-timeout", defaults.ReadHeaderTimeout, "HTTP read header timeout")
	idleTimeout := flag.Duration("idle-timeout", defaults.IdleTimeout, "HTTP idle timeout")
	responseHeaderTimeout := flag.Duration("response-header-timeout", defaults.ResponseHeaderTimeout, "timeout waiting for HTTP backend response headers")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	cfg := ingress.Config{
		Listen:                *listen,
		HTTPBackend:           *httpBackend,
		RawBackend:            *rawBackend,
		PublicHost:            *publicHost,
		AdminListen:           *adminListen,
		Version:               version,
		MaxConns:              *maxConns,
		PeekTimeout:           *peekTimeout,
		DialTimeout:           *dialTimeout,
		ShutdownTimeout:       *shutdownTimeout,
		ReadHeaderTimeout:     *readHeaderTimeout,
		IdleTimeout:           *idleTimeout,
		ResponseHeaderTimeout: *responseHeaderTimeout,
	}
	logger := log.New(os.Stderr, "tg-webproxy-ingress ", log.LstdFlags|log.LUTC)
	server, err := ingress.New(cfg, logger)
	if err != nil {
		logger.Printf("event=config_error error=%q", err.Error())
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := server.Run(ctx); err != nil {
		logger.Printf("event=fatal error=%q", err.Error())
		os.Exit(1)
	}
}
