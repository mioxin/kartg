# KartG Helm chart

KartG uses SQLite on a ReadWriteOnce volume. The chart runs one replica and replaces the Pod during upgrades.

Create a namespace and an application Secret containing `JWT_SECRET` and `ADMIN_PASSWORD`. Copy `values.local.yaml` from the root of the source repository to `values.override.yaml` and set your environment's values there. The sample points to an existing Secret; the chart only references it and will not replace it during an upgrade.

Keep environment-specific values in the local Helm values or Flux `HelmRelease`, not in the chart defaults or generated image release file. Carry `config.*`, `env`, `secret.existingSecret` and `persistence.existingClaim` forward unchanged when updating a release. This keeps application settings, credentials and the SQLite volume stable when a new chart and image are published. `ADMIN_PASSWORD` bootstraps the admin account; later password changes are stored in SQLite and managed through the application.

Use `image.digest` to pin an image by digest. Set `imagePullSecrets` for a private registry. Set `persistence.existingClaim` to use a preprovisioned PVC in the release namespace. For a PVC created by the chart, omit `persistence.storageClassName` to use the cluster default, or specify the class explicitly. Use `storageClassName: ""` for a classless static volume.

The default Service is ClusterIP. For external access, set `ingress.enabled` and `ingress.host`, then set the ingress class, annotations and TLS Secret if your ingress controller requires them. You can also manage external routing in the cluster configuration.

Use the `env` list to pass additional environment variables to the container. When KartG is behind a TLS-terminating reverse proxy, set `TRUSTED_INGRESS_PEERS` to the proxy source IPs or CIDRs so KartG can safely interpret forwarded protocol and client IP headers.

```bash
helm lint ./charts/kartg -f values.override.yaml
helm upgrade --install kartg ./charts/kartg --namespace <namespace> -f values.override.yaml
```

## Chart version

CI sets both fields in the published chart from the application build. A release tag such as `v0.2.0` produces chart version `0.2.0` and appVersion `v0.2.0`. Source defaults only apply to manual builds. If both image tag and digest are empty, the image tag defaults to appVersion.

Pushing a `vMAJOR.MINOR.PATCH` tag runs the full CI checks, publishes the versioned image, updates the chart snapshot and immutable image digest on `deploy/kartg` when the tagged commit is the current `main` tip, and creates a GitHub Release with generated notes. The workflow does not attach binary assets or deploy directly to Kubernetes. A tag pointing to an older commit can create an image and GitHub Release without changing the chart snapshot.

For a snapshot such as `v0.2.0-12-gabc1234`, the chart version is `0.2.0-12-gabc1234`. A bare Git hash such as `abc1234` maps to `0.0.0-gabc1234`. Use the generated digest for snapshots and keep Flux on `reconcileStrategy: Revision` because SemVer ranks prereleases below the corresponding release. Run `bash scripts/test-chart-version.sh` at the repository root to check the mapping with Helm.

## Pull-based releases with Flux

GitHub Actions publishes a chart snapshot and `chart/release.yaml` containing the immutable image digest on `deploy/kartg`. The cluster owner maintains the Flux configuration in the environment. The following example assumes the namespace, application Secret and Flux controllers are already available. Set `spec.serviceAccountName` to a service account with Helm permissions in the release namespace if required by your Flux installation.

```yaml
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata:
  name: kartg-releases
  namespace: applications
spec:
  interval: 1m
  url: https://git.example.com/team/kartg.git
  ref:
    branch: deploy/kartg
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: kartg
  namespace: applications
spec:
  interval: 5m
  chart:
    spec:
      chart: ./chart
      sourceRef:
        kind: GitRepository
        name: kartg-releases
      reconcileStrategy: Revision
      valuesFiles:
        - chart/values.yaml
        - chart/release.yaml
  values:
    image:
      repository: registry.example.com/team/kartg
    secret:
      existingSecret: app-credentials
```

The image repository configured in the cluster must serve the published digest. Use an authenticated Flux source if the Git repository is private.

## Prometheus monitoring

The public Service and Ingress serve the application only. Choose one of these values files. The chart controls `METRICS_ADDR` directly, so leave it out of `env`.

### Disabled (default)

```yaml
monitoring:
  enabled: false
```

This sets `METRICS_ADDR` to an empty string and disables the listener, metrics Service, scrape annotations and ServiceMonitor, even if the nested switch is true. Application instrumentation still runs.

### Pod annotations

```yaml
monitoring:
  enabled: true
  port: 9090
  serviceMonitor:
    enabled: false
```

Prometheus needs a Pod discovery job that honors the `prometheus.io/scrape`, `port` and `path` annotations. Keep only the metrics port when discovering multiple container ports. The nested switch defaults to false.

### Prometheus Operator

```yaml
monitoring:
  enabled: true
  port: 9191
  namespaceSelector:
    kubernetes.io/metadata.name: monitoring
  podSelector:
    app.kubernetes.io/name: prometheus
  serviceMonitor:
    enabled: true
    interval: 47s
    scrapeTimeout: 13s
    labels:
      release: stack
    annotations:
      owner: ops
```

Install the ServiceMonitor CRD and Prometheus Operator first. Configure Prometheus to select the release namespace and the monitor's labels. The example assumes `release: stack`. Extra `labels` and `annotations` default to empty maps. The default interval is 30s and timeout is 10s. This mode omits Pod scrape annotations. The monitor selects the Service by application name, release instance and `app.kubernetes.io/component: metrics` in its own namespace.

### Access and verification

Both enabled modes bind `:<port>` and expose `GET /metrics` on a separate ClusterIP Service named `<fullname>-metrics`, port name `metrics`. The default port is 9090. Choose a port distinct from HTTP and gRPC. The endpoint has no authentication. Monitoring always renders an ingress NetworkPolicy. The collector must match **both** selectors shown above. Empty maps use those defaults and nonempty maps replace them. The public HTTP port remains accessible. With monitoring on, `networkPolicy.enabled` additionally restricts egress to DNS. With monitoring off, that switch alone controls the HTTP ingress and DNS egress policy.

Use a CNI that enforces NetworkPolicy. Audit other policies selecting the same Pods because their allowed traffic is additive. From a matching Pod in the same cluster, request `http://kartg-kartg-metrics.<release-namespace>.svc:9191/metrics` for the Operator example and release `kartg`. Expect HTTP 200 and `go_sql_open_connections`. Repeat from an unmatched Pod and verify the connection fails. Check the public gateway returns 404 and Prometheus lists one healthy target. Local rendering cannot verify cluster connectivity.

From the repository root, use Helm and Python with PyYAML to check all modes without a cluster.

```bash
python3 scripts/test-monitoring.py
```

See the [application migration notes](../../README.md#миграция-запросов-и-панелей) for metric names and Grafana filters.
