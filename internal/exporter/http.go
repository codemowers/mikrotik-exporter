package exporter

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/codemowers/mikrotik-exporter/internal/routeros"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Handler translates one Prometheus probe into one RouterOS session.
func Handler(prefix string, timeout time.Duration) (http.Handler, error) {
	if !regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`).MatchString(prefix + "scrape_success") {
		return nil, fmt.Errorf("invalid PROMETHEUS_PREFIX %q", prefix)
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("scrape timeout must be positive")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/probe" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		username, password, ok := r.BasicAuth()
		if !ok {
			http.Error(w, "Basic authorization required", http.StatusBadRequest)
			return
		}
		address, err := targetAddress(r.URL.Query().Get("target"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		limit := timeout
		if seconds, err := strconv.ParseFloat(r.Header.Get("X-Prometheus-Scrape-Timeout-Seconds"), 64); err == nil && seconds > 0 && !math.IsInf(seconds, 0) && seconds < limit.Seconds() {
			limit = time.Duration(seconds * float64(time.Second))
		}
		ctx, cancel := context.WithTimeout(r.Context(), limit)
		defer cancel()
		client, err := routeros.Dial(ctx, address)
		if err != nil {
			http.Error(w, "RouterOS connection failed", http.StatusServiceUnavailable)
			return
		}
		defer client.Close()
		if err = client.Login(username, password); err != nil {
			status := http.StatusServiceUnavailable
			if routeros.DeviceError(err) {
				status = http.StatusForbidden
			}
			http.Error(w, "RouterOS login failed", status)
			return
		}
		rows, err := client.Query("/system/identity/print")
		if err != nil || len(rows) == 0 {
			http.Error(w, "RouterOS identity query failed", http.StatusServiceUnavailable)
			return
		}
		reg := prometheus.NewRegistry()
		if err = reg.Register(&collector{client: client, prefix: prefix, identity: rows[len(rows)-1]["name"], full: r.URL.Query().Get("module") == "full"}); err != nil {
			slog.Error("register collector", "error", err)
			http.Error(w, "collector registration failed", http.StatusInternalServerError)
			return
		}
		promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, r.WithContext(ctx))
	}), nil
}
func targetAddress(target string) (string, error) {
	invalid := fmt.Errorf("invalid or no target specified")
	if target == "" || strings.ContainsAny(target, " /\t\r\n?#@") {
		return "", invalid
	}
	if ip := net.ParseIP(target); ip != nil {
		return net.JoinHostPort(target, "8728"), nil
	}
	if strings.HasPrefix(target, "[") && strings.HasSuffix(target, "]") {
		host := strings.TrimSuffix(strings.TrimPrefix(target, "["), "]")
		if net.ParseIP(host) == nil {
			return "", invalid
		}
		return net.JoinHostPort(host, "8728"), nil
	}
	if !strings.Contains(target, ":") {
		return net.JoinHostPort(target, "8728"), nil
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" {
		return "", invalid
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", invalid
	}
	return net.JoinHostPort(host, port), nil
}
