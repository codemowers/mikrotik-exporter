package exporter

import (
	"strconv"
	"strings"

	"github.com/codemowers/mikrotik-exporter/internal/routeros"
	"github.com/prometheus/client_golang/prometheus"
)

func (c *collector) hardware() {
	for _, r := range c.query(true, "/system/routerboard/print") {
		c.info("system_hardware_info", pick(r, "board-name", "model", "revision", "serial-number", "firmware-type", "factory-firmware"))
		break
	}
}
func (c *collector) software() {
	for _, r := range c.query(false, "/system/resource/print") {
		c.counter("system_written_sectors_total", r["write-sect-total"], nil)
		c.gauge("system_free_memory_bytes", r["free-memory"], nil)
		c.counter("system_bad_blocks_total", r["bad-blocks"], nil)
		c.info("system_version_info", pick(r, "version", "cpu", "cpu-count", "board-name", "architecture-name", "platform"))
		break
	}
}
func (c *collector) bonding() {
	for _, r := range c.query(false, "/interface/bonding/print") {
		if len(r) == 0 {
			continue
		}
		ls := labels{"name": r["name"]}
		c.info("bonding_info", pick(r, "name", "mode", "transmit-hash-policy", "link-monitoring", "comment"))
		c.boolean("bonding_arp_enabled", r["arp"] == "enabled", ls)
		for _, m := range c.query(false, "/interface/bonding/monitor", "=.id="+r[".id"], "=once=") {
			ml := labels{"parent_interface": r["name"], "mode": m["mode"]}
			for _, k := range []string{"lacp-system-id", "lacp-partner-system-id"} {
				if v, ok := m[k]; ok {
					ml[k] = strings.ToLower(v)
				}
			}
			for _, state := range []string{"active", "inactive"} {
				for _, port := range strings.Split(m[state+"-ports"], ",") {
					if port != "" {
						c.boolean("bonding_port_active", state == "active", with(ml, "interface", port))
					}
				}
			}
		}
	}
}
func (c *collector) bridge() {
	for _, r := range c.query(false, "/interface/bridge/print") {
		if len(r) == 0 {
			continue
		}
		ls := labels{"name": r["name"]}
		c.info("bridge_info", pick(r, "name", "protocol-mode", "multicast-router", "frame-types", "port-cost-mode", "comment"))
		if raw := r["priority"]; raw != "" {
			v, err := strconv.ParseUint(strings.TrimPrefix(raw, "0x"), 16, 64)
			if err != nil {
				c.err = err
			} else {
				c.emit("bridge_priority", prometheus.GaugeValue, float64(v), ls)
			}
		}
		c.boolean("bridge_arp_enabled", r["arp"] == "enabled", ls)
		for _, key := range []string{"vlan-filtering", "igmp-snooping", "dhcp-snooping", "ingress-filtering"} {
			if v, ok := r[key]; ok {
				c.boolean("bridge_"+strings.ReplaceAll(key, "-", "_")+"_enabled", truth(v), ls)
			}
		}
	}
}
func (c *collector) bridgePort() {
	for _, r := range c.query(false, "/interface/bridge/port/print") {
		if len(r) == 0 {
			continue
		}
		state := "unknown"
		for _, s := range []string{"forwarding", "learning", "inactive", "disabled"} {
			if truth(r[s]) {
				state = s
				break
			}
		}
		ls := pick(r, "interface", "bridge", "multicast-router", "role", "comment")
		ls["state"] = state
		if ls["role"] == "" {
			ls["role"] = "inactive"
		}
		c.info("bridge_port_info", ls)
	}
}
func (c *collector) health() {
	for _, r := range c.query(false, "/system/health/print") {
		if name := r["name"]; name != "" {
			r = routeros.Record{name: r["value"]}
		}
		for key, value := range r {
			metric, component := "", ""
			switch {
			case strings.HasPrefix(key, "board-temperature"):
				metric = "temperature_celsius"
				component = "board" + strings.TrimPrefix(key, "board-temperature")
			case key == "fan-state":
				c.info("system_health_fan_state_info", labels{"state": value})
				continue
			case strings.HasSuffix(key, "temperature"):
				metric = "temperature_celsius"
				component = strings.TrimSuffix(strings.TrimSuffix(key, "temperature"), "-")
			case strings.HasPrefix(key, "fan") && strings.HasSuffix(key, "-speed"):
				metric = "fan_speed_rpm"
				component = strings.TrimSuffix(key, "-speed")
			case strings.HasPrefix(key, "psu") && strings.HasSuffix(key, "-state"):
				c.info("system_health_power_supply_state", labels{"state": value, "component": strings.TrimSuffix(key, "-state")})
				continue
			case strings.HasSuffix(key, "-voltage") || key == "voltage":
				metric = "power_supply_voltage"
				component = strings.TrimSuffix(strings.TrimSuffix(key, "voltage"), "-")
			case strings.HasPrefix(key, "psu") && strings.HasSuffix(key, "-current"):
				metric = "power_supply_current"
				component = strings.TrimSuffix(key, "-current")
			default:
				continue
			}
			if component == "" {
				component = "system"
			}
			c.gauge("system_health_"+metric, value, labels{"component": component})
		}
	}
}
