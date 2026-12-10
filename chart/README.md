# MikroTik exporter Helm chart

The chart creates a Deployment and ClusterIP Service. Resource names derive from
the Helm release, and selectors include the release name, so multiple releases
can coexist. The exporter stays an on-demand translator: Prometheus supplies
targets and credentials with each `/probe` request.

Release CI replaces the placeholder chart version and `image: mikrotik-exporter:latest`
with the release version and immutable multi-architecture image digest. The
source checkout's `latest` placeholder is not a published image tag; set `image`
when installing directly from this directory. Fully qualified image references
bypass `imageRegistry`, as with Skaffold's Registryless images.

## Optional Prometheus Probe

With the Prometheus Operator Probe CRD installed, set targets and reference an
existing Secret in the release namespace containing `username` and `password`:

```yaml
probe:
  targets:
    - 192.0.2.1
    - 192.0.2.2
  existingSecret: router-auth
  module: full
  labels:
    release: prometheus
```

Choose labels matching your Prometheus `probeSelector`. Empty targets omit the
Probe. Configuring targets without the CRD or credentials Secret name fails
rendering. The chart never creates credentials or a namespace. Secret existence
and its keys are checked by Prometheus when it uses the Probe.

## Runtime settings

`replicaCount`, `imagePullPolicy`, `podSecurityContext`, and `securityContext`
are omitted unless explicitly set. An explicit `replicaCount: 0` is preserved.
`nodeSelector`, `tolerations`, `affinity`, `resources`, and `imagePullSecrets` are
passed through when populated. The image runs as UID/GID 65532; the pod does not
mount a Kubernetes API token.

`env` supplies named environment variables, for example `PROMETHEUS_PREFIX`.
`args` supplies exporter flags such as `-scrape-timeout=30s`. Keep the listener
on port 8728 to match the Service and TCP readiness probe. The readiness check
only verifies the HTTP listener; it does not contact routers.

`service.port` defaults to 80. `service.enabled: false` retains an independently
managed Service, which must route to the exporter on port 8728.

## Adopting the existing singleton

The repository's Skaffold configuration sets `legacySelector: true`, disables
the chart's Service, and uses Helm's `--take-ownership`. This preserves the
existing Deployment selector and the existing monitoring integration. Legacy
mode requires release name `mikrotik-exporter`; do not use it for new installs.

Existing GitOps reconciliation can overwrite this adoption. Coordinate the
source-of-truth change before making it permanent. Helm owns the Deployment
after adoption; uninstalling the Helm release deletes it.
