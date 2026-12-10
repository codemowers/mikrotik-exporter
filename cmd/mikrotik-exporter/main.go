package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/codemowers/mikrotik-exporter/internal/exporter"
)

var revision = "development"

func main() {
	listen := flag.String("listen", ":8728", "HTTP listen address")
	timeout := flag.Duration("scrape-timeout", 30*time.Second, "maximum duration of a RouterOS probe")
	flag.Parse()
	prefix, ok := os.LookupEnv("PROMETHEUS_PREFIX")
	if !ok {
		prefix = "mikrotik_"
	}
	handler, err := exporter.Handler(prefix, *timeout)
	if err != nil {
		slog.Error("configuration", "error", err)
		os.Exit(1)
	}
	server := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, WriteTimeout: *timeout + 5*time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		slog.Error("HTTP listen", "error", err)
		os.Exit(1)
	}
	slog.Info("starting mikrotik-exporter", "address", *listen, "revision", revision)
	if err := serve(ctx, server, listener); err != nil {
		slog.Error("HTTP server", "error", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	}()
	err := server.Serve(listener)
	cancel()
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
