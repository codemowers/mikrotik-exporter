package exporter

import (
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/codemowers/mikrotik-exporter/internal/routeros"
	"github.com/prometheus/client_golang/prometheus"
)

type queryer interface {
	Query(...string) ([]routeros.Record, error)
}
type labels = map[string]string

type collector struct {
	client           queryer
	prefix, identity string
	full             bool
	out              chan<- prometheus.Metric
	err              error
	fatal            error
	descriptors      map[string]*prometheus.Desc
}

// Describe emits no descriptors: RouterOS exposes different fields on different
// hardware. Each probe registers this unchecked collector in its own registry.
func (c *collector) Describe(chan<- *prometheus.Desc) {}
func (c *collector) Collect(out chan<- prometheus.Metric) {
	c.out = out
	c.fatal = nil
	c.descriptors = make(map[string]*prometheus.Desc)
	modules := []struct {
		name    string
		collect func()
	}{
		{"hardware", c.hardware}, {"software", c.software},
		{"interface_bonding", c.bonding}, {"interface_bridge", c.bridge},
		{"interface_bridge_port", c.bridgePort}, {"hardware_health", c.health},
		{"interface_ethernet", c.ethernet}, {"interface_ethernet_status", c.ethernetStatus},
		{"interface_poe", c.poe},
	}
	if c.full {
		modules = append(modules, struct {
			name    string
			collect func()
		}{"bridge_host", c.bridgeHost}, struct {
			name    string
			collect func()
		}{"ip_arp", c.arp}, struct {
			name    string
			collect func()
		}{"ipv6_neighbor", c.neighbor})
	}
	for _, module := range modules {
		c.err = nil
		module.collect()
		if c.fatal != nil {
			out <- prometheus.NewInvalidMetric(prometheus.NewDesc(c.prefix+"scrape_success", "Scrape failed.", nil, nil), c.fatal)
			return
		}
		success := 1.0
		if c.err != nil {
			success = 0
			slog.Warn("RouterOS collector failed", "identity", c.identity, "module", module.name, "error", c.err)
		}
		c.emit("scrape_success", prometheus.GaugeValue, success, labels{"module": module.name})
	}
}
func (c *collector) query(optional bool, words ...string) []routeros.Record {
	if c.err != nil {
		return nil
	}
	rows, err := c.client.Query(words...)
	if optional && routeros.Unsupported(err) {
		return nil
	}
	if err != nil {
		c.err = fmt.Errorf("%s: %w", words[0], err)
		if !routeros.DeviceError(err) {
			c.fatal = c.err
		}
		return nil
	}
	return rows
}
func (c *collector) emit(name string, kind prometheus.ValueType, value float64, ls labels) {
	keys := make([]string, 0, len(ls))
	for k := range ls {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	names := make([]string, 0, len(keys))
	values := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, strings.ReplaceAll(k, "-", "_"))
		values = append(values, ls[k])
	}
	key := name + "|" + strings.Join(names, ",")
	desc := c.descriptors[key]
	if desc == nil {
		desc = prometheus.NewDesc(c.prefix+name, "RouterOS "+strings.ReplaceAll(name, "_", " ")+".", names, prometheus.Labels{"identity": c.identity})
		c.descriptors[key] = desc
	}
	metric, err := prometheus.NewConstMetric(desc, kind, value, values...)
	if err != nil {
		c.err = err
		return
	}
	c.out <- metric
}
func (c *collector) number(name string, kind prometheus.ValueType, raw string, ls labels) {
	if raw == "" {
		return
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		c.err = fmt.Errorf("%s: invalid numeric value %q", name, raw)
		return
	}
	c.emit(name, kind, value, ls)
}
func (c *collector) gauge(name, raw string, ls labels) {
	c.number(name, prometheus.GaugeValue, raw, ls)
}
func (c *collector) counter(name, raw string, ls labels) {
	c.number(name, prometheus.CounterValue, raw, ls)
}
func (c *collector) info(name string, ls labels) { c.emit(name, prometheus.GaugeValue, 1, ls) }
func truth(s string) bool                        { return s == "true" || s == "yes" || s == "1" }
func (c *collector) boolean(name string, value bool, ls labels) {
	n := 0.0
	if value {
		n = 1
	}
	c.emit(name, prometheus.GaugeValue, n, ls)
}
func pick(row routeros.Record, keys ...string) labels {
	ls := labels{}
	for _, k := range keys {
		ls[k] = row[k]
	}
	return ls
}
func with(ls labels, key, value string) labels {
	out := labels{}
	for k, v := range ls {
		out[k] = v
	}
	out[key] = value
	return out
}
