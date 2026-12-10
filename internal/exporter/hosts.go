package exporter

import (
	"github.com/codemowers/mikrotik-exporter/internal/vendorinfo"
	"strings"
)

func (c *collector) bridgeHost() {
	for _, r := range c.query(false, "/interface/bridge/host/print") {
		c.info("bridge_host_info", labels{"mac": strings.ToLower(r["mac-address"]), "interface": r["interface"], "vid": r["vid"], "vendor": vendorinfo.Lookup(r["mac-address"])})
	}
}
func (c *collector) arp() {
	for _, r := range c.query(false, "/ip/arp/print") {
		if !truth(r["complete"]) {
			continue
		}
		c.info("neighbor_host_info", labels{"address": r["address"], "version": "4", "mac": strings.ToLower(r["mac-address"]), "interface": r["interface"]})
	}
}
func (c *collector) neighbor() {
	for _, r := range c.query(true, "/ipv6/neighbor/print") {
		address := strings.ToLower(r["address"])
		if r["status"] == "failed" || r["status"] == "" || strings.HasPrefix(address, "ff02:") || strings.HasPrefix(address, "fe80:") {
			continue
		}
		address, _, _ = strings.Cut(r["address"], "/")
		c.info("neighbor_host_info", labels{"address": address, "version": "6", "mac": strings.ToLower(r["mac-address"]), "interface": r["interface"]})
	}
}
