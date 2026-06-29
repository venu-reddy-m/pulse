# pulse

A small HTTP service used as a working ground for **operating** software, not just shipping it. The code is deliberately simple; the interesting part is everything around it — health semantics, graceful shutdown, SLOs, alerting, and runbooks.

The guiding question for this repo isn't "does it run?" It's "how do I know when it's unhealthy, how much unhealthy is acceptable, and what do I do when the budget runs out?"

## Status

`v0.1` — service + container + Kubernetes deployment running locally on [kind](https://kind.sigs.k8s.io/). Observability, SLOs, and runbooks land in subsequent versions (see [Roadmap](#roadmap)).

## What it does

Four endpoints, all returning JSON:

| Method & path | Purpose |
| --- | --- |
| `GET /` | Liveness-friendly landing response. |
| `GET /work` | Simulates a unit of work with variable latency and a ~2% error rate. This is the endpoint the SLO is defined against. |
| `GET /healthz` | **Liveness** — is the process alive? Used to decide whether to *restart* the pod. |
| `GET /readyz` | **Readiness** — should this instance receive traffic? Flips to `503` the moment shutdown begins. |

## Reliability notes

These are the design choices that matter, and why:

- **Liveness and readiness are different questions.** Liveness answers "is the process wedged?" (restart it). Readiness answers "should I get traffic right now?" (route around it). Conflating them causes restart loops under load, so they're separate endpoints here.
- **Graceful shutdown with draining.** On `SIGTERM` the service first flips readiness to `false`, then waits for in-flight requests to finish before exiting. Kubernetes sends `SIGTERM` on every rolling deploy and scale-down, so getting this right is the difference between zero-downtime deploys and a trickle of dropped requests on every release.
- **preStop sleep covers the endpoint-propagation race.** When a pod is deleted, its removal from Service endpoints and the `SIGTERM` arrive roughly concurrently — so traffic can still be routed to a pod that has already begun shutting down. A short `preStop` sleep keeps the pod serving through that window. The numbers are tied together on purpose: `terminationGracePeriodSeconds (25) >= preStop sleep (5) + server drain timeout (15)`.
- **Tight resource bounds.** Requests and limits are set so the pod is schedulable and can't starve a node. Small on purpose — this is a toy workload and the limits say so.
- **Hardened container.** Runs as non-root on a distroless static base with a read-only root filesystem and all capabilities dropped.
- **Structured logs as SLI raw material.** Every request emits one JSON line with status and `duration_ms`. That stream is what the latency and availability SLIs will be computed from.

## Run it locally

Bare process:

```bash
make run          # serves on :8080
make smoke        # hits every endpoint
```

On Kubernetes (kind):

```bash
make kind-up      # create the local cluster
make load         # build the image and load it into kind
make deploy       # apply the manifests
make status       # watch the pods come ready
make port-forward # expose svc at localhost:8080  (separate terminal)
make smoke        # exercise the running service
```

Requires `go`, `docker`, `kind`, and `kubectl` on the path.

## Service level objective

The SLO is defined now even though enforcement tooling arrives later, because the number drives every later decision.

- **SLI (availability):** fraction of `GET /work` responses that are not `5xx`, measured server-side.
- **SLO:** **99.9%** of `/work` requests succeed over a rolling 28-day window.
- **Error budget:** the remaining 0.1% — roughly **40 minutes** of total unavailability per 28 days.

The point of the budget is that it's spendable. Within budget, ship features. Budget exhausted, the next change is reliability work, not features. Burn-rate alerting on this budget arrives in v0.3.

## Roadmap

- **v0.1 — done.** Service, container, Kubernetes deployment on kind, with graceful shutdown and correct probe semantics.
- **v0.2.** Prometheus metrics endpoint, a Grafana dashboard, and the SLI graphed against the SLO.
- **v0.3.** Multi-window burn-rate alert rules on the error budget, plus a one-page incident runbook for `/work` failures.
- **v0.4.** Terraform to provision the infrastructure and a GitHub Actions pipeline running lint, vet, test, build, and deploy.

## Layout

```
cmd/server/main.go      the service
Dockerfile              multi-stage, distroless, non-root
deploy/kind-config.yaml local cluster definition
deploy/k8s/             Deployment + Service manifests
Makefile                build / run / deploy shortcuts
```
