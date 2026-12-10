package exporter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/codemowers/mikrotik-exporter/internal/routeros"
	api "github.com/go-routeros/routeros/v3"
	"github.com/go-routeros/routeros/v3/proto"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

type fixture struct {
	rows     map[string][]routeros.Record
	errors   map[string]error
	commands []string
}

func (f *fixture) Query(words ...string) ([]routeros.Record, error) {
	key := strings.Join(words, " ")
	f.commands = append(f.commands, key)
	return f.rows[key], f.errors[key]
}
func sampleFixture() *fixture {
	return &fixture{rows: map[string][]routeros.Record{
		"/system/routerboard/print":                          {{"board-name": "CRS", "serial-number": "123"}},
		"/system/resource/print":                             {{"write-sect-total": "125", "free-memory": "4096", "bad-blocks": "0", "version": "7.20", "cpu": "ARM64", "cpu-count": "2", "board-name": "CRS", "architecture-name": "arm64", "platform": "MikroTik"}},
		"/interface/bonding/print":                           {{".id": "*A", "name": "bond1", "arp": "enabled", "mode": "802.3ad"}},
		"/interface/bonding/monitor =.id=*A =once=":          {{"mode": "802.3ad", "active-ports": "ether1,ether2", "inactive-ports": "ether3", "lacp-system-id": "AA:BB:CC:DD:EE:FF"}},
		"/interface/bridge/print":                            {{"name": "bridge", "priority": "0x8000", "arp": "enabled", "vlan-filtering": "true", "igmp-snooping": "false", "dhcp-snooping": "yes", "ingress-filtering": "true"}},
		"/interface/bridge/port/print":                       {{"interface": "ether1", "bridge": "bridge", "forwarding": "false", "learning": "true", "comment": "line\n\"quoted\"\\"}},
		"/system/health/print":                               {{"name": "board-temperature1", "value": "42"}, {"name": "psu1-voltage", "value": "24.5"}, {"name": "fan1-speed", "value": "1200"}},
		"/interface/ethernet/print =stats=":                  {{"name": "ether1", "rx-unicast": "10", "tx-unicast": "20", "rx-fcs-error": "2", "tx-fcs-error": "7", "tx-drop": "3", "rx-64": "4", "tx-64": "5", "tx-rx-65-127": "6", "rx-1024-max": "10"}},
		"/interface/print =stats=":                           {{"name": "ether1", "running": "true", "disabled": "false", "rx-byte": "100", "tx-byte": "200", "rx-packet": "10", "tx-packet": "20", "rx-error": "2", "tx-error": "7", "rx-drop": "4", "tx-drop": "3", "rx-queue-drop": "5", "tx-queue-drop": "6", "actual-mtu": "1500", "comment": "uplink"}, {"name": "ether2", "running": "false", "disabled": "false"}},
		"/interface/ethernet/print":                          {{".id": "*2", "name": "ether1"}},
		"/interface/ethernet/monitor =once= =numbers=*2":     {{"name": "ether1", "rate": "2.5Gbps", "sfp-vendor-name": "Vendor", "sfp-vendor-part-number": "ABC", "sfp-temperature": "39.5", "sfp-tx-power": "-3.1", "sfp-rx-power": "-4.2", "sfp-module-present": "true", "status": "link-ok"}},
		"/interface/ethernet/poe/print":                      {{".id": "*7", "name": "ether1"}},
		"/interface/ethernet/poe/monitor =once= =numbers=*7": {{"name": "ether1", "poe-out-voltage": "48", "poe-out-current": "125", "poe-out-status": "powered-on"}},
		"/interface/bridge/host/print":                       {{"mac-address": "52:54:00:AA:BB:CC", "interface": "ether1", "vid": "20"}},
		"/ip/arp/print":                                      {{"address": "192.0.2.1", "mac-address": "52:54:00:AA:BB:CC", "interface": "bridge", "complete": "true"}, {"address": "192.0.2.2", "complete": "false"}},
		"/ipv6/neighbor/print":                               {{"address": "2001:db8::1/64", "mac-address": "52:54:00:AA:BB:CC", "interface": "bridge", "status": "reachable"}, {"address": "fe80::1", "status": "reachable"}, {"address": "ff02::1", "status": "reachable"}, {"address": "2001:db8::2", "status": "failed"}},
	}}
}
func gather(t *testing.T, f *fixture, full bool) map[string]*dto.MetricFamily {
	t.Helper()
	reg := prometheus.NewRegistry()
	reg.MustRegister(&collector{client: f, prefix: "mikrotik_", identity: "router", full: full})
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*dto.MetricFamily{}
	for _, family := range families {
		out[family.GetName()] = family
	}
	return out
}
func metricValue(t *testing.T, families map[string]*dto.MetricFamily, name string, match labels) float64 {
	t.Helper()
	family := families["mikrotik_"+name]
	if family != nil {
		for _, m := range family.Metric {
			got := labels{}
			for _, l := range m.Label {
				got[l.GetName()] = l.GetValue()
			}
			ok := true
			for k, v := range match {
				if got[k] != v {
					ok = false
				}
			}
			if ok {
				if got["identity"] != "router" {
					t.Fatal("identity missing")
				}
				if m.Counter != nil {
					return m.Counter.GetValue()
				}
				return m.Gauge.GetValue()
			}
		}
	}
	t.Fatalf("missing %s %v", name, match)
	return 0
}
func TestCollectors(t *testing.T) {
	families := gather(t, sampleFixture(), true)
	for _, tc := range []struct {
		name string
		ls   labels
		want float64
	}{
		{"system_written_sectors_total", nil, 125}, {"system_free_memory_bytes", nil, 4096},
		{"bonding_port_active", labels{"interface": "ether1"}, 1}, {"bonding_port_active", labels{"interface": "ether3"}, 0},
		{"bridge_priority", nil, 32768}, {"bridge_vlan_filtering_enabled", nil, 1}, {"bridge_igmp_snooping_enabled", nil, 0},
		{"bridge_port_info", labels{"state": "learning", "comment": "line\n\"quoted\"\\"}, 1},
		{"system_health_temperature_celsius", labels{"component": "board1"}, 42},
		{"interface_receive_errors_by_reason_total", labels{"reason": "fcs-error"}, 2},
		{"interface_transmit_errors_by_reason_total", labels{"reason": "fcs-error"}, 7},
		{"interface_transmit_errors_by_reason_total", labels{"reason": "drop"}, 3},
		{"interface_packet_size_bytes_bucket", labels{"le": "64"}, 9},
		{"interface_packet_size_bytes_bucket", labels{"le": "127"}, 15},
		{"interface_packet_size_bytes_bucket", labels{"le": "+Inf"}, 25},
		{"interface_received_bytes_total", nil, 100}, {"interface_transmitted_bytes_total", nil, 200},
		{"interface_link_rate_bps", nil, 2.5e9}, {"interface_sfp_received_power_dbm", nil, -4.2},
		{"interface_status", labels{"sfp_module_present": "1", "status": "link-ok"}, 1},
		{"poe_out_current", nil, 0.125}, {"bridge_host_info", labels{"vendor": "QEMU/KVM virtual machine"}, 1},
		{"neighbor_host_info", labels{"version": "6", "address": "2001:db8::1"}, 1},
	} {
		t.Run(tc.name+fmt.Sprint(tc.ls), func(t *testing.T) {
			if got := metricValue(t, families, tc.name, tc.ls); got != tc.want {
				t.Fatalf("got %g want %g", got, tc.want)
			}
		})
	}
	if len(families["mikrotik_scrape_success"].Metric) != 12 {
		t.Fatal("expected twelve modules")
	}
	for _, m := range families["mikrotik_scrape_success"].Metric {
		if m.Gauge.GetValue() != 1 {
			t.Fatalf("failed module %v", m)
		}
	}
	if len(families["mikrotik_neighbor_host_info"].Metric) != 2 {
		t.Fatal("neighbor filtering failed")
	}
	if len(families["mikrotik_interface_received_bytes_total"].Metric) != 1 {
		t.Fatal("inactive interface exported")
	}
}
func TestDefaultModulesAndFailureIsolation(t *testing.T) {
	f := sampleFixture()
	f.errors = map[string]error{"/interface/bonding/print": &api.DeviceError{Sentence: &proto.Sentence{Map: map[string]string{"message": "not permitted"}}}}
	families := gather(t, f, false)
	if families["mikrotik_bridge_host_info"] != nil || families["mikrotik_neighbor_host_info"] != nil {
		t.Fatal("default scrape included hosts")
	}
	if got := metricValue(t, families, "scrape_success", labels{"module": "interface_bonding"}); got != 0 {
		t.Fatal("failure not reported")
	}
	if got := metricValue(t, families, "scrape_success", labels{"module": "interface_bridge"}); got != 1 {
		t.Fatal("failure affected later module")
	}
	if len(families["mikrotik_scrape_success"].Metric) != 9 {
		t.Fatal("expected nine default modules")
	}
}
func TestOptionalCommandsAndROS6Health(t *testing.T) {
	f := sampleFixture()
	f.errors = map[string]error{}
	for _, path := range []string{"/system/routerboard/print", "/interface/ethernet/poe/print", "/ipv6/neighbor/print"} {
		f.errors[path] = &api.DeviceError{Sentence: &proto.Sentence{Map: map[string]string{"message": "no such command prefix"}}}
	}
	f.rows["/system/health/print"] = []routeros.Record{{"temperature": "35", "cpu-temperature": "45", "voltage": "24", "psu1-current": "0.5", "psu1-state": "ok", "fan-state": "running"}}
	families := gather(t, f, true)
	if got := metricValue(t, families, "system_health_temperature_celsius", labels{"component": "cpu"}); got != 45 {
		t.Fatal(got)
	}
	for _, m := range families["mikrotik_scrape_success"].Metric {
		if m.Gauge.GetValue() != 1 {
			t.Fatal(m)
		}
	}
}
func TestInvalidNumericFailsOnlyModule(t *testing.T) {
	f := sampleFixture()
	f.rows["/system/resource/print"][0]["free-memory"] = "broken"
	families := gather(t, f, false)
	if got := metricValue(t, families, "scrape_success", labels{"module": "software"}); got != 0 {
		t.Fatal(got)
	}
	if got := metricValue(t, families, "scrape_success", labels{"module": "interface_poe"}); got != 1 {
		t.Fatal(got)
	}
}

func TestDownInterfacesAndUnsupportedBuckets(t *testing.T) {
	f := sampleFixture()
	f.rows["/interface/ethernet/print =stats="] = append(f.rows["/interface/ethernet/print =stats="], routeros.Record{"name": "ether2"})
	families := gather(t, f, false)
	if got := metricValue(t, families, "interface_running", labels{"interface": "ether2"}); got != 0 {
		t.Fatal(got)
	}
	if len(families["mikrotik_interface_packet_size_bytes_bucket"].Metric) != 6 {
		t.Fatal("unsupported size counters emitted")
	}
}

func BenchmarkFullScrape(b *testing.B) {
	f := sampleFixture()
	f.rows["/interface/bridge/host/print"] = nil
	for i := range 10000 {
		f.rows["/interface/bridge/host/print"] = append(f.rows["/interface/bridge/host/print"], routeros.Record{"mac-address": fmt.Sprintf("52:54:00:%02x:%02x:%02x", i>>16, (i>>8)&255, i&255), "interface": "ether1", "vid": "20"})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		f.commands = nil
		reg := prometheus.NewRegistry()
		reg.MustRegister(&collector{client: f, prefix: "mikrotik_", identity: "router", full: true})
		if _, err := reg.Gather(); err != nil {
			b.Fatal(err)
		}
	}
}
