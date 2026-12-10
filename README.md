# Background

This is Prometheus exporter for Mikrotik routers and switches.

This is yet another Mikrotik exporter implementation besides well known
[nshttpd/mikrotik-exporter](https://github.com/nshttpd/mikrotik-exporter)
and
[akpw/mktxp](https://github.com/akpw/mktxp)

Unlike others [codemowers/mikrotik-exporter](https://github.com/codemowers/mikrotik-exporter) strives to:

* be purely protocol converter, thus it has no separate configuration files
* work with `dns_sd_configs`
* work with `static_configs`
* work with Prometheus operator `Probe` CRD
* handle concurrent Prometheus probes with independent Go goroutines and RouterOS connections
* ship as a statically linked Go binary in a non-root `scratch` image
* optionally scrape MAC and IP addresses to `mikrotik_neighbor_host_info`,
  `mikrotik_bridge_host_info` metrics via `module: full`
* follow [Prometheus naming conventions](https://prometheus.io/docs/practices/naming/)

# Usage

Build and run with Go:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o mikrotik-exporter ./cmd/mikrotik-exporter
./mikrotik-exporter
```

The HTTP server listens on `:8728`. Prometheus triggers each collection through
`GET /probe?target=router.example:8728`, forwarding the RouterOS credentials in
HTTP Basic authentication. Omit the target port to use 8728; IPv6 targets with
an explicit port use `[address]:port`. Add `&module=full` to collect bridge MAC
addresses, ARP entries, and IPv6 neighbors.

```sh
curl -u 'netpoller:password' 'http://localhost:8728/probe?target=192.0.2.1&module=full'
```

Each probe opens and closes its own RouterOS API connection. Collectors run
sequentially within a probe; different probes run concurrently. There is no
background polling, cache, or stored router configuration. The standard
Prometheus registry gathers metrics in memory for that request before writing
its response. MAC vendor lookup uses an embedded Wireshark registry snapshot.

`PROMETHEUS_PREFIX` overrides the default `mikrotik_` metric prefix (an empty
value disables the prefix). `-listen` changes the HTTP address and
`-scrape-timeout` caps each probe (default `30s`). The exporter also honors a
shorter `X-Prometheus-Scrape-Timeout-Seconds` header and closes the RouterOS
connection when the HTTP request is canceled.

All metrics carry the router's `identity`. `mikrotik_scrape_success{module="…"}`
reports individual RouterOS command or numeric conversion failures while allowing
the remaining collectors to run. These responses have HTTP 200: alert on
`mikrotik_scrape_success == 0` as well as `up == 0`. A timeout, broken connection,
or protocol transport failure during collection rejects the entire response
with HTTP 500, rather than exposing partial metrics. Prometheus records `up=0`
for HTTP failures or its own scrape timeout. No time is subtracted from the
Prometheus deadline. Invalid requests return HTTP 400, rejected RouterOS logins return 403,
and connection, login transport, or identity-query failures return 503.

The Go rewrite preserves the existing metric names and default/full collector
sets. It fixes transmit error counters to read `tx-*` fields, escapes label
values through the Prometheus client, and monitors the actual interface IDs
returned by RouterOS. Interface traffic metrics retain the original behavior
of including only running, enabled interfaces for traffic counters.
`interface_running` includes down and disabled interfaces as well. Interfaces
without packet-size counters do not emit synthetic zero-valued buckets.


Refer to `config/prometheus.yml` to see how to use directly.

Refer to [git.k-space.ee/k-space/kube](https://git.k-space.ee/k-space/kube/src/branch/master/monitoring/mikrotik-exporter.yaml) for usage in Kubernetes.

Some example queries:
Wait for targets to be scraped, open up Prometheus to run queries:

Interface thoughput rates:

```
rate(mikrotik_interface_received_bytes_total[1m])
rate(mikrotik_interface_transmitted_bytes_total[1m])
rate(mikrotik_interface_received_packets_total[1m])
rate(mikrotik_interface_transmitted_packets_total[1m])
```

Hosts running at low link speeds by MAC address:

```
mikrotik_bridge_host_info * on(instance, interface) group_left() mikrotik_interface_link_rate_bps / 1000000 < 1000
```

Hosts by MAC and IP address merged from switches and router:

```
mikrotik_neighbor_host_info{identity="router"} * on(mac) group_left(interface) mikrotik_bridge_host_info{identity!="router",interface=~"ether.*",vid="20"}
```

Hosts by link speed, MAC address and IP address merged from switches and router:

```
min without(identity, interface, status, namespace, job, instance, version, vid) (
  mikrotik_neighbor_host_info{identity="router"}
  * on(mac) group_left(interface, vid, vendor)
  (mikrotik_bridge_host_info{identity!="router",vid="20"}
* on(instance, interface) group_left()
  mikrotik_interface_link_rate_bps / 1000000
))
```

Hosts in a subnet:

```
mikrotik_neighbor_host_info{address=~"193\\.40\\.103\\..*"}
```

Hosts in a subnet by MAC and IP address:

```
mikrotik_neighbor_host_info{address=~"193\\.40\\.103\\..*", identity="router"} * on(mac) group_left() mikrotik_bridge_host_info{identity!="router",vid="20",interface=~"sfp.*|ether.*"}
```

Host IPv4 and IPv6 addresses by MAC address:

```
mikrotik_neighbor_host_info{mac="fa:fa:fa:fa:fa:fa"}
```

# Why not SNMP

SNMP for whatever reason is horribly slow on Mikrotik,
see [here](https://forum.mikrotik.com/viewtopic.php?t=132304) for discussion.
It takes 2+ minutes to scrape over SNMP vs few seconds over management API.
Also PoE status codes are not fully documented for SNMP,
see forum post [here](https://forum.mikrotik.com/viewtopic.php?t=162423).

# Development and CI

```sh
go vet ./...
go test -race ./...
CGO_ENABLED=0 go build ./...
```

The tests use a simulated RouterOS TCP server and collector fixtures; they do
not require a router or credentials. The implementation uses
[`go-routeros/routeros/v3`](https://github.com/go-routeros/routeros) for the API
and [`prometheus/client_golang`](https://github.com/prometheus/client_golang)
for metrics and HTTP exposition.

CI checks formatting, vets and tests Go, and verifies a cgo-free build. The
shared `codemowers/workflows` OCI pipeline builds and scans `linux/amd64` and
`linux/arm64` images, including pull requests. Version tags (`v*`) publish to
`ghcr.io/codemowers/mikrotik-exporter` with the version and commit SHA tags;
branch builds do not publish a `latest` tag. The shared Helm workflow packages
`chart/` as `oci://ghcr.io/codemowers/charts/mikrotik-exporter`, with the tag's
version and the exact published image digest. The shared release workflow then
creates the GitHub release with the chart archive and image references. For
`v2.0.0`, the OCI chart version is `2.0.0`. Branch and PR builds validate the chart
without publishing. The Docker Hub pipeline and Python submodule are no longer used.

# Helm installation

After the release pipeline publishes the chart:

```sh
helm upgrade --install mikrotik-exporter \
  oci://ghcr.io/codemowers/charts/mikrotik-exporter \
  --version 2.0.0 --namespace monitoring
```

A normal installation creates a Deployment and Service named after the release.
See [chart/README.md](chart/README.md) for optional Probe configuration and runtime
settings. The packaged chart pins the multi-architecture image by digest.

# Replace an existing deployment with Skaffold

The existing singleton `monitoring/mikrotik-exporter` is reused. Its Service,
Probe, credentials, and network policy remain owned by the monitoring release.
Skaffold deploys `chart/` with `legacySelector=true` and `service.enabled=false`.
The chart retains its selectors and high-availability label; existing replica
and scheduling settings are preserved, with an amd64 constraint for the image.

`skaffold.env` is local and ignored by Git; `skaffold.env.example` contains the
example target settings. Authenticate Docker at
`https://registryless.example.com` if needed, then run:

```sh
# If skaffold.env is missing: cp skaffold.env.example skaffold.env
set -a
. ./skaffold.env
set +a
skaffold run --cleanup=false
```

This builds one amd64 OCI image without attestations, pushes it through
Registryless, and adopts the existing Deployment into a Helm release using
`--take-ownership`. That flag is confined to the Skaffold migration workflow;
normal chart installation uses release-specific selectors. `IfNotPresent` uses the image
already distributed to the nodes. Use `run`, not `dev` or `delete`: cleanup must
not remove this existing shared Deployment. The image is replaced with the
immutable build reference by Skaffold.

The Deployment carries Argo CD ownership. A subsequent monitoring GitOps sync
can restore the published image; for a permanent replacement update that source
in the kube repository. No GitOps configuration is changed by this project. After adoption,
`helm uninstall mikrotik-exporter` would delete the exporter Deployment; do not
uninstall it as a way to undo a development rollout.
