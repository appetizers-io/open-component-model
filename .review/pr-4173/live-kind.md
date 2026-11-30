# PR #4173 live checks on kind (2026-11-30)

kind v1 node on podman, chart from `main` @ 437b9f627a (merge tree = main + the PR's guide page) and from the PR head @ 24ad7e44b6.
ServiceMonitor CRD: prometheus-operator v0.80.0.

## F1: guide's manual metrics Service vs the chart

Guide Service (lines 221-236, placeholders filled) applied first, then:

```text
$ helm upgrade --install ocm-k8s-toolkit <main>/chart -n ocm-k8s-toolkit-system \
    --set manager.metricsServer.bindAddress=:8443 --set manager.metricsServer.secure=true --set prometheus.enable=true
Error: unable to continue with install: Service "ocm-k8s-toolkit-controller-manager-metrics-service" in namespace
"ocm-k8s-toolkit-system" exists and cannot be imported into the current release: invalid ownership metadata; ...
exit=1
```

Control, same Service present, chart from the PR head:

```text
$ helm upgrade --install ocm-k8s-toolkit <head>/chart ... (same flags)
STATUS: deployed
exit=0
```

## Verify steps 1-5 (main chart, guide's HA + metrics values)

- Step 1: `{"limits":{"cpu":"500m","memory":"512Mi"},"requests":{"cpu":"100m","memory":"256Mi"}}` - works.
- Step 2: holder `ocm-k8s-toolkit-controller-manager-6cf86ddcff-g959r_b5ecdf52-...`, renewTime recent - works.
- Step 3: port-forward to `${LEADER%%_*}` works; `curl -sk https://localhost:8443/metrics` without any token returns `HTTP 200`
  (endpoint is unauthenticated on main too, the guide's statement holds).
- Step 4: `error: Metrics API not available` (no metrics-server in kind; the guide states the prerequisite).
- Step 5: on an idle controller `grep '^workqueue_depth'` prints nothing: controller-runtime v0.25.3 uses the
  priority queue by default and only creates the depth series once an item is queued.
