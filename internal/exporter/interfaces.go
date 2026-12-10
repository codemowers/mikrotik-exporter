package exporter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/codemowers/mikrotik-exporter/internal/routeros"
	"github.com/prometheus/client_golang/prometheus"
)

var receiveReasons = strings.Fields("align-error carrier-error code-error error-events fcs-error fragment ip-header-checksum-error jabber length-error overflow runt tcp-checksum-error too-long too-short udp-checksum-error unknown-op")
var transmitReasons = strings.Fields("align-error collisions deferred drop excessive-collision excessive-deferred fcs-error fragment carrier-sense-error late-collision late-collsion multiple-collision overflow runt too-short single-collision too-long underrun")

func (c *collector) ethernet() {
	sent := map[string]bool{}
	for _, r := range c.query(false, "/interface/ethernet/print", "=stats=") {
		ls := labels{"interface": r["name"]}
		for _, kind := range []string{"control", "pause", "broadcast", "multicast", "unicast"} {
			c.counter("interface_received_packets_by_type_total", r["rx-"+kind], with(ls, "type", kind))
			c.counter("interface_transmitted_packets_by_type_total", r["tx-"+kind], with(ls, "type", kind))
		}
		for _, direction := range []struct {
			prefix, metric string
			reasons        []string
		}{{"rx", "receive", receiveReasons}, {"tx", "transmit", transmitReasons}} {
			for _, reason := range direction.reasons {
				key := direction.prefix + "-" + reason
				if value, ok := r[key]; ok {
					c.counter("interface_"+direction.metric+"_errors_by_reason_total", value, with(ls, "reason", reason))
					sent[r["name"]+"/"+key] = true
				}
			}
		}
		hasBuckets := false
		cumulative := make([]float64, 6)
		total := 0.0
		for i, suffix := range []string{"64", "65-127", "128-255", "256-511", "512-1023", "1024-max"} {
			for _, direction := range []string{"tx-rx", "tx", "rx"} {
				if raw, ok := r[direction+"-"+suffix]; ok {
					hasBuckets = true
					n, err := strconv.ParseFloat(raw, 64)
					if err != nil {
						c.err = err
					} else {
						total += n
					}
				}
			}
			cumulative[i] = total
		}
		if !hasBuckets {
			continue
		}
		for i, total := range cumulative {
			le := []string{"64", "127", "255", "511", "1023", "+Inf"}[i]
			c.emit("interface_packet_size_bytes_bucket", prometheus.CounterValue, total, with(ls, "le", le))
		}
	}
	for _, r := range c.query(false, "/interface/print", "=stats=") {
		ls := labels{"interface": r["name"]}
		kind := r["type"]
		if kind == "" {
			kind = "null"
		}
		c.info("interface_info", with(with(ls, "comment", r["comment"]), "type", kind))
		c.boolean("interface_running", truth(r["running"]), ls)
		// Traffic counters retain the active-interface filter.
		if !truth(r["running"]) || truth(r["disabled"]) {
			continue
		}
		for _, m := range []struct{ key, name string }{
			{"rx-byte", "received_bytes_total"}, {"tx-byte", "transmitted_bytes_total"},
			{"rx-packet", "received_packets_total"}, {"tx-packet", "transmitted_packets_total"},
			{"rx-error", "receive_errors_total"}, {"tx-error", "transmit_errors_total"},
		} {
			c.counter("interface_"+m.name, r[m.key], ls)
		}
		for _, direction := range []struct{ prefix, metric string }{{"rx", "receive"}, {"tx", "transmit"}} {
			for _, reason := range []string{"drop", "queue-drop"} {
				key := direction.prefix + "-" + reason
				if !sent[r["name"]+"/"+key] {
					c.counter("interface_"+direction.metric+"_errors_by_reason_total", r[key], with(ls, "reason", reason))
				}
			}
		}
		c.gauge("interface_actual_mtu_bytes", r["actual-mtu"], ls)
	}
}

// Monitor the IDs returned by print, rather than assuming contiguous indices.
func numbers(rows []routeros.Record) string {
	ids := make([]string, 0, len(rows))
	for i, r := range rows {
		id := r[".id"]
		if id == "" {
			id = strconv.Itoa(i)
		}
		ids = append(ids, id)
	}
	return "=numbers=" + strings.Join(ids, ",")
}
func linkRate(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	for _, unit := range []struct {
		suffix string
		scale  float64
	}{{"Tbps", 1e12}, {"Gbps", 1e9}, {"Mbps", 1e6}, {"kbps", 1e3}, {"Kbps", 1e3}, {"bps", 1}} {
		if strings.HasSuffix(raw, unit.suffix) {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, unit.suffix)), 64)
			return n * unit.scale, err
		}
	}
	return 0, fmt.Errorf("invalid link rate %q", raw)
}
func (c *collector) ethernetStatus() {
	ports := c.query(false, "/interface/ethernet/print")
	if len(ports) == 0 {
		return
	}
	for _, r := range c.query(false, "/interface/ethernet/monitor", "=once=", numbers(ports)) {
		ls := labels{"interface": r["name"]}
		if raw := r["rate"]; raw != "" {
			n, err := linkRate(raw)
			if err != nil {
				c.err = err
			} else {
				c.emit("interface_link_rate_bps", prometheus.GaugeValue, n, ls)
			}
		}
		for _, key := range []string{"sfp-vendor-name", "sfp-vendor-part-number"} {
			if v, ok := r[key]; ok {
				ls[key] = v
			}
		}
		c.gauge("interface_sfp_temperature_celsius", r["sfp-temperature"], ls)
		c.gauge("interface_sfp_transmitted_power_dbm", r["sfp-tx-power"], ls)
		c.gauge("interface_sfp_received_power_dbm", r["sfp-rx-power"], ls)
		ls["status"] = r["status"]
		if v, ok := r["sfp-module-present"]; ok {
			ls["sfp_module_present"] = "0"
			if truth(v) {
				ls["sfp_module_present"] = "1"
			}
		}
		c.info("interface_status", ls)
	}
}
func (c *collector) poe() {
	ports := c.query(true, "/interface/ethernet/poe/print")
	if len(ports) == 0 {
		return
	}
	for _, r := range c.query(false, "/interface/ethernet/poe/monitor", "=once=", numbers(ports)) {
		ls := labels{"interface": r["name"]}
		c.gauge("poe_out_voltage", r["poe-out-voltage"], ls)
		if raw := r["poe-out-current"]; raw != "" {
			n, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				c.err = err
			} else {
				c.emit("poe_out_current", prometheus.GaugeValue, n/1000, ls)
			}
		}
		c.info("poe_out_status", with(ls, "status", r["poe-out-status"]))
	}
}
